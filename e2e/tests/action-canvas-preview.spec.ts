import { createActionViaAPI, saveAction } from '../fixtures/action-editor-helpers';
import { createCustomFieldViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';

const baseURL = process.env.BASE_URL || 'http://localhost:8080';
const headers = { 'Sec-Fetch-Site': 'same-origin' };

for (const order of ['action-first', 'statuses-first'] as const) {
  test(`C01 ${order}: current status name appears without selecting the node`, async ({
    page,
    request,
  }) => {
    await page.setViewportSize({ width: 1920, height: 1080 });
    const stamp = Date.now();
    const ws = await createWorkspaceViaAPI(request, {
      name: `preview-${order}-${stamp}`,
      key: `${order === 'action-first' ? 'PVA' : 'PVS'}${stamp.toString().slice(-7)}`,
    });
    try {
      const statusResponse = await request.get(`${baseURL}/api/v2/workspaces/${ws.id}/statuses`, {
        headers,
      });
      expect(statusResponse.status()).toBe(200);
      const statuses = (await statusResponse.json()).data;
      const status = statuses[0];
      expect(status).toBeDefined();
      const action = await createActionViaAPI(request, ws.id, {
        name: `Preview ${order}`,
        trigger_type: 'manual',
        nodes: [
          { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
          {
            id: -2,
            node_type: 'transition_item',
            node_config: JSON.stringify({ target: { mode: 'explicit', status_id: status.id } }),
            position_x: 360,
            position_y: 0,
          },
          {
            id: -3,
            node_type: 'add_comment',
            node_config: JSON.stringify({ content: 'Original content', is_private: false }),
            position_x: 360,
            position_y: 300,
          },
        ],
        edges: [{ source_node_id: -1, target_node_id: -2, edge_type: 'default' }],
      });
      let release!: () => void;
      const held = new Promise<void>((resolve) => {
        release = resolve;
      });
      const delayedPath =
        order === 'action-first'
          ? `/api/v2/workspaces/${ws.id}/statuses`
          : `/api/v2/workspaces/${ws.id}/actions/${action.id}`;
      let requested!: () => void;
      const requestSeen = new Promise<void>((resolve) => {
        requested = resolve;
      });
      await page.route(`**${delayedPath}`, async (route) => {
        requested();
        await held;
        await route.continue();
      });
      try {
        let draggedPosition: string | undefined;
        const waitForStatuses = () =>
          page.waitForResponse(
            (response) =>
              new URL(response.url()).pathname === `/api/v2/workspaces/${ws.id}/statuses` &&
              response.ok()
          );
        const statusesReady = order === 'statuses-first' ? waitForStatuses() : null;
        await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
        await requestSeen;
        if (order === 'action-first') {
          await expect(page.getByTestId('action-node-transition_item')).toBeVisible();
          await page.getByTestId('action-node-add_comment').click();
          await page.locator('#config-comment-content').fill('Unsaved edit survives metadata');
          await page.getByTestId('action-editor-clear-selection').click();
          const comment = page.getByTestId('action-node-add_comment');
          const originalPosition = await comment.evaluate(
            (node) => node.parentElement?.style.transform
          );
          const box = await comment.boundingBox();
          expect(box).not.toBeNull();
          if (!box) throw new Error('Comment node has no bounding box');
          await page.mouse.move(box.x + 20, box.y + 15);
          await page.mouse.down();
          await page.mouse.move(box.x - 10, box.y - 10, { steps: 5 });
          await page.mouse.up();
          await expect
            .poll(() => comment.evaluate((node) => node.parentElement?.style.transform))
            .not.toBe(originalPosition);
          draggedPosition = await comment.evaluate((node) => node.parentElement?.style.transform);
          await comment.click();
        } else {
          await statusesReady;
        }
        const statusesLoaded = statusesReady ?? waitForStatuses();
        release();
        await statusesLoaded;
        await expect(page.getByTestId('action-node-transition_item')).toContainText(status.name);
        if (order === 'action-first') {
          await expect(page.locator('#config-comment-content')).toHaveValue(
            'Unsaved edit survives metadata'
          );
          await expect(page.getByTestId('action-node-add_comment')).toContainText(
            'Unsaved edit survives metadata'
          );
          expect(
            await page
              .getByTestId('action-node-add_comment')
              .evaluate((node) => node.parentElement?.style.transform)
          ).toBe(draggedPosition);
          await saveAction(page, ws.id, action.id);
          await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
          await expect(page.getByTestId('action-node-add_comment')).toContainText(
            'Unsaved edit survives metadata'
          );
          expect(
            await page
              .getByTestId('action-node-add_comment')
              .evaluate((node) => node.parentElement?.style.transform)
          ).toBe(draggedPosition);
        }
      } finally {
        release();
        await page.unrouteAll({ behavior: 'wait' });
      }
    } finally {
      await request.delete(`${baseURL}/api/v2/workspaces/${ws.id}`, { headers });
    }
  });
}

for (const domain of ['workspace', 'asset'] as const) {
  test(`${domain}: connect trigger, condition branches and steps in both orientations and reload`, async ({
    page,
    request,
  }) => {
    await page.setViewportSize({ width: 1920, height: 1080 });
    const stamp = Date.now();
    const nodes = [
      { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
      {
        id: 2,
        node_type: 'condition',
        node_config: JSON.stringify({ field_name: 'title', operator: 'eq', value: 'Example' }),
        position_x: 400,
        position_y: 0,
      },
      {
        id: 3,
        node_type: 'set_field',
        node_config: JSON.stringify({ field_name: 'title', value: 'True result' }),
        position_x: 800,
        position_y: 0,
      },
      {
        id: 4,
        node_type: 'set_status',
        node_config: JSON.stringify({ status_id: 1 }),
        position_x: 800,
        position_y: 350,
      },
    ];
    const edges = [{ source_node_id: 3, target_node_id: 4, edge_type: 'default' }];
    let workspaceId: number | undefined;
    let setId: number | undefined;
    try {
      let actionId: number;
      if (domain === 'workspace') {
        const ws = await createWorkspaceViaAPI(request, {
          name: `preview-connections-${stamp}`,
          key: `PVC${stamp.toString().slice(-7)}`,
        });
        workspaceId = ws.id;
        const action = await createActionViaAPI(request, ws.id, {
          name: 'Preview connections',
          trigger_type: 'manual',
          nodes,
          edges,
        });
        actionId = action.id;
        await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
      } else {
        const setResponse = await request.post('/api/v2/asset-sets', {
          headers,
          data: { name: `Preview set ${stamp}` },
        });
        expect(setResponse.status()).toBe(201);
        setId = (await setResponse.json()).data.id;
        const typeResponse = await request.post(`/api/v2/asset-sets/${setId}/types`, {
          headers,
          data: { name: `Scoped server ${stamp}` },
        });
        expect(typeResponse.status()).toBe(201);
        const assetType = (await typeResponse.json()).data;
        const response = await request.post(`/api/asset-sets/${setId}/actions`, {
          headers,
          data: {
            name: 'Preview connections',
            trigger_type: 'manual',
            trigger_config: JSON.stringify({ asset_type_id: assetType.id }),
            nodes,
            edges,
          },
        });
        expect(response.status(), await response.text()).toBe(201);
        actionId = (await response.json()).id;
        await page.goto('/assets/settings');
        await page.locator('#asset-manager-set-picker').click();
        await page.getByTestId(`asset-manager-set-${setId}`).click();
        await page.getByTestId('asset-automations-tab').click();
        await page.getByTestId(`action-edit-${actionId}`).click();
        await expect(page.getByTestId('action-node-row-fieldScope')).toContainText(assetType.name);
      }
      const trigger = page.getByTestId('action-node-trigger');
      const condition = page.getByTestId('action-node-condition');
      const step = page.getByTestId('action-node-set_field');
      const other = page.getByTestId('action-node-set_status');
      await expect(condition).toBeVisible();
      for (const node of [trigger, condition, step, other]) {
        await expect(node).toBeInViewport({ ratio: 0.99 });
      }
      const assertBranchPresentation = async (orientation: 'horizontal' | 'vertical') => {
        const colors: string[] = [];
        for (const [branch, text] of [
          ['true', 'Yes'],
          ['false', 'No'],
        ] as const) {
          const label = condition.getByTestId(`action-node-branch-label-${branch}`);
          const handle = condition.getByTestId(`action-node-handle-${branch}`);
          await expect(label).toBeVisible();
          await expect(label).toHaveText(text);
          await expect
            .poll(async () => {
              const labelBox = await label.boundingBox();
              const handleBox = await handle.boundingBox();
              if (!labelBox || !handleBox) throw new Error('Branch has no bounding box');
              return orientation === 'horizontal'
                ? Math.abs(labelBox.y + labelBox.height / 2 - handleBox.y - handleBox.height / 2)
                : Math.abs(labelBox.x + labelBox.width / 2 - handleBox.x - handleBox.width / 2);
            })
            .toBeLessThan(2);
          const labelBox = await label.boundingBox();
          const handleBox = await handle.boundingBox();
          if (!labelBox || !handleBox) throw new Error('Branch has no bounding box');
          const gap =
            orientation === 'horizontal'
              ? labelBox.x - handleBox.x - handleBox.width
              : labelBox.y - handleBox.y - handleBox.height;
          expect(gap).toBeGreaterThanOrEqual(0);
          expect(gap).toBeLessThan(16);
          const labelColor = await label.evaluate((element) => getComputedStyle(element).color);
          await expect(handle).toHaveCSS('background-color', labelColor);
          colors.push(labelColor);
        }
        expect(colors[0]).not.toBe(colors[1]);
      };
      await assertBranchPresentation('horizontal');
      await expect(trigger.getByTestId('action-node-handle-input')).toHaveCount(0);
      await trigger.getByTestId('action-node-handle-output').click();
      await condition.getByTestId('action-node-handle-input').click();
      await expect(page.getByTestId('action-edge')).toHaveCount(2);
      await page.getByTestId('action-editor-clear-selection').click();
      await page.getByTestId('action-editor-direction').click();
      await expect(condition.getByTestId('action-node-handle-false')).toHaveAttribute(
        'data-handlepos',
        'bottom'
      );
      await assertBranchPresentation('vertical');
      await condition.getByTestId('action-node-handle-false').click();
      await other.getByTestId('action-node-handle-input').click();
      await expect(page.getByTestId('action-edge-branch-false')).toHaveText('No');
      await page.getByTestId('action-editor-clear-selection').click();
      await page.getByTestId('action-editor-direction').click();
      await expect(condition.getByTestId('action-node-handle-true')).toHaveAttribute(
        'data-handlepos',
        'right'
      );
      await assertBranchPresentation('horizontal');
      await condition.getByTestId('action-node-handle-true').click();
      await step.getByTestId('action-node-handle-input').click();
      await expect(page.getByTestId('action-edge-branch-true')).toHaveText('Yes');
      await expect(page.getByTestId('action-edge')).toHaveCount(4);
      if (domain === 'workspace') {
        if (!workspaceId) throw new Error('Connection workspace was not created');
        await saveAction(page, workspaceId, actionId);
        await page.goto(`/workspaces/${workspaceId}/actions/${actionId}`);
      } else {
        await page.getByTestId('action-editor-save').click();
        await page.getByTestId(`action-edit-${actionId}`).click();
      }
      await expect(page.getByTestId('action-edge')).toHaveCount(4);
      await expect(page.getByTestId('action-edge-branch-true')).toHaveText('Yes');
      await expect(page.getByTestId('action-edge-branch-false')).toHaveText('No');
    } finally {
      if (workspaceId) await request.delete(`/api/v2/workspaces/${workspaceId}`, { headers });
      if (setId) await request.delete(`/api/v2/asset-sets/${setId}`, { headers });
    }
  });
}

test('C02–C08: configured effects, trigger filters and manual access update visibly and persist', async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  const stamp = Date.now();
  const ws = await createWorkspaceViaAPI(request, {
    name: `Preview effects ${stamp}`,
    key: `PVE${stamp.toString().slice(-7)}`,
  });
  const field = await createCustomFieldViaAPI(request, {
    name: `Risk ${stamp}`,
    field_type: 'text',
  });
  try {
    const rolesResponse = await request.get('/api/v2/workspace-roles', { headers });
    const roles = (await rolesResponse.json()).data;
    const role = roles.find((entry: { name: string }) => entry.name === 'Viewer');
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Preview effects',
      trigger_type: 'status_transition',
      trigger_config: JSON.stringify({ to_status_category_completed: true }),
      nodes: [
        { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        {
          id: 2,
          node_type: 'set_field',
          node_config: JSON.stringify({
            target: 'custom_field',
            custom_field_id: field.id,
            field_name: '',
            value: 'High',
          }),
          position_x: 400,
          position_y: 0,
        },
        {
          id: 3,
          node_type: 'execute_script',
          node_config: JSON.stringify({ source: 'return "never-preview-exec";' }),
          position_x: 800,
          position_y: 0,
        },
        {
          id: 4,
          node_type: 'notify_user',
          node_config: JSON.stringify({
            recipients: ['assignee', 'creator'],
            message: 'Important update',
            include_link: false,
          }),
          position_x: 1200,
          position_y: 0,
        },
      ],
      edges: [
        { source_node_id: 1, target_node_id: 2, edge_type: 'default' },
        { source_node_id: 2, target_node_id: 3, edge_type: 'default' },
        { source_node_id: 3, target_node_id: 4, edge_type: 'default' },
      ],
    });
    const trigger = page.getByTestId('action-node-trigger');
    await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
    await expect(trigger.getByTestId('action-node-row-from')).toContainText('Any status');
    await expect(trigger.getByTestId('action-node-row-to')).toContainText('Any completed status');
    await expect(page.getByTestId('action-node-set_field')).toContainText(field.name);
    await expect(page.getByTestId('action-node-set_field')).toContainText('High');
    await expect(page.getByTestId('action-node-execute_script')).toContainText('1 line configured');
    await expect(page.getByTestId('action-node-execute_script')).not.toContainText(
      'never-preview-exec'
    );
    await expect(page.getByTestId('action-node-notify_user')).toContainText('Assignee, Creator');
    await expect(page.getByTestId('action-node-row-includeLink')).toContainText('No');
    await trigger.click();
    await page.locator('#config-trigger-type-0').click();
    await page.locator('#config-trigger-type-0-option-item_created').click();
    await expect(trigger.getByTestId('action-node-row-from')).toHaveCount(0);
    await expect(trigger.getByTestId('action-node-row-itemType')).toContainText('Any item type');
    await page.locator('#config-trigger-type-0').click();
    await page.locator('#config-trigger-type-0-option-manual').click();
    await expect(trigger.getByTestId('action-node-row-access')).toContainText(
      'All workspace editors'
    );
    await page.locator('#manual-action-role-selector-input').click();
    await page.getByTestId(`role-picker-option-${role.id}`).click();
    await expect(trigger.getByTestId('action-node-row-access')).toContainText('Viewer');
    await saveAction(page, ws.id, action.id);
    await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
    await expect(trigger.getByTestId('action-node-row-access')).toContainText('Viewer');
    await expect(page.getByTestId('action-node-set_field')).toContainText(field.name);
  } finally {
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers });
    await request.delete(`/api/v2/custom-fields/${field.id}`, { headers });
  }
});

