import { expect, test, type Locator, type Page } from '../fixtures/context-path';
import {
  createCollectionViaAPI,
  createItemViaAPI,
  createIterationViaAPI,
  createWorkspaceViaAPI,
  listIterationTypesViaAPI,
  updateItemViaAPI,
} from '../fixtures/api-helpers';
import {
  generateCollection,
  generateItem,
  generateIteration,
  generateWorkspace,
} from '../fixtures/test-data';
import { IterationPage } from '../pages/iteration.page';
import { ItemPage } from '../pages/item.page';

// Drive a backlog drag with the pointer gesture Pragmatic DnD listens for, so
// the section drop target registration and its canDrop guard are exercised.
async function dragBacklogRow(page: Page, source: Locator, target: Locator) {
  const sourceBox = await source.boundingBox();
  const targetBox = await target.boundingBox();
  if (!sourceBox || !targetBox) {
    throw new Error('Backlog drag source and target must both be visible');
  }

  const startX = sourceBox.x + sourceBox.width / 2;
  const startY = sourceBox.y + sourceBox.height / 2;
  const targetX = targetBox.x + targetBox.width / 2;
  const targetY = targetBox.y + targetBox.height / 2;
  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX + 12, startY + 12);
  await page.mouse.move(targetX, targetY, { steps: 12 });
  await page.mouse.up();
}

async function toggleShowCompletedIterations(page: Page) {
  await page.getByTestId('backlog-configure-iterations').click();
  await page.getByTestId('backlog-show-completed-iterations').click();
  await page.getByTestId('backlog-iterations-save').click();
}

/**
 * Iteration management e2e coverage:
 *   - Workspace-scoped and global iteration creation via UI.
 *   - Status transition via the edit modal.
 *   - Delete via the row dropdown.
 *   - Assigning an iteration to a work item via the item-detail sidebar.
 *   - Filtering items by iteration_id via a collection's raw CQL query.
 *
 * Scope-sensitive bits (global vs workspace) exercise both PUT routes — the
 * API helper picks `/global/iterations/:id` or `/workspaces/:ws/iterations/:id`
 * based on `is_global`, so an incorrect is_global flag on create surfaces
 * later when edit fails.
 */
