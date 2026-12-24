import {
  createActionViaAPI,
  executeActionFromUI,
  nodeConfigByType,
  openActionEditor,
  saveAction,
  selectNodeByType,
} from '../fixtures/action-editor-helpers';
import { createCustomFieldViaAPI, createItemViaAPI, createWorkspaceViaAPI, deleteCustomFieldViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('a custom condition fits the sidebar, which can expand, resize and reset', async ({
  page, request,
}) => {
  await page.setViewportSize({ width: 1322, height: 850 });
  const ws = await createWorkspaceViaAPI(request, generateWorkspace('condition-sidebar'));
  const field = await createCustomFieldViaAPI(request, {
    name: `Platforms ${ws.key}`, field_type: 'multiselect',
    options: JSON.stringify({ next_id: 2, items: [{ id: 1, label: 'Web' }] }),
  });
  try {
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Review platforms', trigger_type: 'manual',
      nodes: [
        { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        { id: -2, node_type: 'condition', node_config: JSON.stringify({
          field_name: `custom_field_${field.id}`, operator: 'contains', value: '1',
        }), position_x: 360, position_y: 0 },
      ],
      edges: [{ source_node_id: -1, target_node_id: -2, edge_type: 'default' }],
    });
    await openActionEditor(page, ws.id, action.id);
    await selectNodeByType(page, 'condition');
    const panel = page.getByTestId('action-config-panel');
    const trigger = panel.getByTestId('field-selector-trigger');
    const width = () => panel.evaluate((el) => el.offsetWidth);
    const checkFit = async () => {
      await expect(trigger).toBeInViewport({ ratio: 0.99 });
      await expect.poll(() => panel.evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0);
      await expect(page.getByTestId('action-editor-save')).toBeInViewport({ ratio: 0.99 });
      await expect(panel.getByTestId('action-field-value')).toContainText('Web');
    };
    await expect(trigger).toContainText(field.name);
    await checkFit();
    const initial = await width();
    await trigger.click();
    await expect(page.getByTestId('field-selector-menu')).toBeInViewport({ ratio: 0.99 });
    await page.getByTestId('field-selector-search').press('Escape');
    const expand = page.getByTestId('action-config-expand');
    await expand.click();
    await expect.poll(width).toBeGreaterThan(initial);
    await checkFit();
    await expand.click();
    await expect.poll(width).toBe(initial);
    const handle = page.getByTestId('action-config-resize');
    const bounds = await handle.boundingBox();
    if (!bounds) throw new Error('No divider on the configuration sidebar');
    await handle.hover();
    await page.mouse.down();
    await page.mouse.move(bounds.x - 60, bounds.y + 100);
    await page.mouse.up();
    await expect.poll(width).toBeGreaterThan(initial + 50);
    await handle.dblclick();
    await expect.poll(width).toBe(initial);
    await page.setViewportSize({ width: 1080, height: 800 });
    await checkFit();
  } finally {
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers: { 'Sec-Fetch-Site': 'same-origin' } });
    await deleteCustomFieldViaAPI(request, field.id);
  }
});

test('a saved condition and set field use selected priorities after reopening', async ({
  page, request,
}) => {
  await page.setViewportSize({ width: 1800, height: 1000 });
  const ws = await createWorkspaceViaAPI(request, generateWorkspace('reference-editing'));
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  const root = `/api/v2/workspaces/${ws.id}`;
  try {
    const priorities = (await (await request.get(`${root}/priorities`)).json()).data;
    const [first, second] = priorities;
    const item = await createItemViaAPI(request, ws.id, { title: 'Escalate', priority_id: first.id });
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Escalate priority', trigger_type: 'manual',
      nodes: [
        { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        { id: -2, node_type: 'condition', node_config: JSON.stringify({
          field_name: 'priority_id', operator: 'eq', value: String(second.id),
        }), position_x: 360, position_y: 0 },
        { id: -3, node_type: 'set_field', node_config: JSON.stringify({
          field_name: 'priority_id', value: String(first.id),
        }), position_x: 720, position_y: 0 },
      ],
      edges: [
        { source_node_id: -1, target_node_id: -2, edge_type: 'default' },
        { source_node_id: -2, target_node_id: -3, edge_type: 'true' },
      ],
    });
    await openActionEditor(page, ws.id, action.id);
    for (const [type, before, after] of [
      ['condition', second, first], ['set_field', first, second],
    ] as const) {
      await selectNodeByType(page, type);
      const picker = page.getByTestId('action-field-value').getByTestId('item-picker-trigger');
      await expect(picker).toContainText(before.name);
      await picker.click();
      await page.getByTestId(`action-value-option-${after.id}`).click();
      await expect(picker).toContainText(after.name);
    }
    const saved = (await saveAction(page, ws.id, action.id)).request().postDataJSON();
    expect(nodeConfigByType(saved, 'condition').value).toBe(String(first.id));
    expect(nodeConfigByType(saved, 'set_field').value).toBe(String(second.id));
    await page.setViewportSize({ width: 1440, height: 900 });
    await openActionEditor(page, ws.id, action.id);
    await expect(page.getByTestId('action-node-condition')).toContainText(first.name);
    await expect(page.getByTestId('action-node-set_field')).toContainText(second.name);
    await expect(page.getByTestId('action-node-set_field')).toBeInViewport({ ratio: 0.99 });
    await page.getByTestId('action-editor-cancel').click();
    await executeActionFromUI(page, action.id, item.id, item.title);
    await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
    await expect(page.getByTestId('priority-field')).toContainText(second.name);
  } finally {
    await request.delete(root, { headers });
  }
});

