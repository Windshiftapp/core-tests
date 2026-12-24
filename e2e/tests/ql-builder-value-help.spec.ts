import { createCustomFieldViaAPI, createItemViaAPI, createTeamViaAPI, createWorkspaceViaAPI, deleteCustomFieldViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('selects a parent by title and completes a mixed team filter by name', async ({ page, request }) => {
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace('ql-parent'));
  const team = await createTeamViaAPI(request, { name: `Review team ${workspace.key}` });
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  try {
    const parent = await createItemViaAPI(request, workspace.id, { title: `Plan ${workspace.key}` });
    await page.goto('/search');
    await page.getByTestId('global-search-add-dynamic-filter').click();
    const prefix = 'global-search-dynamic-filter-0';
    await page.getByTestId(prefix).getByTestId('field-selector-trigger').click();
    await page.getByTestId('field-option-parent').click();
    const search = page.getByTestId(`${prefix}-value-search`);
    await search.click();
    await search.fill(parent.title);
    const option = page.getByTestId(`${prefix}-value-option-${parent.key}`);
    await expect(option).toContainText(parent.title);
    await option.click();
    await expect(page.getByTestId('ql-query-summary')).toHaveText(`\`parent\` = "${parent.key}"`);
    await page.getByTestId('ql-enter-raw-mode').click();
    await page.getByTestId('dialog-confirm').click();
    const editor = page.getByTestId('ql-editor');
    await editor.fill(`parent = "${parent.key.toLowerCase()}`);
    await page.getByTestId(`ql-suggestion-value-${parent.key.toLowerCase()}`).click();
    await expect(editor).toHaveValue(`parent = "${parent.key}"`);
    await editor.fill(`team IN (7, "${team.name}`);
    await page.getByTestId(`ql-suggestion-value-review-team-${workspace.key.toLowerCase()}`).click();
    await editor.press('End');
    await editor.press(')');
    await expect(editor).toHaveValue(`team IN (7, "${team.name}")`);
  } finally {
    await request.delete(`/api/teams/${team.id}`, { headers });
    await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
  }
});

test('searches custom multiselect values in the QL builder', async ({ page, request }) => {
  const stamp = Date.now();
  const fieldName = `Approver groups ${stamp}`;
  const field = await createCustomFieldViaAPI(request, {
    name: fieldName,
    field_type: 'multiselect',
    options: JSON.stringify({
      next_id: 3,
      items: [
        { id: 1, label: 'Developers' },
        { id: 2, label: 'Operations approvers' },
      ],
    }),
  });
  const fieldID = field?.id ?? field?.data?.id;

  try {
    await page.goto('/search');
    await page.getByTestId('global-search-add-dynamic-filter').click();

    const filter = page.getByTestId('global-search-dynamic-filter-0');
    await filter.getByTestId('field-selector-trigger').click();
    await page.getByTestId(`field-option-cfid_${fieldID}`).click();

    const valueSearch = page.getByTestId('global-search-dynamic-filter-0-value-search');
    await valueSearch.click();
    await valueSearch.fill('operations');
    await page.getByTestId('global-search-dynamic-filter-0-value-option-2').click();

    await expect(page.getByTestId('ql-query-summary')).toHaveText(`\`cfid_${fieldID}\` = "2"`);
    await expect(valueSearch).toHaveValue('Operations approvers');
  } finally {
    if (fieldID) await deleteCustomFieldViaAPI(request, fieldID);
  }
});
