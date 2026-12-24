import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { workspacePermissions } from './stores/workspacePermissions.svelte.js';
import { workspaceNavigationProvider } from './commands/providers/workspaceNavigationProvider.js';
import { workspaceActionsProvider } from './commands/providers/workspaceActionsProvider.js';
import { createProvider } from './commands/providers/createProvider.js';
import Comments from './features/items/Comments.svelte';
import MilestoneComments from './features/milestones/MilestoneComments.svelte';
import ItemDetailLinks from './features/items/ItemDetailLinks.svelte';
import ItemSCMLinks from './features/items/ItemSCMLinks.svelte';
import ItemIntegrationLinks from './features/items/ItemIntegrationLinks.svelte';
import BacklogIterationSection from './features/collections/BacklogIterationSection.svelte';
import MobileItemEditPage from './mobile/MobileItemEditPage.svelte';
import ItemDetailBreadcrumbs from './features/items/ItemDetailBreadcrumbs.svelte';
import ItemDetailDescription from './features/items/ItemDetailDescription.svelte';
import BacklogItemRow from './features/collections/BacklogItemRow.svelte';
import { createItemActionsBuilder } from './utils/workItemTableHelpers.js';

vi.mock('./stores/auth.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  const currentUser = { id: 7, is_system_admin: false };
  return { authStore: { ...writable({ currentUser }), currentUser } };
});
vi.mock('./stores/i18n.svelte.js', async (orig) => ({ ...(await orig()), t: (key) => key }));
vi.mock('./stores/notifications.js', () => ({ subscribeToNewNotifications: () => () => {} }));
vi.mock('./stores/collectionPreferences.svelte.js', () => ({
  collectionPreferences: { commentSortOrder: 'oldest' },
}));
vi.mock('./editors/LazyMilkdownEditor.svelte', () => ({ default: () => {} }));
vi.mock('./router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({
      path: '/m/items/5/edit',
      view: 'mobile-item-edit',
      params: { id: '5' },
      query: {},
    }),
    navigate: vi.fn(),
    setNavigationInterceptor: vi.fn(),
    isMobileRoute: () => true,
  };
});
const data = vi.hoisted(() => ({
  item: {
    id: 5,
    workspace_id: 20,
    title: 'Original',
    description: 'Body',
    workspace_key: 'TE',
    workspace_item_number: 5,
  },
  feed: {
    comments: [
      {
        id: 4,
        content: 'Other reply',
        author_id: 8,
        author_name: 'Other',
        created_at: '2026-01-03T10:00:00Z',
        updated_at: '2026-01-03T10:00:00Z',
        source: 'user',
      },
    ],
    total: 1,
    has_more: false,
  },
}));
vi.mock('./api/items.js', () => ({ items: { get: async () => data.item } }));
vi.mock('./api/misc.js', () => ({ getComments: async () => data.feed }));
vi.mock('./api/planning.js', () => ({ milestones: { getComments: async () => data.feed } }));
vi.mock('./api/scm.js', () => ({
  itemSCMLinks: {
    getConnectionStatus: async () => ({ connected: true, has_repositories: true }),
    get: async () => [
      {
        id: 3,
        repository_name: 'user/repo',
        external_url: 'https://example.org/branch',
        link_type: 'branch',
        external_id: 'my-branch',
        detection_source: 'manual',
      },
    ],
  },
}));
vi.mock('./api/integrations.js', () => ({
  userIntegrations: {
    getAvailableProviders: async () => [{ id: 2, provider_type: 'notion' }],
    getConnections: async () => [{ integration_provider_id: 2 }],
  },
  itemIntegrationLinks: {
    get: async () => [
      { id: 3, external_url: 'https://example.org/page', title: 'Notes', provider_type: 'notion' },
    ],
  },
}));

beforeEach(() => {
  workspacePermissions.permissions = new Map([[20, new Set(['item.view'])]]);
  expect(workspacePermissions.canView(20)).toBe(true);
  expect(workspacePermissions.canEdit(20)).toBe(false);
  expect(workspacePermissions.canComment(20)).toBe(false);
});
afterEach(() => {
  cleanup();
  workspacePermissions.clear();
  sessionStorage.clear();
});

