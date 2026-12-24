import type { BrowserContext } from '@playwright/test';
import { expect, test } from '../fixtures/role-context';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

test('board owners use delegated Channels without seeing cross-owner publications or revoke controls', async ({
  getCtx,
  browser,
}) => {
  const admin = await getCtx('admin');
  const owner = await getCtx('member');
  let administrator: { id: number } | undefined;
  let permission: { id: number } | undefined;
  let context: BrowserContext | undefined;
  let collectionId: number | undefined;

  try {
    const permissionResponse = await admin.request.get('/api/permissions');
    expect(permissionResponse.ok()).toBeTruthy();
    const permissions = await permissionResponse.json();
    permission = (permissions.data ?? permissions).find(
      (value) => value.permission_key === 'public_board.manage'
    );
    expect(permission).toBeTruthy();
    const granted = await admin.request.post('/api/permissions/global/grant', {
      headers,
      data: { user_id: owner.userId, permission_id: permission!.id },
    });
    expect(granted.ok()).toBeTruthy();
    const roleResponse = await admin.request.get('/api/workspace-roles');
    const roles = await roleResponse.json();
    administrator = (roles.data ?? roles).find((value) => value.name === 'Administrator');
    expect(administrator).toBeTruthy();
    const assigned = await admin.request.post('/api/workspace-roles/assign', {
      headers,
      data: { user_id: owner.userId, workspace_id: owner.workspaceId, role_id: administrator!.id },
    });
    expect(assigned.ok()).toBeTruthy();
    const slug = `owner-board-${Date.now()}`;
    const create = await owner.request.post('/api/v2/collections', {
      headers,
      data: {
        name: 'Delegated roadmap',
        workspace_id: owner.workspaceId,
        ql_query: `workspace_id = ${owner.workspaceId}`,
        is_public: true,
        public_slug: slug,
      },
    });
    expect(create.ok(), await create.text()).toBeTruthy();
    collectionId = (await create.json()).data.id;
    context = await browser.newContext({
      baseURL: process.env.BASE_URL || 'http://localhost:8080',
      storageState: await owner.request.storageState(),
    });
    const page = await context.newPage();
    await page.goto('/manage/channels');
    await expect(page.getByTestId(`public-board-row-${collectionId}`)).toContainText(
      'Delegated roadmap'
    );
    await page.getByTestId(`public-board-actions-${collectionId}`).click();
    await expect(page.getByTestId('public-board-revoke')).toHaveCount(0);
    await expect(page.getByTestId('public-board-allow-republish')).toHaveCount(0);
    await page.getByTestId(`public-board-manage-${collectionId}`).click();
    await page.getByTestId('public-board-enabled').click();
    await page.getByTestId('public-board-save').click();
    await expect(page.getByTestId(`public-board-row-${collectionId}`)).toContainText('Disabled');
    await page.reload();
    await expect(page.getByTestId(`public-board-row-${collectionId}`)).toContainText('Disabled');
    await page.goto(`/workspaces/${owner.workspaceId}/collections/${collectionId}/board`);
    await page.getByTestId('board-share').click();
    await expect(page.getByTestId('board-sharing-editor')).toContainText('Delegated roadmap');
    await page.getByTestId('public-board-cancel').click();
    const denied = await page.request.get('/api/v2/admin/board-publications');
    expect(denied.status()).toBe(403);
  } finally {
    if (context) await context.close();
    if (collectionId) {
      await owner.request.delete(`/api/v2/collections/${collectionId}`, { headers });
    }
    // getCtx('member') is worker-scoped and shared with later specs (for
    // example test-runs' read-only viewer check), so drop the elevated grants
    // this test adds or they leak into those tests.
    if (administrator) {
      await admin.request.delete(
        `/api/users/${owner.userId}/workspaces/${owner.workspaceId}/roles/${administrator.id}`,
        { headers }
      );
    }
    if (permission) {
      await admin.request.delete(
        `/api/users/${owner.userId}/permissions/global/${permission.id}`,
        { headers }
      );
    }
  }
});