test('denied status names stay unavailable without a broader-access retry', async ({
  page,
  request,
  allowConsoleError,
}) => {
  const stamp = Date.now();
  const ws = await createWorkspaceViaAPI(request, {
    name: `Preview denied ${stamp}`,
    key: `PVD${stamp.toString().slice(-7)}`,
  });
  try {
    const statusResponse = await request.get(`/api/v2/workspaces/${ws.id}/statuses`, { headers });
    const status = (await statusResponse.json()).data[0];
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Denied name',
      trigger_type: 'manual',
      nodes: [
        { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        {
          id: 2,
          node_type: 'set_status',
          node_config: JSON.stringify({ status_id: status.id }),
          position_x: 400,
          position_y: 0,
        },
      ],
      edges: [{ source_node_id: 1, target_node_id: 2, edge_type: 'default' }],
    });
    const path = `/api/v2/workspaces/${ws.id}/statuses`;
    allowConsoleError(new RegExp(`${path}.*403`));
    allowConsoleError(/Failed to load statuses: Error: Status names denied(?:\n|$)/);
    let requests = 0;
    let broadRequests = 0;
    page.on('request', (request) => {
      if (new URL(request.url()).pathname === '/api/v2/statuses') broadRequests++;
    });
    await page.route(`**${path}`, async (route) => {
      requests++;
      await route.fulfill({
        status: 403,
        contentType: 'application/json',
        body: JSON.stringify({ error: { code: 'forbidden', message: 'Status names denied' } }),
      });
    });
    await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
    await expect(page.getByTestId('action-node-row-target')).toHaveText(
      `Target: Status #${status.id} (name unavailable)`
    );
    await expect(page.getByTestId('action-node-set_status')).not.toContainText(status.name);
    expect(requests).toBe(1);
    expect(broadRequests).toBe(0);
  } finally {
    await page.unrouteAll({ behavior: 'wait' });
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers });
  }
});

