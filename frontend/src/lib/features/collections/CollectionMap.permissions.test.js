import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
import CollectionMap from './CollectionMap.svelte';

const data = vi.hoisted(() => ({
  workspace: { id: 20, key: 'TE', name: 'Example' },
  root: { id: 1, item_type_id: 2, workspace_id: 20, title: 'Parent' },
  child: {
    id: 5,
    item_type_id: 3,
    workspace_id: 20,
    title: 'Child',
    priority_id: 7,
    status_id: 8,
    iteration_id: 4,
    milestone_ids: [9],
    assignee_id: 11,
    parent_id: 1,
  },
  dimension: 'priority',
  create: vi.fn().mockResolvedValue({ id: 12, workspace_id: 20 }),
  update: vi.fn(),
  transition: vi.fn(),
  reload: vi.fn(),
  getAll: vi.fn(),
  reconcile: vi.fn(),
}));
vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 7, is_system_admin: false } },
}));
vi.mock('../../stores/i18n.svelte.js', async (orig) => ({ ...(await orig()), t: (key) => key }));
vi.mock('../../stores/capabilities.svelte.js', () => ({ capabilitiesStore: { has: () => true } }));
vi.mock('../../stores/collectionPreferences.svelte.js', () => ({
  collectionPreferences: { viewStateValue: () => data.dimension },
}));
vi.mock('../../stores/collectionContext.js', () => ({
  reloadCollection: data.reload,
  scheduleCollectionReconciliation: data.reconcile,
  collectionStore: { loading: false, collectionName: 'Default', collectionTotal: 2 },
}));
vi.mock('../../stores/workspaces.svelte.js', async () => {
  const { readable } = await import('svelte/store');
  return {
    workspacesStore: {
      ...readable({
        loaded: true,
        regularWorkspaces: [data.workspace, { id: 30, key: 'OTHER', name: 'Other' }],
      }),
      load: vi.fn(),
    },
  };
});
vi.mock('../../stores/workspaceGradient.svelte.js', () => ({
  loadWorkspaceGradient: vi.fn(),
  useGradientStyles: () => ({ cardStyle: () => '' }),
}));
vi.mock('../../stores/workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: {
    workspace: data.workspace,
    initialize: vi.fn(),
    statuses: [{ id: 8, category_id: 6, name: 'In progress' }],
    statusCategories: [{ id: 6, name: 'Active' }],
    priorities: [{ id: 7, name: 'High' }],
    users: [{ id: 11, name: 'User' }],
    hydrateUsers: vi.fn(),
    iterations: [{ id: 4, name: 'Sprint' }],
    milestones: [{ id: 9, name: 'Release' }],
    itemTypes: [
      { id: 2, name: 'Epic', hierarchy_level: 0 },
      { id: 3, name: 'Story', hierarchy_level: 1 },
    ],
  },
}));
vi.mock('../../composables/useCollectionHierarchy.svelte.js', () => ({
  useCollectionHierarchy: () => ({
    hierarchyIndex: { roots: [data.root] },
    getChildren: (id) => (id === 1 ? [data.child] : []),
    allItems: [data.root, data.child],
  }),
}));
vi.mock('../../composables/useCollectionEventStream.svelte.js', () => ({
  useCollectionEventStream: vi.fn(),
}));
vi.mock('../../api/items.js', () => ({
  items: { create: data.create, update: data.update, transition: data.transition, getAll: data.getAll },
}));
vi.mock('./SubFilterBar.svelte', () => ({ default: () => {} }));
vi.mock('./CollectionHierarchyLoadMore.svelte', () => ({ default: () => {} }));
vi.mock('./CollectionLevelFilter.svelte', () => ({ default: () => {} }));
vi.mock('./CollectionViewSwitcher.svelte', () => ({ default: () => {} }));
afterEach(() => {
  cleanup();
  workspacePermissions.clear();
  vi.clearAllMocks();
  data.dimension = 'priority';
});
test('view-only map has no create or inline editing', async () => {
  workspacePermissions.permissions = new Map([[20, new Set(['item.view'])]]);
  render(CollectionMap, { workspaceId: 20 });
  const card = await screen.findByTestId('draggable-item-5');
  await fireEvent.dblClick(card);
  expect({
    editor: !!card.querySelector('textarea'),
    add: !!screen.queryByTestId('map-add-card-1'),
    draggable: card.draggable,
  }).toEqual({ editor: false, add: false, draggable: false });
});
test('editing follows the child workspace even when viewing a different workspace', async () => {
  workspacePermissions.permissions = new Map([
    [20, new Set(['item.view', 'item.edit'])],
    [30, new Set(['item.view'])],
  ]);
  render(CollectionMap, { workspaceId: 30 });
  const card = await screen.findByTestId('draggable-item-5');
  expect(card.draggable).toBe(true);
  await fireEvent.dblClick(card);
  expect(card.querySelector('textarea')).toHaveValue('Child');
  expect(screen.queryByTestId('map-add-card-1')).toBeNull();
});