test.describe('Iteration Management', () => {
  let iterationPage: IterationPage;
  let itemPage: ItemPage;
  let workspaceId: number;
  let iterationTypeId: number;

  test.beforeAll(async ({ request }) => {
    const types = await listIterationTypesViaAPI(request);
    if (types.length === 0) {
      throw new Error('No iteration types seeded — backend seed changed?');
    }
    iterationTypeId = types[0].id;
  });

  test.beforeEach(async ({ page, request }) => {
    iterationPage = new IterationPage(page);
    itemPage = new ItemPage(page);

    const testWorkspace = generateWorkspace();
    const created = await createWorkspaceViaAPI(request, {
      name: testWorkspace.name,
      key: testWorkspace.key,
      description: testWorkspace.description,
    });
    workspaceId = created.id;
  });

  test('creates a workspace iteration via the UI', async () => {
    const iter = generateIteration('ws-create');

    await iterationPage.gotoWorkspace(workspaceId);
    await iterationPage.createIteration({
      name: iter.name,
      start_date: iter.start_date,
      end_date: iter.end_date,
      status: 'planned',
    });

    await iterationPage.verifyStatus(iter.name, 'Planned');
  });

  test('creates a global iteration via the UI from /iterations', async () => {
    const iter = generateIteration('global-create');

    await iterationPage.gotoGlobal();
    await iterationPage.createIteration({
      name: iter.name,
      start_date: iter.start_date,
      end_date: iter.end_date,
      status: 'planned',
    });
    await iterationPage.verifyStatus(iter.name, 'Planned');
  });

  test('changes workspace iteration status from planned to active via edit modal', async ({ request }) => {
    const iter = generateIteration('status');
    await createIterationViaAPI(request, {
      ...iter,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
    });

    await iterationPage.gotoWorkspace(workspaceId);
    await iterationPage.verifyStatus(iter.name, 'Planned');
    await iterationPage.changeStatusViaEdit(iter.name, 'active');
    await iterationPage.verifyStatus(iter.name, 'Active');
  });

  test('deletes a workspace iteration via the row dropdown', async ({ request }) => {
    const iter = generateIteration('delete');
    await createIterationViaAPI(request, {
      ...iter,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
    });

    await iterationPage.gotoWorkspace(workspaceId);
    await iterationPage.verifyIterationExists(iter.name);
    await iterationPage.deleteIteration(iter.name);
  });

  test('assigns an iteration to a work item via the item-detail sidebar', async ({ page, request }) => {
    const iter = generateIteration('assign');
    const created = await createIterationViaAPI(request, {
      ...iter,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
    });
    // Items are assignable to both scopes, so the picker must offer a global
    // iteration alongside the workspace's own.
    const globalIter = generateIteration('assign-global');
    const globalCreated = await createIterationViaAPI(request, {
      ...globalIter,
      workspace_id: null,
      type_id: iterationTypeId,
    });
    const itemData = generateItem(0, 'iter-assign');
    await createItemViaAPI(request, workspaceId, { title: itemData.title });

    await itemPage.gotoWorkspaceBacklog(String(workspaceId));
    await itemPage.openItemDetailModal(itemData.title);

    const dialog = page.locator('[role="dialog"]');
    await dialog.locator('[data-testid="iteration-field"]').click();
    await expect(page.locator(`[role="option"][data-option-id="${created.id}"]`)).toBeVisible();
    await expect(
      page.locator(`[role="option"][data-option-id="${globalCreated.id}"]`)
    ).toBeVisible();
    await page.locator(`[role="option"][data-option-id="${created.id}"]`).click();
    await expect(dialog.locator('[data-testid="iteration-field"]')).toContainText(iter.name, {
      timeout: 5000,
    });
  });

  test('moves and assigns a work item from the backlog action menu', async ({ page, request }) => {
    const iter = generateIteration('backlog-actions');
    const createdIteration = await createIterationViaAPI(request, {
      ...iter,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
    });
    const firstData = generateItem(0, 'backlog-first');
    const targetData = generateItem(0, 'backlog-target');
    await createItemViaAPI(request, workspaceId, { title: firstData.title });
    const target = await createItemViaAPI(request, workspaceId, { title: targetData.title });

    await itemPage.gotoWorkspaceBacklog(String(workspaceId));

    await page.getByTestId(`backlog-item-menu-${target.id}`).click();
    await page.getByTestId(`backlog-move-start-${target.id}`).click();
    await expect(page.getByTestId('backlog-item').first()).toContainText(targetData.title);

    await page.getByTestId(`backlog-item-menu-${target.id}`).click();
    await page.getByTestId(`backlog-assign-iteration-menu-${target.id}`).click();
    await page
      .getByTestId(`backlog-assign-iteration-${target.id}-${createdIteration.id}`)
      .click();

    const iterationSection = page.getByTestId(
      `backlog-iteration-section-${createdIteration.id}`,
    );
    await expect(iterationSection).toBeVisible();
    const assignedRow = page.getByTestId('backlog-item').filter({ has: page.getByTestId(`backlog-row-${target.id}`) });
    await expect(assignedRow).toHaveAttribute('data-section-id', String(createdIteration.id));
    await expect(assignedRow.getByTestId(`backlog-item-menu-${target.id}`)).toBeVisible();
  });

  test('shows upcoming iterations soonest first in both the iterations table and backlog', async ({ page, request }) => {
    const createPlanned = (start: string) => createIterationViaAPI(request, {
      ...generateIteration(`planned-${start}`),
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'planned',
      start_date: start,
      end_date: '2027-06-30',
    });
    const later = await createPlanned('2027-06-01');
    const sooner = await createPlanned('2027-03-01');
    await iterationPage.gotoWorkspace(workspaceId);
    await expect(page.getByTestId(`iteration-name-${later.id}`).or(
      page.getByTestId(`iteration-name-${sooner.id}`),
    )).toHaveText([sooner.name, later.name]);
    await itemPage.gotoWorkspaceBacklog(String(workspaceId));
    await expect(page.getByTestId(`backlog-iteration-section-${later.id}`).or(
      page.getByTestId(`backlog-iteration-section-${sooner.id}`),
    )).toContainText([sooner.name, later.name]);
  });

  test('hides completed iterations in the backlog until the show-completed toggle is on', async ({ page, request }) => {
    const completedData = generateIteration('completed-backlog');
    const completedIteration = await createIterationViaAPI(request, {
      ...completedData,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'completed',
    });
    const activeData = generateIteration('active-backlog');
    const activeIteration = await createIterationViaAPI(request, {
      ...activeData,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'active',
    });

    await itemPage.gotoWorkspaceBacklog(String(workspaceId));

    const completedSection = page.getByTestId(
      `backlog-iteration-section-${completedIteration.id}`,
    );
    await expect(
      page.getByTestId(`backlog-iteration-section-${activeIteration.id}`),
    ).toBeVisible();
    await expect(completedSection).toHaveCount(0);

    await toggleShowCompletedIterations(page);
    await expect(completedSection).toBeVisible();

    // The preference write is debounced, so wait for it before reloading.
    await page.waitForResponse(
      (response) =>
        response.url().includes('/api/v2/users/me/preferences') &&
        response.request().method() === 'PATCH' &&
        response.ok(),
    );

    await page.reload();
    await expect(completedSection).toBeVisible();

    const clearedPreference = page.waitForResponse(
      (response) =>
        response.url().includes('/api/v2/users/me/preferences') &&
        response.request().method() === 'PATCH' &&
        response.ok(),
    );
    await toggleShowCompletedIterations(page);
    await expect(completedSection).toHaveCount(0);
    await clearedPreference;
  });

  test('pins and unpins an empty global iteration in the backlog', async ({ page, request }) => {
    const global = await createIterationViaAPI(request, {
      ...generateIteration('pin-global'),
      workspace_id: null,
      type_id: iterationTypeId,
    });
    try {
      await itemPage.gotoWorkspaceBacklog(String(workspaceId));
      await expect(page.getByTestId('backlog-configure-iterations')).toBeVisible();
      const section = page.getByTestId(`backlog-iteration-section-${global.id}`);
      await expect(section).toHaveCount(0);
      const togglePin = async () => {
        await page.getByTestId('backlog-configure-iterations').click();
        const picker = page.getByTestId('backlog-iterations-dialog').getByTestId('item-picker-trigger');
        await picker.click();
        await page.getByTestId('backlog-global-iteration-search').fill(global.name);
        await page.getByTestId(`backlog-global-iteration-${global.id}`).click();
        await picker.click();
        await page.getByTestId('backlog-iterations-save').click();
      };
      await togglePin();
      await expect(section).toContainText(global.name);
      await togglePin();
      await expect(section).toHaveCount(0);
    } finally {
      expect((await request.delete(`/api/v2/iterations/${global.id}`, {
        headers: { 'Sec-Fetch-Site': 'same-origin' },
      })).status()).toBe(204);
    }
  });

  test('warns before completing the entire iteration from backlog search', async ({ page, request }) => {
    const iteration = await createIterationViaAPI(request, {
      ...generateIteration('complete-search'),
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'active',
    });
    const done = await createItemViaAPI(request, workspaceId, { title: 'Login button' });
    const open = await createItemViaAPI(request, workspaceId, { title: 'Notifications' });
    await updateItemViaAPI(request, done.id, { iteration_id: iteration.id });
    await updateItemViaAPI(request, open.id, { iteration_id: iteration.id });
    const statuses = await (await request.get(`/api/v2/workspaces/${workspaceId}/statuses`)).json();
    const configuration = await request.put(`/api/v2/workspaces/${workspaceId}/board-configuration`, {
      data: {
        columns: [],
        backlog_status_ids: statuses.data.map((s: { id: number }) => s.id),
      },
    });
    expect(configuration.ok(), await configuration.text()).toBeTruthy();
    for (const key of ['in_progress', 'done']) {
      const status = statuses.data.find(
        (s: { category: { builtin_key: string } }) => s.category.builtin_key === key,
      );
      const response = await request.post(`/api/v2/items/${done.id}/transition`, {
        data: { to_status_id: status.id },
      });
      expect(response.ok(), await response.text()).toBeTruthy();
    }

    await itemPage.gotoWorkspaceBacklog(String(workspaceId));
    const search = page.getByTestId('backlog-search-input');
    const complete = page.getByTestId(`backlog-complete-iteration-${iteration.id}`);
    const dialog = page.getByTestId('iteration-completion');
    const hiddenRow = page.getByTestId(`backlog-row-${open.id}`);
    await expect(hiddenRow).toBeVisible();
    await search.fill('Login');
    await expect(hiddenRow).toHaveCount(0);
    await expect(page.getByTestId(`backlog-row-${done.id}`)).toBeVisible();
    await complete.click();
    await expect(dialog).toContainText('including those hidden by the search');
    await expect(dialog).not.toContainText('All items are done');
    await expect(page.getByTestId('iteration-completion-backlog')).toBeChecked();
    const confirm = page.getByTestId('iteration-completion-confirm');
    await expect(confirm).toBeEnabled();
    await page.getByTestId('iteration-completion-iteration').check();
    await expect(confirm).toBeDisabled();
    await page.getByTestId('iteration-completion-cancel').click();

    await search.clear();
    await expect(hiddenRow).toBeVisible();
    await complete.click();
    await expect(dialog).not.toContainText('hidden by the search');
    await expect(dialog).toContainText('1 incomplete');
    await page.getByTestId('iteration-completion-cancel').click();

    await search.fill('Login');
    await expect(hiddenRow).toHaveCount(0);
    await complete.click();
    const completed = page.waitForResponse((response) =>
      response.url().endsWith(`/api/v2/iterations/${iteration.id}/complete`),
    );
    await confirm.click();
    expect((await completed).ok()).toBeTruthy();
    await page.reload();
    const moved = page.getByTestId('backlog-item').filter({ has: hiddenRow });
    await expect(moved).toHaveAttribute('data-section-id', 'unassigned');
  });

  test('rescues unfinished work from hidden iterations during backlog search', async ({ page, request }) => {
    const iteration = await createIterationViaAPI(request, {
      ...generateIteration('closed-search'),
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'completed',
    });
    const open = await createItemViaAPI(request, workspaceId, { title: 'Carryover work' });
    await updateItemViaAPI(request, open.id, { iteration_id: iteration.id });
    const loose = await createItemViaAPI(request, workspaceId, { title: 'Carryover unassigned' });
    await itemPage.gotoWorkspaceBacklog(String(workspaceId));
    const row = page.getByTestId('backlog-item').filter({ has: page.getByTestId(`backlog-row-${open.id}`) });
    await expect(page.getByTestId(`backlog-row-${loose.id}`)).toBeVisible();
    await expect(row).toHaveCount(0);
    await page.getByTestId('backlog-search-input').fill('Carryover');
    await expect(page.getByTestId(`backlog-row-${loose.id}`)).toBeVisible();
    await expect(row).toHaveCount(0);
    await page.getByTestId('backlog-configure-iterations').click();
    await page.getByTestId('backlog-show-open-from-completed').click();
    const saved = page.waitForResponse(response =>
      response.url().includes('/api/v2/users/me/preferences') &&
      response.request().method() === 'PATCH' && response.ok());
    await page.getByTestId('backlog-iterations-save').click();
    await expect(row).toHaveAttribute('data-section-id', 'open-from-completed');
    await expect(page.getByTestId('backlog-search-input')).toHaveValue('Carryover');
    await saved;
    await page.reload();
    await expect(row).toHaveAttribute('data-section-id', 'open-from-completed');
    await expect(page.getByTestId(`backlog-iteration-section-${iteration.id}`)).toHaveCount(0);
    const backlog = page.getByTestId('backlog-iteration-section-unassigned');
    await dragBacklogRow(page, row, backlog);
    await expect(row).toHaveAttribute('data-section-id', 'unassigned');
    await expect(page.getByTestId('backlog-iteration-section-open-from-completed')).toHaveCount(0);
  });

  test('does not offer a completed iteration when assigning from the backlog menu', async ({ page, request }) => {
    const completedData = generateIteration('completed-assign');
    const completedIteration = await createIterationViaAPI(request, {
      ...completedData,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'completed',
    });
    const activeData = generateIteration('active-assign');
    const activeIteration = await createIterationViaAPI(request, {
      ...activeData,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'active',
    });
    const itemData = generateItem(0, 'assign-completed');
    const item = await createItemViaAPI(request, workspaceId, { title: itemData.title });

    await itemPage.gotoWorkspaceBacklog(String(workspaceId));
    await page.getByTestId(`backlog-item-menu-${item.id}`).click();
    await page.getByTestId(`backlog-assign-iteration-menu-${item.id}`).click();

    await expect(
      page.getByTestId(`backlog-assign-iteration-${item.id}-${activeIteration.id}`),
    ).toBeVisible();
    await expect(
      page.getByTestId(`backlog-assign-iteration-${item.id}-${completedIteration.id}`),
    ).toHaveCount(0);
  });

  test('rejects dropping a backlog item onto a completed iteration section', async ({ page, request }) => {
    const completedData = generateIteration('completed-drop');
    const completedIteration = await createIterationViaAPI(request, {
      ...completedData,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
      status: 'completed',
    });
    const itemData = generateItem(0, 'drop-completed');
    const item = await createItemViaAPI(request, workspaceId, { title: itemData.title });

    await itemPage.gotoWorkspaceBacklog(String(workspaceId));
    await toggleShowCompletedIterations(page);

    const completedSection = page.getByTestId(
      `backlog-iteration-section-${completedIteration.id}`,
    );
    await expect(completedSection).toBeVisible();

    const source = page.getByTestId('backlog-item').filter({ has: page.getByTestId(`backlog-row-${item.id}`) });
    await expect(source).toHaveAttribute('data-section-id', 'unassigned');
    const target = page.getByTestId(`backlog-empty-section-${completedIteration.id}`);
    await expect(target).toBeVisible();

    await dragBacklogRow(page, source, target);

    // The drop is rejected, so the item stays unassigned in the backlog.
    await expect(source).toHaveAttribute('data-section-id', 'unassigned');
    await expect
      .poll(async () => {
        const response = await request.get(`/api/v2/items/${item.id}`, {
          headers: { 'Sec-Fetch-Site': 'same-origin' },
        });
        const body = await response.json();
        return body.data.iteration_id ?? null;
      })
      .toBeNull();
  });

  test('filters items by iteration via a collection using a raw CQL query', async ({ page, request }) => {
    const iter = generateIteration('filter');
    const iteration = await createIterationViaAPI(request, {
      ...iter,
      workspace_id: workspaceId,
      type_id: iterationTypeId,
    });

    const includedItem = generateItem(0, 'in-iter');
    const excludedItem = generateItem(0, 'off-iter');
    const included = await createItemViaAPI(request, workspaceId, { title: includedItem.title });
    await createItemViaAPI(request, workspaceId, { title: excludedItem.title });
    await updateItemViaAPI(request, included.id, { iteration_id: iteration.id });

    const collectionData = generateCollection('by-iteration');
    const collection = await createCollectionViaAPI(request, {
      name: collectionData.name,
      description: collectionData.description,
      ql_query: `iteration_id = ${iteration.id}`,
      workspace_id: workspaceId,
    });

    // The collection-scoped backlog view applies the collection's ql_query
    // server-side. `/workspaces/{id}/collections/{cid}` alone routes to
    // workspace-detail (overview), which doesn't filter.
    await page.goto(`/workspaces/${workspaceId}/collections/${collection.id}/backlog`);


    await expect(page.getByText(includedItem.title).first()).toBeVisible({ timeout: 10000 });
    await expect(page.getByText(excludedItem.title)).toHaveCount(0);
  });
});