test('asset destination names load before selection and shared panels save a changed destination', async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  const stamp = Date.now();
  const ws = await createWorkspaceViaAPI(request, {
    name: `Preview destinations ${stamp}`,
    key: `PVT${stamp.toString().slice(-7)}`,
  });
  const sets: Array<{ id: number; name: string; type: { id: number; name: string } }> = [];
  try {
    for (const name of ['First', 'Second']) {
      const response = await request.post('/api/v2/asset-sets', {
        headers,
        data: { name: `${name} preview ${stamp}` },
      });
      expect(response.status()).toBe(201);
      const set = (await response.json()).data;
      const typeResponse = await request.post(`/api/v2/asset-sets/${set.id}/types`, {
        headers,
        data: { name: `${name} server ${stamp}` },
      });
      expect(typeResponse.status()).toBe(201);
      sets.push({ ...set, type: (await typeResponse.json()).data });
    }
    const [first, second] = sets;
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Scoped create asset',
      trigger_type: 'manual',
      nodes: [
        { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        {
          id: 2,
          node_type: 'create_asset',
          node_config: JSON.stringify({
            asset_set_id: first.id,
            asset_type_id: first.type.id,
            title: 'Device {{item.title}}',
            description: '',
            asset_tag: '',
            category_id: null,
            status_id: null,
            field_mappings: [],
          }),
          position_x: 400,
          position_y: 0,
        },
      ],
      edges: [{ source_node_id: 1, target_node_id: 2, edge_type: 'default' }],
    });
    const typePath = `/api/v2/asset-sets/${first.id}/types`;
    let typeRequests = 0;
    page.on('request', (request) => {
      if (new URL(request.url()).pathname === typePath) typeRequests++;
    });
    await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
    const node = page.getByTestId('action-node-create_asset');
    await expect(node.getByTestId('action-node-row-assetSet')).toContainText(first.name);
    await expect(node.getByTestId('action-node-row-assetType')).toContainText(first.type.name);
    await expect(node.getByTestId('action-node-row-initialStatus')).toContainText(
      'Asset set default'
    );
    expect(typeRequests).toBe(1);
    await node.click();
    await expect(page.locator('#asset-type')).toContainText(first.type.name);
    expect(typeRequests).toBe(1);
    await page.locator('#asset-set').click();
    await page.locator(`#asset-set-option-${second.id}`).click();
    await expect(node.getByTestId('action-node-row-assetSet')).toContainText(second.name);
    await expect(node.getByTestId('action-node-row-assetType')).toContainText('Not selected');
    await page.locator('#asset-type').click();
    await page.locator(`#asset-type-option-${second.type.id}`).click();
    await page.locator('#asset-title').fill('Saved device');
    await expect(node.getByTestId('action-node-row-assetType')).toContainText(second.type.name);
    await expect(node.getByTestId('action-node-row-title')).toContainText('Saved device');
    await saveAction(page, ws.id, action.id);
    await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
    await expect(node.getByTestId('action-node-row-assetSet')).toContainText(second.name);
    await expect(node.getByTestId('action-node-row-assetType')).toContainText(second.type.name);
    await expect(node.getByTestId('action-node-row-title')).toContainText('Saved device');
  } finally {
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers });
    for (const set of sets) await request.delete(`/api/v2/asset-sets/${set.id}`, { headers });
  }
});