test('choose a parent by key, switch to a custom multiselect and preserve a template', async ({
  page, request,
}) => {
  await page.setViewportSize({ width: 1800, height: 1000 });
  const ws = await createWorkspaceViaAPI(request, generateWorkspace('parent-editing'));
  const field = await createCustomFieldViaAPI(request, {
    name: `Platforms ${ws.key}`, field_type: 'multiselect',
    options: JSON.stringify({ next_id: 13, items: [{ id: 2, label: 'Web' }, { id: 12, label: 'Mobile' }] }),
  });
  try {
    const parent = await createItemViaAPI(request, ws.id, { title: 'Release plan' });
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Select parent', trigger_type: 'manual',
      nodes: [
        { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        { id: -2, node_type: 'set_field', node_config: JSON.stringify({
          field_name: 'assignee_id', value: '{{item.creator_id}}',
        }), position_x: 360, position_y: 0 },
      ],
      edges: [{ source_node_id: -1, target_node_id: -2, edge_type: 'default' }],
    });
    await openActionEditor(page, ws.id, action.id);
    await selectNodeByType(page, 'set_field');
    const panel = page.getByTestId('action-field-value');
    const raw = page.locator('#config-set-field-value');
    await expect(raw).toHaveValue('{{item.creator_id}}');
    await page.getByTestId('action-value-mode').click();
    await expect(panel).toContainText('{{item.creator_id}}');
    await page.getByTestId('action-value-mode').click();
    await expect(raw).toHaveValue('{{item.creator_id}}');
    await page.getByTestId('field-selector-trigger').click();
    await page.getByTestId('field-option-parent').click();
    await page.getByTestId('action-value-mode').click();
    await expect(raw).toHaveValue('');
    await raw.fill(parent.key);
    await page.getByTestId('action-editor-save').click();
    await expect(page.getByTestId('toast')).toContainText('Choose a value or enter a positive ID');
    await page.getByTestId('action-value-mode').click();
    await panel.getByTestId('item-picker-trigger').click();
    await page.getByTestId('action-value-search').fill(parent.key);
    await page.getByTestId(`action-value-option-${parent.id}`).click();
    await expect(panel).toContainText(parent.title);
    const saved = (await saveAction(page, ws.id, action.id)).request().postDataJSON();
    expect(nodeConfigByType(saved, 'set_field').value).toBe(String(parent.id));
    await openActionEditor(page, ws.id, action.id);
    await expect(page.getByTestId('action-node-set_field')).toContainText(parent.key);
    await selectNodeByType(page, 'set_field');
    await page.getByTestId('field-selector-trigger').click();
    await page.getByTestId(`field-option-cfid_${field.id}`).click();
    await panel.getByTestId('item-picker-trigger').click();
    await page.getByTestId('action-value-option-12').click();
    await expect(panel).toContainText('Mobile');
    await expect(panel).not.toContainText('Web');
    await expect(page.getByTestId('action-value-search')).toBeHidden();
    await panel.getByTestId('item-picker-trigger').click();
    await page.getByTestId('action-value-option-2').click();
    await expect(panel).toContainText('Web');
    const options = (await saveAction(page, ws.id, action.id)).request().postDataJSON();
    expect(nodeConfigByType(options, 'set_field')).toMatchObject({ custom_field_id: field.id, value: '[12,2]' });
  } finally {
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers: { 'Sec-Fetch-Site': 'same-origin' } });
    await deleteCustomFieldViaAPI(request, field.id);
  }
});

test('editing an advanced ID preserves an untouched legacy condition and its scope', async ({
  page, request,
}) => {
  await page.setViewportSize({ width: 1800, height: 1000 });
  const ws = await createWorkspaceViaAPI(request, generateWorkspace('legacy-condition'));
  const legacy = { field_name: 'parent.priority_id', operator: 'starts_with', value: 'High' };
  try {
    const parent = await createItemViaAPI(request, ws.id, { title: 'Existing parent' });
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Legacy comparison', trigger_type: 'manual',
      nodes: [
        { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        { id: -2, node_type: 'condition', node_config: JSON.stringify(legacy), position_x: 360, position_y: 0 },
        { id: -3, node_type: 'set_field', node_config: JSON.stringify({
          field_name: 'parent_id', value: '',
        }), position_x: 720, position_y: 0 },
      ],
      edges: [
        { source_node_id: -1, target_node_id: -2, edge_type: 'default' },
        { source_node_id: -2, target_node_id: -3, edge_type: 'true' },
      ],
    });
    await openActionEditor(page, ws.id, action.id);
    await selectNodeByType(page, 'condition');
    await expect(page.locator('#config-condition-value')).toHaveValue(legacy.value);
    await selectNodeByType(page, 'set_field');
    await page.getByTestId('action-value-mode').click();
    await page.locator('#config-set-field-value').fill(String(parent.id));
    const saved = (await saveAction(page, ws.id, action.id)).request().postDataJSON();
    expect(nodeConfigByType(saved, 'condition')).toEqual(legacy);
    await openActionEditor(page, ws.id, action.id);
    await expect(page.getByTestId('action-node-set_field')).toContainText(parent.key);
    await expect(page.getByTestId('action-node-condition')).toContainText(legacy.value);
  } finally {
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers: { 'Sec-Fetch-Site': 'same-origin' } });
  }
});
