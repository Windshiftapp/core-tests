import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { i18n } from '../../stores/i18n.svelte.js';

const mocks = vi.hoisted(() => ({
  sets: vi.fn(),
  types: vi.fn(),
  fields: vi.fn(),
  categories: vi.fn(),
  statuses: vi.fn(),
  workspaces: vi.fn(),
  parent: vi.fn(),
  itemTypes: vi.fn(),
  referenceFields: vi.fn(),
}));
vi.mock('./shared/BaseActionFlowEditor.svelte', async () => ({
  default: (await import('./EditorMetadataHarness.svelte')).default,
}));
vi.mock('@xyflow/svelte', async (original) => ({
  ...(await original()),
  Handle: (await import('../items/ItemDetailChildStub.svelte')).default,
  useUpdateNodeInternals: () => () => {},
}));
vi.mock('../../api/assets.js', async (original) => ({
  ...(await original()),
  assetSets: { getAll: mocks.sets },
  assetTypes: { getAll: mocks.types, getFields: mocks.fields },
  assetCategories: { getAll: mocks.categories },
  assetStatuses: { getAll: mocks.statuses },
}));
vi.mock('../../api/workspaces.js', async (original) => ({
  ...(await original()),
  workspaces: { get: mocks.workspaces, getPriorities: async () => [], getProjects: async () => [] },
}));
vi.mock('../../api/items.js', async (original) => ({
  ...(await original()),
  items: { get: mocks.parent },
}));
vi.mock('../../api/configuration.js', async (original) => ({
  ...(await original()),
  itemTypes: { getAll: mocks.itemTypes },
  customFields: { getAll: mocks.referenceFields },
  linkTypes: { getAll: async () => [] },
  cannedResponses: { getAll: async () => [] },
}));
vi.mock('../../api/actions.js', () => ({
  actions: { getCatalog: async () => ({ nodes: [], triggers: [] }) },
}));
vi.mock('../../api/ai.js', () => ({ actionCapabilities: { getForWorkspace: async () => [] } }));
vi.mock('../../api/planning.js', async (original) => ({
  ...(await original()),
  milestones: { getAll: async () => [] },
  iterations: { getAll: async () => [] },
}));
vi.mock('../../api/teams.js', () => ({ teams: { getAll: async () => [] } }));
vi.mock('../../api/workflows.js', async (original) => ({
  ...(await original()),
  statusCategories: { getAll: async () => [] },
}));
vi.mock('../../api/users.js', async (original) => ({
  ...(await original()),
  getAssignableUsers: async () => [],
  getUsers: async () => [],
}));
vi.mock('../../api/misc.js', async (original) => ({
  ...(await original()),
  labels: { getAll: async () => [] },
}));
vi.mock('../../api/queryLanguage.js', () => ({
  queryLanguage: { getCatalog: async () => ({ fields: [] }) },
}));
vi.mock('../../api/core.js', async (original) => ({
  ...(await original()),
  fetchV2Data: async () => [],
}));
vi.mock('../../stores/agentRuns.svelte.js', () => ({ agentRuns: { subscribe: () => () => {} } }));

import { actionFlowStore } from '../../stores/actionFlowStore.svelte.js';
import { assetActionFlowStore } from '../../stores/assetActionFlowStore.svelte.js';
import AssetActionFlowEditor from '../assets/AssetActionFlowEditor.svelte';
import ActionFlowEditor from './ActionFlowEditor.svelte';