test('asset create-item resolves its destination workspace and scoped type before panel selection', async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  const stamp = Date.now();
  const ws = await createWorkspaceViaAPI(request, {
    name: `Target support ${stamp}`,
    key: `PVI${stamp.toString().slice(-7)}`,
  });
  let setId: number | undefined;
  try {
    const typeResponse = await request.get(`/api/v2/workspaces/${ws.id}/item-types`, { headers });
    const itemType = (await typeResponse.json()).data[0];
    const setResponse = await request.post('/api/v2/asset-sets', {
      headers,
      data: { name: `Ticket source ${stamp}` },
    });
    expect(setResponse.status()).toBe(201);
    setId = (await setResponse.json()).data.id;
    const response = await request.post(`/api/asset-sets/${setId}/actions`, {
      headers,
      data: {
        name: 'Create scoped ticket',
        trigger_type: 'manual',
        trigger_config: '{}',
        nodes: [
          { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
          {
            id: 2,
            node_type: 'create_item',
            node_config: JSON.stringify({
              workspace_id: ws.id,
              item_type_id: itemType.id,
              title: 'Original ticket',
            }),
            position_x: 400,
            position_y: 0,
          },
        ],
        edges: [{ source_node_id: 1, target_node_id: 2, edge_type: 'default' }],
      },
    });
    expect(response.status()).toBe(201);
    const action = await response.json();
    await page.goto('/assets/settings');
    await page.locator('#asset-manager-set-picker').click();
    await page.getByTestId(`asset-manager-set-${setId}`).click();
    await page.getByTestId('asset-automations-tab').click();
    await page.getByTestId(`action-edit-${action.id}`).click();
    const node = page.getByTestId('action-node-create_item');
    await expect(node.getByTestId('action-node-row-workspace')).toContainText(ws.name);
    await expect(node.getByTestId('action-node-row-itemType')).toContainText(itemType.name);
    await node.click();
    await expect(page.locator('#create-item-type')).toContainText(itemType.name);
    await page.locator('#create-item-title').fill('Saved destination ticket');
    await page.getByTestId('action-editor-save').click();
    await page.getByTestId(`action-edit-${action.id}`).click();
    await expect(node.getByTestId('action-node-row-title')).toContainText(
      'Saved destination ticket'
    );
    await expect(node.getByTestId('action-node-row-workspace')).toContainText(ws.name);
    await expect(node.getByTestId('action-node-row-itemType')).toContainText(itemType.name);
  } finally {
    if (setId) await request.delete(`/api/v2/asset-sets/${setId}`, { headers });
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers });
  }
});

