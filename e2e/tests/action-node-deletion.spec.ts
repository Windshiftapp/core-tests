import {
  createActionViaAPI,
  openActionEditor,
  saveAction,
  selectNodeByType,
} from '../fixtures/action-editor-helpers';
import { createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { test as base, expect } from '../fixtures/errors';

const test = base.extend<{ editor: { workspaceId: number; actionId: number } }>({
  editor: async ({ page, request, browserName, allowConsoleError }, use, testInfo) => {
    if (browserName === 'webkit') {
      allowConsoleError(/Viewport argument key "interactive-widget" not recognized and ignored\.$/);
    }
    await page.setViewportSize({ width: 1920, height: 1080 });
    const stamp = Date.now();
    const ws = await createWorkspaceViaAPI(request, {
      name: `Node deletion ${testInfo.workerIndex} ${stamp}`,
      key: `ND${testInfo.workerIndex}${stamp.toString().slice(-7)}`,
      description: 'Action editor node deletion',
    });
    try {
      const action = await createActionViaAPI(request, ws.id, {
        name: 'Delete a node',
        trigger_type: 'manual',
        nodes: [
          { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
          {
            id: -2,
            node_type: 'add_comment',
            node_config: JSON.stringify({ content: 'Draft', is_private: false }),
            position_x: 320,
            position_y: 160,
          },
        ],
        edges: [{ source_node_id: -1, target_node_id: -2, edge_type: 'default' }],
      });
      await openActionEditor(page, ws.id, action.id);
      await expect(page.getByTestId('action-edge')).toHaveCount(1);
      await use({ workspaceId: ws.id, actionId: action.id });
    } finally {
      await request.delete(`/api/v2/workspaces/${ws.id}`, {
        headers: { 'Sec-Fetch-Site': 'same-origin' },
      });
    }
  },
});

test('Backspace deletes a selected node without navigating or interfering with typing', {
  tag: '@critical-browser',
}, async ({ page, editor }) => {
  const editorURL = page.url();
  await selectNodeByType(page, 'add_comment');
  const content = page.locator('#config-comment-content');
  await content.press('End');
  await content.press('Backspace');
  await expect(content).toHaveValue('Draf');
  await expect(page.getByTestId('action-node-add_comment')).toBeVisible();

  await selectNodeByType(page, 'add_comment');
  const keys = await page.evaluateHandle(() => {
    const events: KeyboardEvent[] = [];
    window.addEventListener('keydown', (e) => events.push(e), { capture: true, once: true });
    return events;
  });
  await page.keyboard.press('Backspace');
  expect(await keys.evaluate(([event]) => event.defaultPrevented)).toBe(true);
  await expect(page).toHaveURL(editorURL);
  await expect(page.getByTestId('action-node-add_comment')).toHaveCount(0);
  await expect(page.getByTestId('action-editor-clear-selection')).toHaveCount(0);
  await expect(page.getByTestId('action-edge')).toHaveCount(0);
  await saveAction(page, editor.workspaceId, editor.actionId);
  await page.getByTestId(`action-edit-${editor.actionId}`).click();
  await expect(page.getByTestId('action-node-trigger')).toBeVisible();
  await expect(page.getByTestId('action-node-add_comment')).toHaveCount(0);
  await expect(page.getByTestId('action-edge')).toHaveCount(0);
});

test('Delete Node removes a step and its connection but the trigger is protected', async ({
  page,
  editor,
}) => {
  const remove = page.getByTestId('action-editor-delete-node');
  await selectNodeByType(page, 'trigger');
  await expect(page.getByTestId('trigger-add')).toBeVisible();
  await expect(remove).toHaveCount(0);
  await page.keyboard.press('Backspace');
  await expect(page.getByTestId('action-node-trigger')).toBeVisible();
  await expect(page.getByTestId('action-edge')).toHaveCount(1);

  await selectNodeByType(page, 'add_comment');
  await expect(remove).toHaveText('Delete Node');
  await remove.click();
  await expect(page.getByTestId('action-node-add_comment')).toHaveCount(0);
  await expect(page.getByTestId('action-edge')).toHaveCount(0);
  await expect(remove).toHaveCount(0);
  await saveAction(page, editor.workspaceId, editor.actionId);
  await expect(page.getByTestId(`action-card-${editor.actionId}`)).toBeVisible();
});

test('Backspace targets the newly added step and Delete can remove just an edge', async ({
  page,
  editor,
}) => {
  await selectNodeByType(page, 'add_comment');
  await page.getByTestId('action-palette-condition').click();
  await expect(page.getByTestId('action-node-condition')).toBeVisible();
  await expect(page.locator('#config-condition-value')).toBeVisible();
  await page.keyboard.press('Backspace');
  await expect(page.getByTestId('action-node-condition')).toHaveCount(0);
  await expect(page.getByTestId('action-node-add_comment')).toBeVisible();
  await page.getByTestId('action-edge').click();
  await page.keyboard.press('Delete');
  await expect(page.getByTestId('action-edge')).toHaveCount(0);
  await expect(page.getByTestId('action-node-trigger')).toBeVisible();
  await expect(page.getByTestId('action-node-add_comment')).toBeVisible();
  await saveAction(page, editor.workspaceId, editor.actionId);
  await expect(page.getByTestId(`action-card-${editor.actionId}`)).toBeVisible();
});