function deferred() {
  let resolve;
  const promise = new Promise((done) => {
    resolve = done;
  });
  return { promise, resolve };
}
function action(
  type = 'create_asset',
  config = { asset_set_id: 1, asset_type_id: 7, title: 'Unsaved title' }
) {
  return {
    id: 9,
    workspace_id: 4,
    set_id: 5,
    name: 'Metadata',
    trigger_type: 'manual',
    trigger_config: '{}',
    nodes: [
      { id: 1, node_type: 'trigger', node_config: '{}', position_x: 10, position_y: 20 },
      {
        id: 2,
        node_type: type,
        node_config: JSON.stringify(config),
        position_x: 400,
        position_y: 100,
      },
    ],
    edges: [
      {
        id: 1,
        source_node_id: 1,
        target_node_id: 2,
        source_handle: 'output',
        target_handle: 'input',
        edge_type: 'default',
      },
    ],
  };
}
const target = () => within(screen.getByTestId('metadata-node-2'));
async function update(config) {
  await fireEvent.input(screen.getByTestId('metadata-next-config'), {
    target: { value: JSON.stringify(config) },
  });
  await fireEvent.click(screen.getByTestId('metadata-apply-config'));
}
beforeEach(async () => {
  vi.resetAllMocks();
  await i18n.setLocale('en');
  mocks.sets.mockResolvedValue([
    { id: 1, name: 'First set' },
    { id: 2, name: 'Second set' },
  ]);
  mocks.types.mockImplementation(async (id) => [{ id: 7, name: `Type in set ${id}` }]);
  mocks.fields.mockResolvedValue([{ custom_field_id: 8, field_name: 'Field name' }]);
  mocks.categories.mockResolvedValue([]);
  mocks.statuses.mockResolvedValue([]);
  mocks.itemTypes.mockResolvedValue([]);
  mocks.referenceFields.mockResolvedValue([]);
  mocks.workspaces.mockImplementation(async (id) => ({ id: Number(id), name: `Workspace ${id}` }));
});
afterEach(() => {
  cleanup();
  actionFlowStore.reset();
  assetActionFlowStore.reset();
});