test('compact and keyboard tooltip DOM never exposes HTTP or script secrets', async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  const stamp = Date.now();
  const ws = await createWorkspaceViaAPI(request, {
    name: `Preview safety ${stamp}`,
    key: `PVH${stamp.toString().slice(-7)}`,
  });
  try {
    const secrets = [
      'url-password',
      'query-secret',
      'fragment-secret',
      'body-secret',
      'header-secret',
      'script-secret',
    ];
    const action = await createActionViaAPI(request, ws.id, {
      name: 'Safe previews',
      trigger_type: 'manual',
      nodes: [
        { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        {
          id: 2,
          node_type: 'http_request',
          node_config: JSON.stringify({
            method: 'POST',
            url_template:
              'https://alice:url-password@example.test/path?token=query-secret#fragment-secret',
            body: '{"password":"body-secret"}',
            headers: { 'X-Preview-Header': 'header-secret' },
            output_field: 'response',
          }),
          position_x: 400,
          position_y: 0,
        },
        {
          id: 3,
          node_type: 'execute_script',
          node_config: JSON.stringify({
            source: 'globalThis.previewExecuted = true; return "script-secret";',
          }),
          position_x: 800,
          position_y: 0,
        },
      ],
      edges: [
        { source_node_id: 1, target_node_id: 2, edge_type: 'default' },
        { source_node_id: 2, target_node_id: 3, edge_type: 'default' },
      ],
    });
    await page.goto(`/workspaces/${ws.id}/actions/${action.id}`);
    const http = page.getByTestId('action-node-http_request');
    const script = page.getByTestId('action-node-execute_script');
    await expect(http.getByTestId('action-node-row-headers')).toContainText('X-Preview-Header');
    await expect(http.getByTestId('action-node-row-body')).toContainText(
      'Configured (object); contents hidden'
    );
    await expect(script.getByTestId('action-node-row-output')).toContainText('script_result');
    for (const node of [http, script])
      for (const secret of secrets) await expect(node).not.toContainText(secret);
    for (const [node, key] of [
      [http, 'url'],
      [http, 'headers'],
      [http, 'body'],
      [script, 'source'],
    ] as const) {
      await node.getByTestId(`action-node-value-${key}`).focus();
      const tooltip = page.getByTestId('tooltip');
      await expect(tooltip).toBeVisible();
      const detail = await tooltip.textContent();
      if (detail === null) throw new Error('Tooltip has no text');
      expect(detail.length).toBeLessThanOrEqual(1000);
      for (const secret of secrets) await expect(tooltip).not.toContainText(secret);
      await page.keyboard.press('Escape');
      await expect(tooltip).toBeHidden();
    }
    expect(
      await page.evaluate(() => (window as Window & { previewExecuted?: boolean }).previewExecuted)
    ).toBeUndefined();
    await http.getByTestId('action-node-header').click();
    await page
      .locator('#config-http-url')
      .fill('{{unsafe-host-secret}}/malformed?token=unsafe-query-secret');
    await page.getByTestId('action-editor-clear-selection').click();
    await expect(http.getByTestId('action-node-row-url')).toContainText(
      'URL configured (template or unavailable safe URL)'
    );
    await http.getByTestId('action-node-value-url').focus();
    const safeTooltip = page.getByTestId('tooltip');
    await expect(safeTooltip).toBeVisible();
    for (const secret of ['unsafe-host-secret', 'unsafe-query-secret']) {
      await expect(http).not.toContainText(secret);
      await expect(safeTooltip).not.toContainText(secret);
    }
  } finally {
    await request.delete(`/api/v2/workspaces/${ws.id}`, { headers });
  }
});
