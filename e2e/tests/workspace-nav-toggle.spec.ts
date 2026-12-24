import { createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('clicking the workspace navigation bar collapses and expands it', async ({
  page,
  request,
}) => {
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace('nav-toggle'));

  await page.goto(`/workspaces/${workspace.id}/board`);
  await expect(page.getByTestId('board-view')).toBeVisible();

  const nav = page.getByTestId('workspace-navigation-scroll');
  const handle = page.getByTestId('workspace-sidebar-resize');
  await expect(nav).toBeVisible();
  await expect.poll(async () => (await nav.boundingBox())?.width ?? 0).toBeGreaterThan(180);

  // A click that does not drag collapses the sidebar to its icon rail.
  await handle.click();
  await expect.poll(async () => (await nav.boundingBox())?.width ?? 0).toBeLessThan(80);

  // Clicking the rail's bar again expands it.
  await handle.click();
  await expect.poll(async () => (await nav.boundingBox())?.width ?? 0).toBeGreaterThan(180);
});