describe('editor-owned scoped metadata', () => {
  it('keeps a denied parent unavailable without displaying a stale hint or changing the stored target', async () => {
    mocks.parent.mockRejectedValue({ status: 403 });
    const config = { field_name: 'parent_id', value: '42', value_display_name: 'Private title' };
    render(ActionFlowEditor, { action: action('set_field', config) });
    await waitFor(() => expect(mocks.parent).toHaveBeenCalledWith('42', expect.objectContaining({ signal: expect.anything() })));
    await waitFor(() => expect(target().getByTestId('action-node-value-value')).toHaveTextContent('#42 (name unavailable)'));
    expect(target().getByTestId('action-node-value-value')).not.toHaveTextContent('Private title');
    const saved = JSON.parse(screen.getByTestId('metadata-save-payload').textContent);
    expect(JSON.parse(saved.nodes.find((node) => node.node_type === 'set_field').node_config)).toEqual(config);
  });

  it('does not infer or load a destination from an unselected source field', async () => {
    const pending = deferred();
    mocks.referenceFields.mockReturnValue(pending.promise);
    render(ActionFlowEditor, { action: action('update_asset', {}) });
    pending.resolve([
      {
        id: 8,
        name: 'Unselected reference',
        field_type: 'asset',
        field_config: { asset_set_id: 1 },
      },
    ]);
    await pending.promise;
    await tick();
    expect(mocks.types).not.toHaveBeenCalled();
    expect(target().getByTestId('action-node-row-field')).toHaveTextContent('Not selected');
  });
  it('resolves source-field scope without writing inferred IDs into an update-asset config', async () => {
    const pending = deferred();
    mocks.referenceFields.mockReturnValue(pending.promise);
    render(ActionFlowEditor, {
      action: action('update_asset', {
        source_field_id: 'device',
        asset_set_id: 0,
        asset_type_id: 7,
        field_mappings: [],
      }),
    });
    const initial = screen.getByTestId('metadata-save-payload').textContent;
    pending.resolve([
      {
        id: 8,
        name: 'Device reference',
        field_name: 'device',
        field_type: 'asset',
        field_config: { asset_set_id: 1 },
      },
    ]);
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-field')).toHaveTextContent('Device reference')
    );
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-assetType')).toHaveTextContent('Type in set 1')
    );
    expect(target().getByTestId('action-node-row-assetSet')).toHaveTextContent('Any asset set');
    expect(screen.getByTestId('metadata-save-payload').textContent).toBe(initial);
  });
  it('resolves shared graph destinations once without selection or save-payload changes', async () => {
    const source = action();
    source.nodes.push({ ...source.nodes[1], id: 3 });
    render(ActionFlowEditor, { action: source });
    const initial = screen.getByTestId('metadata-save-payload').textContent;
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-assetType')).toHaveTextContent('Type in set 1')
    );
    expect(target().getByTestId('action-node-row-assetSet')).toHaveTextContent('First set');
    expect(mocks.types).toHaveBeenCalledExactlyOnceWith('1');
    await waitFor(() => expect(mocks.fields).toHaveBeenCalledExactlyOnceWith(7));
    expect(screen.getByTestId('metadata-save-payload').textContent).toBe(initial);
    expect(actionFlowStore.selectedNodeId).toBeNull();
  });

  it('drops obsolete destinations and late colliding-ID responses without losing unsaved config', async () => {
    const old = deferred();
    mocks.types.mockImplementation((id) =>
      String(id) === '1' ? old.promise : Promise.resolve([{ id: 7, name: 'Current type' }])
    );
    render(ActionFlowEditor, { action: action() });
    await waitFor(() => expect(mocks.types).toHaveBeenCalledWith('1'));
    await update({ asset_set_id: 2, asset_type_id: 7, title: 'Still unsaved' });
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-assetType')).toHaveTextContent('Current type')
    );
    const currentPayload = screen.getByTestId('metadata-save-payload').textContent;
    old.resolve([{ id: 7, name: 'Stale type' }]);
    await old.promise;
    await tick();
    expect(target().getByTestId('action-node-row-assetType')).toHaveTextContent('Current type');
    expect(target().getByTestId('action-node-row-title')).toHaveTextContent('Still unsaved');
    expect(screen.getByTestId('metadata-save-payload').textContent).toBe(currentPayload);
    expect(mocks.types.mock.calls).toEqual([['1'], ['2']]);
    expect(mocks.fields).toHaveBeenCalledTimes(1);
  });

  it('honors a denied taxonomy without fetching fields by a broader route', async () => {
    mocks.types.mockRejectedValue(new Error('403 forbidden'));
    render(ActionFlowEditor, { action: action() });
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-assetType')).toHaveTextContent(
        'Asset type #7 (name unavailable)'
      )
    );
    expect(mocks.types).toHaveBeenCalledExactlyOnceWith('1');
    expect(mocks.fields).not.toHaveBeenCalled();
  });

  it('does not load a foreign type’s fields through a valid but different set', async () => {
    mocks.types.mockResolvedValue([{ id: 99, name: 'Different set type' }]);
    render(ActionFlowEditor, { action: action() });
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-assetType')).toHaveTextContent(
        'Asset type #7 (name unavailable)'
      )
    );
    expect(mocks.fields).not.toHaveBeenCalled();
  });

  it('ignores pending scope results after unmount', async () => {
    const pending = deferred();
    mocks.types.mockReturnValue(pending.promise);
    const view = render(ActionFlowEditor, { action: action() });
    await waitFor(() => expect(mocks.types).toHaveBeenCalled());
    view.unmount();
    pending.resolve([{ id: 7, name: 'After unmount' }]);
    await pending.promise;
    await tick();
    expect(mocks.fields).not.toHaveBeenCalled();
    expect(screen.queryByTestId('metadata-node-2')).toBeNull();
  });

  it('keeps create-item types and names in the selected workspace despite late responses', async () => {
    const oldTypes = deferred();
    mocks.itemTypes.mockImplementation(({ workspace_id }) =>
      String(workspace_id) === '1'
        ? oldTypes.promise
        : Promise.resolve([{ id: 7, name: 'Current workspace type' }])
    );
    render(AssetActionFlowEditor, {
      action: action('create_item', { workspace_id: 1, item_type_id: 7, title: 'Ticket' }),
    });
    await waitFor(() => expect(mocks.itemTypes).toHaveBeenCalledWith({ workspace_id: '1' }));
    await update({ workspace_id: 2, item_type_id: 7, title: 'Unsaved ticket' });
    await waitFor(() =>
      expect(target().getByTestId('action-node-row-itemType')).toHaveTextContent(
        'Current workspace type'
      )
    );
    oldTypes.resolve([{ id: 7, name: 'Wrong workspace type' }]);
    await oldTypes.promise;
    await tick();
    expect(target().getByTestId('action-node-row-workspace')).toHaveTextContent('Workspace 2');
    expect(target().getByTestId('action-node-row-itemType')).toHaveTextContent(
      'Current workspace type'
    );
    expect(target().getByTestId('action-node-row-title')).toHaveTextContent('Unsaved ticket');
    expect(mocks.itemTypes.mock.calls).toEqual([[{ workspace_id: '1' }], [{ workspace_id: '2' }]]);
  });
});