test('viewer has no item composer', async () => {
  render(Comments, { itemId: 5, workspaceId: 20 });
  await screen.findByTestId('comment-item');
  expect(screen.queryByTestId('comment-editor')).toBeNull();
});
test.each([20, null])('milestone comment composer follows scope %s', async (workspaceId) => {
  render(MilestoneComments, { milestoneId: 50, workspaceId });
  await screen.findByTestId('milestone-comment');
  expect(Boolean(screen.queryByTestId('milestone-comment-editor'))).toBe(workspaceId === null);
});
test('viewer cannot save title on mobile edit route', async () => {
  render(MobileItemEditPage);
  const title = await screen.findByTestId('item-edit-title');
  expect(title).toHaveAttribute('readonly');
  expect(screen.getByTestId('item-edit-description')).toHaveAttribute('readonly');
  await fireEvent.input(title, { target: { value: 'Edited' } });
  expect(screen.getByTestId('editor-save')).toBeDisabled();
});
test('viewer cannot change outgoing item links', async () => {
  render(ItemDetailLinks, {
    item: data.item,
    itemId: 5,
    workspaceId: 20,
    workspace: { id: 20, key: 'TE' },
    itemLinks: [
      {
        id: 3,
        source_id: 5,
        source_type: 'item',
        source_workspace_id: 20,
        target_id: 6,
        target_type: 'item',
        target_workspace_id: 20,
        target_title: 'Sibling',
      },
    ],
  });
  await screen.findByText('Sibling');
  expect(
    ['add-link-button', 'linked-item-delete'].filter((id) => screen.queryByTestId(id))
  ).toEqual([]);
});
test('viewer with connected repository cannot change SCM links', async () => {
  render(ItemSCMLinks, {
    itemId: 5,
    onaddlink: vi.fn(),
    oncreatebranch: vi.fn(),
    oncreatepr: vi.fn(),
  });
  await screen.findByTitle('common.refresh');
  expect(
    ['scm.createBranch', 'scm.linkExisting', 'scm.createPullRequest', 'items.removeLink'].filter(
      (title) => screen.queryByTitle(title)
    )
  ).toEqual([]);
});
test('viewer with connected Notion cannot change integration links', async () => {
  render(ItemIntegrationLinks, { itemId: 5, onaddlink: vi.fn() });
  await screen.findByText('Notes');
  expect(
    ['integrations.linkPage', 'Refresh', 'common.remove'].filter((title) =>
      screen.queryByTitle(title)
    )
  ).toEqual([]);
});
test.each([
  ['planned', 'startIteration'],
  ['active', 'completeIteration'],
])('viewer cannot manage %s iteration', (status, action) => {
  render(BacklogIterationSection, {
    workspace: { id: 20 },
    iteration: { id: 3, name: 'Sprint', workspace_id: 20, is_global: false, status },
    headerOnly: true,
    styles: {},
    onStartIteration: vi.fn(),
    onCompleteIteration: vi.fn(),
  });
  expect(screen.queryByTitle(`iterations.${action}`)).toBeNull();
});
const context = {
  workspaceId: 20,
  workspace: { id: 20, name: 'Example' },
  modules: { test_management_enabled: false },
  t: (key) => key,
};
test('viewer palette omits pages and actions', () => {
  const commands = workspaceNavigationProvider(context);
  expect(
    commands
      .map((c) => c.id)
      .filter((id) => ['workspace-pages-view', 'workspace-actions-view'].includes(id))
  ).toEqual([]);
});
test('admin who does not own collection cannot configure its board', () => {
  workspacePermissions.permissions = new Map([[20, new Set(['item.view', 'workspace.admin'])]]);
  const commands = workspaceActionsProvider({
    ...context,
    collectionId: 4,
    collection: { id: 4, created_by: 8 },
  });
  expect(commands.map((c) => c.id)).not.toContain('collection-configure-board');
});
test('viewer cannot change parent or type from breadcrumbs', () => {
  const currentItemType = { id: 3, name: 'Story', hierarchy_level: 1 };
  render(ItemDetailBreadcrumbs, {
    item: { ...data.item, item_type_id: 3 },
    workspace: { id: 20, key: 'TE' },
    workspaceId: 20,
    currentItemType,
    currentHierarchyLevel: { level: 1, name: 'Story' },
    itemTypes: [currentItemType],
    onitemtypechange: vi.fn(),
  });
  expect(
    ['item-parent-edit', 'item-type-change-trigger'].filter((id) => screen.queryByTestId(id))
  ).toEqual([]);
});
test('viewer keeps attachment and diagram access without child creation or writes', () => {
  render(ItemDetailDescription, {
    item: data.item,
    canCreate: false,
    canEdit: false,
    showAIActions: false,
    availableSubIssueTypes: [{ id: 3, name: 'Subtask' }],
    attachments: [
      {
        id: 6,
        filename: 'notes.txt',
        original_filename: 'notes.txt',
        file_size: 500,
        mime_type: 'text/plain',
      },
    ],
    diagrams: [{ id: 9, name: 'Processes' }],
  });
  expect(screen.getByText('notes.txt')).toBeVisible();
  expect(screen.getByTestId('item-diagram-view-9')).toBeVisible();
  expect([
    ...['item-create-child', 'item-diagram-edit-9', 'item-diagram-delete-9'].filter((id) =>
      screen.queryByTestId(id)
    ),
    ...screen.queryAllByTitle('common.delete: notes.txt').map((e) => e.title),
  ]).toEqual([]);
});
test('viewer cannot drag or move backlog row', () => {
  render(BacklogItemRow, {
    item: data.item,
    workspace: { id: 20, key: 'TE' },
    sectionId: 'unassigned',
    itemTypes: [],
    statuses: [],
    statusCategories: [],
    styles: {},
    dragState: new Map(),
    deferred: false,
  });
  expect(
    ['backlog-drag-5', 'backlog-item-menu-5'].filter((id) => screen.queryByTestId(id))
  ).toEqual([]);
});
test('nonadmin owner has the collection board command', () => {
  const commands = workspaceActionsProvider({
    ...context,
    collectionId: 4,
    collection: { id: 4, created_by: 7 },
  });
  expect(commands.map((c) => c.id)).toContain('collection-configure-board');
});

