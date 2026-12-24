import {
  createCollectionViaAPI,
  createItemViaAPI,
  createWorkspaceViaAPI,
  updateItemViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';
import { createGatedWorkspaceWithSessions, disposeGatedWorkspace } from '../fixtures/role-sessions';
import { generateWorkspace } from '../fixtures/test-data';

test('Recent Items shows another editor’s updates newest first in the workspace and collection', async ({
  page,
  request,
  browser,
}, testInfo) => {
  const fixture = await createGatedWorkspaceWithSessions(
    request, browser, `recent-${testInfo.testId.slice(-6)}`, [{ label: 'editor', role: 'Editor' }]
  );
  const { workspaceId, sessionsByLabel } = fixture;
  const editor = sessionsByLabel.editor.request;
  try {
    const first = await createItemViaAPI(editor, workspaceId, { title: 'Original title' });
    await createItemViaAPI(editor, workspaceId, { title: 'Earlier update' });
    await createItemViaAPI(editor, workspaceId, { title: 'Outside collection' });
    await updateItemViaAPI(editor, first.id, { title: 'Latest update' });
    const collection = await createCollectionViaAPI(request, {
      name: `Recent ${workspaceId}`,
      workspace_id: workspaceId,
      ql_query: 'title = "Latest update" OR title = "Earlier update"',
    });
    const layout = await request.put(`/api/workspaces/${workspaceId}/homepage/layout`, {
      data: {
        sections: [{ id: 'activity', title: 'Activity', display_order: 0, widget_ids: ['recent'] }],
        widgets: [
          { id: 'recent', type: 'recent-items', section_id: 'activity', position: 0, width: 3, config: {} },
        ],
      },
    });
    expect(layout.ok()).toBe(true);

    const other = await createWorkspaceViaAPI(request, generateWorkspace());
    try {
      await createItemViaAPI(request, other.id, { title: 'Latest update' });
      await page.goto(`/workspaces/${workspaceId}/overview`);
      const rows = page.getByTestId('recent-items-row');
      await expect.soft(rows).toHaveText([/Latest update/, /Outside collection/, /Earlier update/]);

      await page.getByTestId('workspace-collection-select').click();
      await page.getByTestId(`workspace-collection-option-${collection.id}`).click();
      await expect(rows).toHaveText([/Latest update/, /Earlier update/]);
      await expect(rows.first()).toHaveAttribute('href', `/workspaces/${workspaceId}/items/${first.id}`);
    } finally {
      expect((await request.delete(`/api/v2/workspaces/${other.id}`)).status()).toBe(204);
    }
  } finally {
    await disposeGatedWorkspace(request, fixture);
  }
});
