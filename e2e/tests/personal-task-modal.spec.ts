import {
  createItemViaAPI,
  createWorkspaceViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

const SEC_FETCH = { 'Sec-Fetch-Site': 'same-origin' };

test('a personal task opened from the dashboard uses the task modal', async ({
  page,
  request,
}) => {
  const stamp = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;

  // A workspace and item clear the first-run onboarding state so the default
  // dashboard layout (which carries the personal-tasks widget) renders.
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace(`pt-modal-${stamp}`));
  await createItemViaAPI(request, workspace.id, { title: `Onboarding anchor ${stamp}` });

  const personalWorkspaceResponse = await request.get('/api/workspaces/personal', {
    headers: SEC_FETCH,
  });
  expect(
    personalWorkspaceResponse.ok(),
    `load personal workspace failed (${personalWorkspaceResponse.status()})`
  ).toBeTruthy();
  const personalWorkspace = await personalWorkspaceResponse.json();
  const item = await createItemViaAPI(request, personalWorkspace.id, {
    title: `Personal modal task ${stamp}`,
  });
  const itemKey = `${personalWorkspace.key}-${item.workspace_item_number}`;

  await page.goto('/');
  const personalWidget = page.getByTestId('widget-default-personal-tasks');
  await expect(personalWidget).toBeVisible();
  const row = personalWidget.getByTestId(`dashboard-task-row-${item.id}`);
  await expect(row).toBeVisible();
  await expect(row).toHaveAttribute('data-item-key', itemKey);

  await row.click();
  await expect(page.getByTestId('personal-task-detail')).toBeVisible();
  await expect(page.getByTestId('item-detail')).toHaveCount(0);
});