test.each([
  [[], [], []],
  [['workspace.admin'], [], []],
  [['item.edit'], [], ['create-milestone']],
  [[], ['milestone.create', 'workspace.create'], ['create-workspace', 'create-milestone']],
])('create commands respect local %j and global %j grants', (local, global, expected) => {
  workspacePermissions.permissions = new Map([[20, new Set(local)]]);
  const commands = createProvider({
    ...context,
    permissions: { userPermissionKeys: new Set(global) },
  });
  expect(
    commands.map((c) => c.id).filter((id) => ['create-workspace', 'create-milestone'].includes(id))
  ).toEqual(expected);
});

test.each([
  [20, false],
  [30, true],
])('incoming link removal follows the source workspace, edit in %i', (editId, allowed) => {
  workspacePermissions.permissions = new Map(
    [20, 30].map((id) => [id, new Set(id === editId ? ['item.view', 'item.edit'] : ['item.view'])])
  );
  render(ItemDetailLinks, {
    item: data.item,
    itemId: 5,
    workspaceId: 20,
    workspace: { id: 20 },
    itemLinks: [
      {
        id: 8,
        source_id: 9,
        source_type: 'item',
        source_workspace_id: 30,
        source_title: 'Incoming',
        target_id: 5,
        target_type: 'item',
        target_workspace_id: 20,
      },
    ],
  });
  expect(screen.getByText('Incoming')).toBeVisible();
  expect(!!screen.queryByTestId('linked-item-delete')).toBe(allowed);
});

test('comment-only grant enables posting without edit access', async () => {
  workspacePermissions.permissions = new Map([[20, new Set(['item.view', 'item.comment'])]]);
  render(Comments, { itemId: 5, workspaceId: 20 });
  await screen.findByTestId('comment-item');
  expect(screen.getByTestId('comment-editor')).toBeVisible();
});

test.each([
  [['item.view'], false],
  [['item.view', 'item.delete'], true],
])('work-item table delete action follows item.delete %j', (permissions, allowed) => {
  workspacePermissions.permissions = new Map([[20, new Set(permissions)]]);
  const buildActions = createItemActionsBuilder({
    viewItem: vi.fn(),
    deleteItem: vi.fn(),
  });
  const actionIds = buildActions({ id: 5, workspace_id: 20 }).map((action) => action.id);
  expect(actionIds.includes('view')).toBe(true);
  expect(actionIds.includes('delete')).toBe(allowed);
});

test.each([
  [['item.view'], false],
  [['item.view', 'item.create'], true],
])('create work-item command follows item.create %j', (permissions, allowed) => {
  workspacePermissions.permissions = new Map([[20, new Set(permissions)]]);
  const commands = createProvider({
    ...context,
    permissions: { userPermissionKeys: new Set() },
  });
  expect(commands.map((command) => command.id).includes('create-work-item')).toBe(allowed);
});

test('create work-item command reads create grants beyond cached workspaces', () => {
  workspacePermissions.permissions = new Map([[25, new Set(['item.create'])]]);
  const commands = createProvider({
    ...context,
    workspaces: [],
    permissions: { userPermissionKeys: new Set() },
  });
  expect(commands.map((command) => command.id)).toContain('create-work-item');
});

test('create work-item command ignores the personal workspace create grant', () => {
  workspacePermissions.permissions = new Map([[3, new Set(['item.create'])]]);
  const commands = createProvider({
    ...context,
    workspace: null,
    workspaces: [{ id: 3, is_personal: true }],
    permissions: { userPermissionKeys: new Set() },
  });
  expect(commands.map((command) => command.id)).not.toContain('create-work-item');
});
