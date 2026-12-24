import {
  createCollectionViaAPI,
  createItemViaAPI,
  createWorkspaceViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';
import { generateWorkspace } from '../fixtures/test-data';

test('global collection paging keeps both workspaces and does not refetch metadata', async ({
  page,
  request,
}, testInfo) => {
  const workspaces = [];
  let collection: { id: number } | undefined;
  try {
    const stamp = `global-paging-${testInfo.testId.slice(-6)}`;
    for (const suffix of ['A', 'B'])
      workspaces.push(
        await createWorkspaceViaAPI(request, generateWorkspace(`${stamp}-${suffix}`))
      );
    const rows = [];
    for (let index = 0; index < 55; index++)
      rows.push(
        await createItemViaAPI(request, workspaces[index % 2].id, { title: `${stamp} ${index}` })
      );
    collection = await createCollectionViaAPI(request, {
      name: stamp,
      ql_query: `title ~ "${stamp}"`,
    });
    const reads: string[] = [];
    page.on('request', (req) => {
      if (/\/api\/v2\/(items\?|collections\/\d+$)/.test(req.url())) reads.push(req.url());
    });
    await page.goto(`/collections/${collection.id}/list`);
    await expect(page.getByTestId(`workspace-item-row-${rows[0].id}`)).toBeVisible();
    await expect(page.getByTestId(`workspace-item-row-${rows[1].id}`)).toBeVisible();
    const metadataReads = reads.filter((url) =>
      url.endsWith(`/collections/${collection.id}`)
    ).length;
    const next = page.waitForResponse((res) => {
      const url = new URL(res.url());
      return url.pathname.endsWith('/api/v2/items') && url.searchParams.get('page') === '2';
    });
    await page.getByTestId('pagination-next').click();
    await next;
    await expect(page.getByTestId(`workspace-item-row-${rows[54].id}`)).toBeVisible();
    await expect(page.getByTestId(`workspace-item-row-${rows[53].id}`)).toBeVisible();
    expect(reads.filter((url) => url.endsWith(`/collections/${collection.id}`))).toHaveLength(
      metadataReads
    );
    for (const url of reads.filter((url) => url.includes('/items?'))) {
      const params = new URL(url).searchParams;
      expect(params.get('collection_id')).toBe(String(collection.id));
      expect(params.has('workspace_id')).toBe(false);
    }
  } finally {
    await page.goto('/');
    if (collection)
      expect((await request.delete(`/api/v2/collections/${collection.id}`)).status()).toBe(204);
    for (const workspace of workspaces)
      expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});

test('saved roadmap renders before optional settings reads and shows first-use readiness', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`defer-${testInfo.testId.slice(-6)}`)
  );
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  try {
    const item = await createItemViaAPI(request, workspace.id, {
      title: 'Saved dates',
      start_date: '2030-01-01T00:00:00Z',
      end_date: '2030-01-14T00:00:00Z',
    });
    expect(
      (
        await request.put(`/api/v2/workspaces/${workspace.id}/board-configuration`, {
          headers: { 'Sec-Fetch-Site': 'same-origin' },
          data: {
            columns: [],
            roadmap_config: { start_field_id: 'start_date', end_field_id: 'end_date' },
          },
        })
      ).ok()
    ).toBe(true);
    let catalogReads = 0;
    await page.route(/\/api\/v2\/link-types(?:\?|$)/, async (route) => {
      catalogReads++;
      await held;
      await route.continue();
    });
    await page.goto(`/workspaces/${workspace.id}/roadmap`);
    await expect(page.getByTestId(`roadmap-bar-${item.id}`)).toHaveAttribute(
      'data-end-date',
      '2030-01-14'
    );
    expect(catalogReads).toBe(0);
    await page.getByTestId('roadmap-settings-button').click();
    await expect(page.getByTestId('roadmap-settings-loading')).toBeVisible();
    await expect(page.locator('#roadmap-start-field')).toBeDisabled();
    release();
    await expect(page.locator('#roadmap-start-field')).toBeEnabled();
    await expect(page.locator('#roadmap-end-field')).toBeEnabled();
    expect(catalogReads).toBe(1);
  } finally {
    release();
    await page.unrouteAll({ behavior: 'wait' });
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});

test('a title edit on a paged board reads only the changed scoped snapshot', async ({
  page,
  request,
}, testInfo) => {
  const workspace = await createWorkspaceViaAPI(
    request,
    generateWorkspace(`patch-${testInfo.testId.slice(-6)}`)
  );
  try {
    const rows = [];
    for (let index = 0; index < 205; index++)
      rows.push(await createItemViaAPI(request, workspace.id, { title: `Card ${index}` }));
    await page.goto(`/workspaces/${workspace.id}/board`);
    await expect(page.getByTestId(`board-item-${rows[204].id}`)).toBeAttached();
    const card = page.getByTestId(`board-item-${rows[0].id}`);
    await card.click();
    await expect(page.getByTestId('item-detail-ready')).toBeVisible();
    await page.getByTestId('item-title-edit').click();
    await page.getByTestId('item-title-input').fill('Updated presentation');
    const reads: string[] = [];
    page.on('request', (req) => {
      if (new URL(req.url()).pathname.endsWith('/api/v2/items')) reads.push(req.url());
    });
    const snapshot = page.waitForResponse((res) => {
      const url = new URL(res.url());
      return (
        url.pathname.endsWith('/api/v2/items') &&
        Boolean(url.searchParams.get('sub_ql')?.includes('id IN'))
      );
    });
    await page.getByTestId('item-title-input').press('Enter');
    const response = await snapshot;
    await expect(card).toContainText('Updated presentation');
    expect(reads).toHaveLength(1);
    expect(new URL(reads[0]).searchParams.get('page_size')).toBe('1');
    testInfo.annotations.push({
      type: 'measurement',
      description: `205 API-created cards; title snapshot requests=1 bytes=${(await response.body()).length}; no full item partition read`,
    });
  } finally {
    await page.goto('/');
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});
