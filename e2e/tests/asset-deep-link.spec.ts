import { type APIRequestContext, test as base, expect } from '../fixtures/context-path';
import { createWorkspaceUser, openSession } from '../fixtures/role-sessions';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

async function create(request: APIRequestContext, path: string, data: object): Promise<number> {
  const response = await request.post(`/api/v2/${path}`, { headers, data });
  expect(response.status(), await response.text()).toBe(201);
  return (await response.json()).data.id;
}

const test = base.extend<{ asset: { id: number; title: string; setId: number } }>({
  asset: async ({ request }, use, testInfo) => {
    const title = `Deep link ${testInfo.testId}-${testInfo.retry}`;
    const setId = await create(request, 'asset-sets', { name: title });
    try {
      const typeId = await create(request, `asset-sets/${setId}/types`, { name: 'Server' });
      const id = await create(request, `asset-sets/${setId}/assets`, {
        title,
        asset_type_id: typeId,
      });
      await use({ id, title, setId });
    } finally {
      const response = await request.delete(`/api/v2/asset-sets/${setId}`, { headers });
      expect(response.ok(), await response.text()).toBeTruthy();
    }
  },
});

test('a fresh tab shows the asset to a set viewer and explains missing access otherwise', async ({
  asset,
  browser,
  request,
}) => {
  const user = await createWorkspaceUser(request, `asset-link-${asset.id}`);
  const session = await openSession(browser, user);
  const otherSetId = await create(request, 'asset-sets', { name: `A different set ${asset.id}` });
  try {
    const path = `/assets/${asset.id}`;
    const denied = session.page.waitForResponse((res) => res.url().endsWith(`/api/v2${path}`));
    await session.page.goto(path);
    expect((await denied).status()).toBe(404);
    const pane = session.page.getByTestId('main-content-background');
    await expect(pane.getByTestId('asset-detail-error')).toContainText(
      'You do not have access to this asset, or it does not exist.'
    );
    await expect(pane).not.toContainText(asset.title);

    const roles = await request.get('/api/v2/asset-roles', { headers });
    expect(roles.ok()).toBeTruthy();
    const available = (await roles.json()).data as { name: string; id: number }[];
    for (const [setId, name] of [
      [otherSetId, 'Editor'],
      [asset.setId, 'Viewer'],
    ] as const) {
      const role = available.find((role) => role.name === name);
      expect(role).toBeDefined();
      await create(request, `asset-sets/${setId}/roles`, { user_id: user.id, role_id: role!.id });
    }
    const tab = await session.context.newPage();
    const setsLoaded = tab.waitForEvent('requestfinished', (req) =>
      new URL(req.url()).pathname.endsWith('/api/v2/asset-sets')
    );
    await tab.route(
      (url) => url.pathname.endsWith(`/api/v2${path}`),
      async (route) => {
        await setsLoaded;
        await route.continue();
      }
    );
    const readable = tab.waitForResponse((res) => res.url().endsWith(`/api/v2${path}`));
    await tab.goto(path);
    expect((await readable).status()).toBe(200);
    await expect(tab.getByTestId('main-content-background')).toContainText(asset.title);
    await expect(tab.getByTestId('asset-edit')).toHaveCount(0);
  } finally {
    await session.context.close();
    const deleted = await request.delete(`/api/v2/asset-sets/${otherSetId}`, { headers });
    expect(deleted.ok(), await deleted.text()).toBeTruthy();
    const removed = await request.delete(`/api/users/${user.id}`, { headers });
    expect(removed.ok(), await removed.text()).toBeTruthy();
  }
});

test('a failed asset request shows the server message and can be retried', async ({
  asset,
  page,
}) => {
  const message = 'Asset inventory is temporarily offline';
  await page.route(
    (url) => url.pathname.endsWith(`/api/v2/assets/${asset.id}`),
    (route) =>
      route.fulfill({ status: 503, json: { error: { code: 'service_unavailable', message } } }),
    { times: 1 }
  );
  await page.goto(`/assets/${asset.id}`);
  const pane = page.getByTestId('main-content-background');
  await expect(page.getByTestId('asset-detail-error')).toContainText(message);
  await page.getByTestId('asset-detail-retry').click();
  await expect(pane).toContainText(asset.title);
  await expect(page.getByTestId('asset-detail-error')).toHaveCount(0);
  await expect(page.getByTestId('asset-edit')).toBeVisible();
});