test('a pending create cannot be submitted twice', async () => {
  const pending = Promise.withResolvers();
  data.create.mockReturnValueOnce(pending.promise);
  workspacePermissions.permissions = new Map([[20, new Set(['item.view', 'item.create'])]]);
  render(CollectionMap, { workspaceId: 20 });
  await fireEvent.click(await screen.findByTestId('map-add-card-1'));
  await fireEvent.input(screen.getByTestId('quick-add-title-1::priority-7'), {
    target: { value: 'New card' },
  });
  await fireEvent.click(screen.getByTestId('quick-add-create'));
  expect(data.create).toHaveBeenCalledTimes(1);
  await waitFor(() => expect(screen.getByTestId('quick-add-create')).toBeDisabled());
  await fireEvent.click(screen.getByTestId('quick-add-create'));
  pending.resolve({ id: 12, workspace_id: 20 });
  await waitFor(() => expect(data.reload).toHaveBeenCalledTimes(1));
  expect(data.create).toHaveBeenCalledTimes(1);
});

test('failed membership verification cannot reopen a successful create for retry', async () => {
  const visibility = Promise.withResolvers();
  data.getAll.mockReturnValueOnce(visibility.promise);
  workspacePermissions.permissions = new Map([[20, new Set(['item.view', 'item.create'])]]);
  render(CollectionMap, { workspaceId: 20, collectionId: 4 });
  await fireEvent.click(await screen.findByTestId('map-add-card-1'));
  await fireEvent.input(screen.getByTestId('quick-add-title-1::priority-7'), {
    target: { value: 'New card' },
  });
  await fireEvent.click(screen.getByTestId('quick-add-create'));
  await waitFor(() => expect(data.getAll).toHaveBeenCalledWith({ collection_id: 4, id: 12 }));
  expect(screen.queryByTestId('quick-add-create')).toBeNull();
  visibility.reject(new Error('offline'));
  await waitFor(() => expect(data.reconcile).toHaveBeenCalledTimes(1));
  expect(screen.queryByTestId('quick-add-create')).toBeNull();
  expect(data.create).toHaveBeenCalledTimes(1);
});

test.each([
  ['priority', 'priority-7', { priority_id: 7 }],
  ['status', 'status-8', { status_id: 8 }],
  ['status_category', 'category-6', { status_id: 8 }],
  ['milestone', 'milestone-9', { milestone_ids: [9] }],
  ['assignee', 'assignee-11', { assignee_id: 11 }],
  ['iteration', 'iteration-4', { iteration_id: 4 }],
])(
  'item.create alone places a card in its %s lane with one write',
  async (dimension, lane, fields) => {
    data.dimension = dimension;
    workspacePermissions.permissions = new Map([[20, new Set(['item.view', 'item.create'])]]);
    render(CollectionMap, { workspaceId: 20 });
    await fireEvent.click(await screen.findByTestId('map-add-card-1'));
    await fireEvent.input(screen.getByTestId(`quick-add-title-1::${lane}`), {
      target: { value: 'New card' },
    });
    await fireEvent.click(screen.getByTestId('quick-add-create'));
    await waitFor(() => expect(data.reload).toHaveBeenCalledTimes(1));
    expect(data.create).toHaveBeenCalledTimes(1);
    expect(data.create).toHaveBeenCalledWith({
      workspace_id: 20,
      parent_id: 1,
      item_type_id: 3,
      title: 'New card',
      description: '',
      ...fields,
    });
    expect(data.update).not.toHaveBeenCalled();
    expect(data.transition).not.toHaveBeenCalled();
    expect(screen.queryByTestId('quick-add-create')).toBeNull();
  }
);

test('the only writable destination is preselected even when the current workspace is read-only', async () => {
  workspacePermissions.permissions = new Map([
    [20, new Set(['item.view'])],
    [30, new Set(['item.create'])],
  ]);
  render(CollectionMap, { workspaceId: 20 });
  await fireEvent.click(await screen.findByTestId('map-add-card-1'));
  await fireEvent.input(screen.getByTestId('quick-add-title-1::priority-7'), {
    target: { value: 'New card' },
  });
  await fireEvent.click(screen.getByTestId('quick-add-create'));
  expect(data.create).toHaveBeenCalledWith(expect.objectContaining({ workspace_id: 30 }));
});
