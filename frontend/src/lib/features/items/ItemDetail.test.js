import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { items } from '../../api/items.js';
import { configurationSets, customFields, hierarchyLevels, itemTypes, linkTypes, links, priorities, screens } from '../../api/configuration.js';
import { attachments, getDiagrams } from '../../api/misc.js';
import { time } from '../../api/time.js';
import { customerOrganisations } from '../../api/portal.js';
import { workspaces } from '../../api/workspaces.js';
import { iterations, milestones } from '../../api/planning.js';
import { requestTypes } from '../../api/channels.js';
import { actions } from '../../api/actions.js';










vi.mock('../../api/items.js', () => ({
  items: {
        get: vi.fn(),
        getByKey: vi.fn(),
        getDetailSummary: vi.fn(),
        getDetailSummaryByKey: vi.fn(),
        getChildren: vi.fn(),
        getAncestors: vi.fn(),
        getAll: vi.fn(),
        getAvailableStatusTransitions: vi.fn(),
        getWatchStatus: vi.fn(),
        update: vi.fn(),
        transition: vi.fn(),
      },
}))

vi.mock('../../api/configuration.js', () => ({
  links: {
        create: vi.fn(),
        delete: vi.fn(),
        getForItem: vi.fn(),
      },
  linkTypes: { getAll: vi.fn() },
  customFields: { getAll: vi.fn() },
  configurationSets: { get: vi.fn(), getAll: vi.fn() },
  priorities: { getAll: vi.fn() },
  itemTypes: { getAll: vi.fn() },
  hierarchyLevels: { getAll: vi.fn() },
  screens: { get: vi.fn() },
}))

vi.mock('../../api/misc.js', () => ({
  attachments: {
        getByItem: vi.fn().mockResolvedValue({ data: [], pagination: null }),
      },
  getDiagrams: vi.fn(),
  // workspaceDataStore reads the label directory during initialize.
  labels: { getAll: vi.fn().mockResolvedValue([]) },
}))

vi.mock('../../api/time.js', () => ({
  time: {
        projects: { getByWorkspace: vi.fn(), getAll: vi.fn(async () => []) },
        worklogs: { getByItem: vi.fn() },
      },
}))

vi.mock('../../api/portal.js', () => ({
  customerOrganisations: { getAll: vi.fn() },
}))

vi.mock('../../api/workspaces.js', () => ({
  workspaces: {
        get: vi.fn(),
        getAll: vi.fn(),
        getPage: vi.fn(),
        getBootstrap: vi.fn(),
        getEffectiveConfig: vi.fn(),
      },
}))

vi.mock('../../api/planning.js', () => ({
  milestones: { getAll: vi.fn() },
  iterations: { getAll: vi.fn() },
  milestoneCategories: { getAll: vi.fn().mockResolvedValue([]) },
}))

vi.mock('../../api/channels.js', () => ({
  requestTypes: { getFields: vi.fn() },
}))

vi.mock('../../api/actions.js', () => ({
  actions: { getAll: vi.fn() },
}));

vi.mock('../../router.js', () => ({
  navigate: vi.fn(),
  currentRoute: writable({ path: '/', view: null, params: {}, query: {} }),
}));

vi.mock('../../stores/itemDetailStore.svelte.js', async () => {
  const { itemDetailStore } = await import('../../stores/itemDetailStore.svelte.js');
  return {
    itemDetailStore,
  };
})

vi.mock('../../stores/workspacePermissions.svelte.js', async () => {
  const { itemDetailStore } = await import('../../stores/itemDetailStore.svelte.js');
  return {
    workspacePermissions: {
          hasPermission: () => true,
          canEdit: vi.fn(() => true),
          canDelete: vi.fn(() => true),
          canCreate: vi.fn(() => true),
        },
  };
})

vi.mock('../../stores/attachmentStatus.svelte.js', async () => {
  const { itemDetailStore } = await import('../../stores/itemDetailStore.svelte.js');
  return {
    attachmentStatus: { enabled: false, load: vi.fn().mockResolvedValue(undefined) },
  };
});

vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../stores/toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  addToast: vi.fn(),
  successToast: vi.fn(),
  errorToast: vi.fn(),
  infoToast: vi.fn(),
}));
vi.mock('../../stores/timerStore.svelte.js', () => ({
  timerStore: { activeTimer: null, getCurrent: () => null },
}));
vi.mock('../../stores/notifications.js', () => ({
  notificationActions: { markItemAsRead: vi.fn() },
}));
vi.mock('../../stores/agentRuns.svelte.js', () => ({
  agentRuns: { subscribe: () => () => {} },
}));
vi.mock('../../composables/useItemAttachments.svelte.js', () => ({
  useItemAttachments: () => ({
    attachments: [],
    pagination: null,
    loadSettings: vi.fn().mockResolvedValue(undefined),
    isEnabled: () => false,
    load: vi.fn().mockResolvedValue(undefined),
  }),
}));
const itemEventStream = vi.hoisted(() => ({ onReconcile: null, onDeleted: null, getItemId: null }));

vi.mock('../../composables/useItemEventStream.svelte.js', () => ({
  useItemEventStream: (getItemId, handlers = {}) => {
    itemEventStream.getItemId = getItemId;
    itemEventStream.onReconcile = handlers.onReconcile ?? null;
    itemEventStream.onDeleted = handlers.onDeleted ?? null;
    return { connected: false };
  },
}));
vi.mock('../../utils/contextCommands.js', () => ({
  registerContextCommands: vi.fn(),
  unregisterContextCommands: vi.fn(),
  createContextCommand: (command) => command,
  COMMAND_PRIORITIES: {},
}));
vi.mock('../../utils/clipboard.js', () => ({ copyToClipboard: vi.fn() }));
vi.mock('../../utils/keyboardShortcuts.js', () => ({
  getShortcut: () => '',
  matchesShortcut: () => false,
  isTypingInField: () => false,
}));
vi.mock('runed', () => ({ useEventListener: vi.fn() }));

vi.mock('../../dialogs/Modal.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../dialogs/FormModal.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../dialogs/DeleteItemDialog.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../dialogs/LinkItemModal.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./itemdetailview/AIViewModal.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./itemdetailview/AIConfirmModal.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../dialogs/TimeLogModal.svelte', async () => ({
  default: (await import('./TimeLogModalStub.svelte')).default,
}));
vi.mock('../../dialogs/TestCaseViewModal.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./itemdetailview/CatchMeUpBriefing.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./itemdetailview/FindSimilarResults.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./ItemMoveWorkspaceDialog.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./ItemMergeDialog.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./ItemSplitDialog.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../editors/RecurrenceEditor.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../components/Button.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('../../components/NativeSelect.svelte', async () => ({
  default: (await import('./ItemDetailChildStub.svelte')).default,
}));
vi.mock('./ItemDetailContent.svelte', async () => ({
  default: (await import('./ItemDetailContentStub.svelte')).default,
}));


const { itemDetailStore } = await import('../../stores/itemDetailStore.svelte.js');
const { workspacePermissions } = await import('../../stores/workspacePermissions.svelte.js');
const { registerContextCommands } = await import('../../utils/contextCommands.js');
const { workspaceDataStore } = await import('../../stores/workspaceDataStore.svelte.js');
const { navigate } = await import('../../router.js');
const { default: ItemDetail } = await import('./ItemDetail.svelte');
const { default: TimeLogHost } = await import('../time/TimeLogHost.svelte');
const { timeLogStore } = await import('../../stores/timeLogStore.svelte.js');

function mockSuccessfulRelatedLoads() {
  workspaces.get.mockResolvedValue({ id: 1, configuration_set_id: null });
  workspaces.getBootstrap.mockImplementation(async (id) => ({
    workspace: { id, configuration_set_id: null },
    homepage_layout: { sections: [], widgets: [] },
    statuses: [],
    status_categories: [],
    users: [],
    milestones: [],
    iterations: [],
    projects: [],
    item_types: [],
    priorities: [],
    custom_field_definitions: [],
  }));
  workspaces.getEffectiveConfig.mockResolvedValue({ edit_screen: null, view_screen: null });
  linkTypes.getAll.mockResolvedValue([]);
  links.getForItem.mockResolvedValue({ outgoing: [], incoming: [] });
  customFields.getAll.mockResolvedValue({ data: [] });
  milestones.getAll.mockResolvedValue([]);
  iterations.getAll.mockResolvedValue([]);
  time.projects.getByWorkspace.mockResolvedValue([]);
  priorities.getAll.mockResolvedValue([]);
  items.getAvailableStatusTransitions.mockResolvedValue({});
  items.getWatchStatus.mockResolvedValue({});
  itemTypes.getAll.mockResolvedValue([]);
  hierarchyLevels.getAll.mockResolvedValue([]);
  items.getChildren.mockResolvedValue([]);
  screens.get.mockResolvedValue({ tabs: [] });
  getDiagrams.mockResolvedValue([]);
  actions.getAll.mockResolvedValue([]);
}

function detailSummary(item, overrides = {}) {
  return {
    item,
    links: { outgoing: [], incoming: [] },
    link_types: [],
    request_type_fields: [],
    transitions: { available_transitions: [], pending_approval: null },
    watching: false,
    children: [],
    ancestors: [],
    current_item_type: null,
    current_hierarchy_level: null,
    available_sub_issue_types: [],
    priorities: [],
    screen_context: { edit: null, view: null },
    manual_actions: [],
    ...overrides,
  };
}

function summaryItem(id) {
  return {
    id,
    workspace_id: 1,
    title: `Item ${id}`,
    parent_id: null,
    item_type_id: null,
    request_type_id: null,
  };
}

describe('ItemDetail stale-load ownership', () => {
  let summaryCalls;

  beforeEach(() => {
    itemDetailStore.reset();
    workspaceDataStore.reset();
    navigate.mockClear();
    summaryCalls = [];
    mockSuccessfulRelatedLoads();

    // Defer every key-addressed summary so the test controls resolution order
    // and can observe abort propagation.
    items.getDetailSummaryByKey.mockImplementation(
      (_workspaceKey, itemNumber, { signal } = {}) => {
        const entry = { aborted: false };
        entry.promise = new Promise((resolve, reject) => {
          entry.resolve = () => resolve(detailSummary(summaryItem(itemNumber)));
          entry.reject = reject;
        });
        signal?.addEventListener(
          'abort',
          () => {
            entry.aborted = true;
            entry.reject(Object.assign(new Error('aborted'), { name: 'AbortError' }));
          },
          { once: true }
        );
        summaryCalls.push(entry);
        return entry.promise;
      }
    );
  });

  it('does not canonicalize a stale item after a superseded key-route load', async () => {
    const baseProps = {
      workspaceKey: 'WI',
      itemNumber: 101,
      itemId: 101,
      workspaceId: null,
      canonicalizeKeyRoute: true,
      tab: 'comments',
    };

    const { rerender } = render(ItemDetail, { props: { ...baseProps } });

    await waitFor(() => expect(summaryCalls).toHaveLength(1));
    summaryCalls[0].resolve();
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101')
    );
    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith('/workspaces/1/items/101', { replace: true })
    );
    const callsAfterInitial = navigate.mock.calls.length;

    // Navigate to 102, then to 103 before 102 resolves. Starting 103 aborts 102.
    await rerender({ ...baseProps, itemNumber: 102, itemId: 102 });
    await waitFor(() => expect(summaryCalls).toHaveLength(2));
    await rerender({ ...baseProps, itemNumber: 103, itemId: 103 });
    await waitFor(() => expect(summaryCalls).toHaveLength(3));
    await waitFor(() => expect(summaryCalls[1].aborted).toBe(true));

    // The current destination still resolves and canonicalizes to 103.
    summaryCalls[2].resolve();
    await waitFor(() =>
      expect(navigate).toHaveBeenLastCalledWith('/workspaces/1/items/103', { replace: true })
    );
    expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 103');

    // The superseded 102 continuation must never have canonicalized to 101.
    expect(navigate.mock.calls.filter(([path]) => path === '/workspaces/1/items/101')).toHaveLength(
      1
    );
    expect(navigate.mock.calls.length).toBe(callsAfterInitial + 1);
  });

  it('does not subscribe the live stream to a key-route item number', async () => {
    // The global item id differs from the workspace item number so the two
    // representations cannot be confused.
    items.getDetailSummaryByKey.mockResolvedValue(detailSummary(summaryItem(9001)));

    render(ItemDetail, {
      props: {
        workspaceKey: 'WI',
        itemNumber: 101,
        itemId: 101,
        workspaceId: null,
        canonicalizeKeyRoute: true,
        tab: 'comments',
      },
    });

    // Before the key route resolves, the workspace item number must not be used
    // as a global item id.
    expect(itemEventStream.getItemId()).toBeNull();

    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 9001')
    );

    // Once resolved, the stream follows the real global id.
    expect(itemEventStream.getItemId()).toBe(9001);
  });

  it('reloads when the workspace key changes but the item number is unchanged', async () => {
    // W1 item 5 resolves to global id 5; W2 item 5 resolves to a different item.
    items.getDetailSummaryByKey.mockImplementation(
      (workspaceKey, itemNumber, { signal } = {}) => {
        const entry = { aborted: false, workspaceKey, itemNumber };
        entry.promise = new Promise((resolve, reject) => {
          entry.resolve = () =>
            resolve(
              detailSummary({
                ...summaryItem(workspaceKey === 'W1' ? 5 : 20),
                workspace_id: workspaceKey === 'W1' ? 1 : 2,
                title: `${workspaceKey} item ${itemNumber}`,
              })
            );
          entry.reject = reject;
        });
        signal?.addEventListener(
          'abort',
          () => {
            entry.aborted = true;
            entry.reject(Object.assign(new Error('aborted'), { name: 'AbortError' }));
          },
          { once: true }
        );
        summaryCalls.push(entry);
        return entry.promise;
      }
    );

    const baseProps = {
      workspaceKey: 'W1',
      itemNumber: 5,
      itemId: 5,
      workspaceId: null,
      canonicalizeKeyRoute: true,
      tab: 'comments',
    };
    const { rerender } = render(ItemDetail, { props: { ...baseProps } });

    await waitFor(() => expect(summaryCalls).toHaveLength(1));
    summaryCalls[0].resolve();
    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith('/workspaces/1/items/5', { replace: true })
    );

    // Same item number in another workspace. The resolved id (5) equals the new
    // item number, so only the workspace identity tells the two apart.
    await rerender({ ...baseProps, workspaceKey: 'W2', itemId: 5 });

    await waitFor(() => expect(summaryCalls).toHaveLength(2));
    expect(summaryCalls[1].workspaceKey).toBe('W2');
    summaryCalls[1].resolve();
    await waitFor(() =>
      expect(navigate).toHaveBeenLastCalledWith('/workspaces/2/items/20', { replace: true })
    );
    expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('W2 item 5');
  });
});

describe('ItemDetail permission entry points', () => {
  afterEach(() => {
    workspacePermissions.canEdit.mockReset();
    workspacePermissions.canDelete.mockReset();
    workspacePermissions.canCreate.mockReset();
  });

  it.each([
    [false, false, false],
    [false, false, true],
    [true, false, false],
    [false, true, true],
    [true, true, false],
  ])(
    'exposes only authorized actions with edit=%s create=%s delete=%s',
    async (edit, create, remove) => {
      itemDetailStore.reset();
      workspaceDataStore.reset();
      mockSuccessfulRelatedLoads();
      workspacePermissions.canEdit.mockReturnValue(edit);
      workspacePermissions.canCreate.mockReturnValue(create);
      workspacePermissions.canDelete.mockReturnValue(remove);
      items.getDetailSummary.mockResolvedValueOnce(detailSummary(summaryItem(101), {
        available_sub_issue_types: [{ id: 2, name: 'Task' }],
      }));
      render(ItemDetail, { props: { itemId: 101, workspaceId: 1, tab: 'comments' } });
      await waitFor(() => {
        expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101');
        expect(itemDetailStore.availableSubIssueTypes).toHaveLength(1);
        expect(itemDetailStore.loading).toBe(false);
      });

      const commands = registerContextCommands.mock.lastCall[1].map(command => command.id);
      expect(commands.includes('create-child-item')).toBe(create);
      expect(commands.includes('add-link-to-item')).toBe(edit);
      expect(commands).toContain('copy-item-link');
      const menu = itemDetailStore.dropdownItems.map(entry => entry.id);
      expect(menu.includes('copy')).toBe(edit);
      expect(menu.includes('delete')).toBe(remove);
      expect(menu).toContain('watch');
    }
  );
});

describe('ItemDetail item switch identity', () => {
  beforeEach(() => {
    itemDetailStore.reset();
    workspaceDataStore.reset();
    navigate.mockClear();
    mockSuccessfulRelatedLoads();
  });

  it('does not render the outgoing item while the next summary is pending', async () => {
    items.getDetailSummary.mockResolvedValueOnce(detailSummary(summaryItem(101)));

    const { rerender } = render(ItemDetail, {
      props: { itemId: 101, workspaceId: 1, tab: 'comments' },
    });
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101')
    );

    let releaseNext;
    items.getDetailSummary.mockImplementationOnce(
      () => new Promise((resolve) => (releaseNext = resolve))
    );

    await rerender({ itemId: 102, workspaceId: 1, tab: 'comments' });

    // The outgoing item is dropped when the navigation starts, so its
    // title/links cannot paint and its panels cannot mount against 101.
    await waitFor(() => expect(itemDetailStore.item).toBeNull());
    expect(itemDetailStore.loading).toBe(true);
    expect(screen.getByTestId('item-detail-ready')).not.toHaveTextContent('Item 101');

    releaseNext(detailSummary(summaryItem(102)));
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 102')
    );
  });

  it('does not render the outgoing item inside the modal while the next summary is pending', async () => {
    items.getDetailSummary.mockResolvedValueOnce(detailSummary(summaryItem(101)));

    const { rerender } = render(ItemDetail, {
      props: { itemId: 101, workspaceId: 1, isModal: true, tab: 'comments' },
    });
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101')
    );

    let releaseNext;
    items.getDetailSummary.mockImplementationOnce(
      () => new Promise((resolve) => (releaseNext = resolve))
    );

    await rerender({ itemId: 102, workspaceId: 1, isModal: true, tab: 'comments' });
    await waitFor(() => expect(itemDetailStore.item).toBeNull());
    expect(screen.getByTestId('item-detail-ready')).not.toHaveTextContent('Item 101');

    releaseNext(detailSummary(summaryItem(102)));
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 102')
    );
  });

  it('never renders a snapshot left behind by the previous open', async () => {
    // Leave item 101 installed in the shared store, as the closed detail does.
    items.getDetailSummary.mockResolvedValueOnce(detailSummary(summaryItem(101)));
    await itemDetailStore.loadItem(1, 101);
    expect(itemDetailStore.item?.id).toBe(101);

    let releaseNext;
    items.getDetailSummary.mockImplementationOnce(
      () => new Promise((resolve) => (releaseNext = resolve))
    );

    render(ItemDetail, { props: { itemId: 102, workspaceId: 1, tab: 'comments' } });

    // The view claims its identity before the first render, so the previous
    // snapshot is gone synchronously and no panel can mount against it.
    expect(itemDetailStore.item).toBeNull();
    expect(screen.getByTestId('item-detail-ready')).not.toHaveTextContent('Item 101');

    releaseNext(detailSummary(summaryItem(102)));
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 102')
    );
  });

  it('keeps the view mounted while the same item reloads', async () => {
    items.getDetailSummary.mockResolvedValue(detailSummary(summaryItem(101)));

    render(ItemDetail, { props: { itemId: 101, workspaceId: 1, tab: 'comments' } });
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101')
    );
    await waitFor(() => expect(itemDetailStore.loading).toBe(false));

    let releaseReload;
    items.getDetailSummary.mockImplementationOnce(
      () => new Promise((resolve) => (releaseReload = resolve))
    );
    void itemDetailStore.loadItem(1, 101);
    await waitFor(() => expect(items.getDetailSummary).toHaveBeenCalledTimes(2));

    // A same-item refresh keeps the loaded sections on screen.
    expect(itemDetailStore.item?.id).toBe(101);
    expect(itemDetailStore.loading).toBe(false);
    expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101');

    releaseReload(detailSummary({ ...summaryItem(101), title: 'Item 101 refreshed' }));
    await waitFor(() =>
      expect(screen.getByTestId('item-detail-ready')).toHaveTextContent('Item 101 refreshed')
    );
  });
});

describe('ItemDetail time log modal rendering', () => {
  beforeEach(() => {
    itemDetailStore.reset();
    workspaceDataStore.reset();
    navigate.mockClear();
    mockSuccessfulRelatedLoads();
    items.getDetailSummaryByKey.mockResolvedValue(detailSummary(summaryItem(1)));
    timeLogStore.reset();
    items.getAll.mockResolvedValue({ data: [] });
    customerOrganisations.getAll.mockResolvedValue([]);
    workspaces.getPage.mockResolvedValue({ data: [], pagination: { total_pages: 1 } });
  });

  afterEach(() => {
    cleanup();
    timeLogStore.reset();
  });

  it('mounts the time log modal from the item detail modal', async () => {
    // Both full-page and modal item details open the shell's shared host.
    render(TimeLogHost);
    render(ItemDetail, {
      props: {
        workspaceKey: 'WI',
        itemNumber: 1,
        itemId: 1,
        workspaceId: 1,
        isModal: true,
        tab: 'time',
      },
    });

    expect(screen.queryByTestId('time-log-modal-stub')).not.toBeInTheDocument();

    await screen.findByTestId('item-detail-ready');
    await fireEvent.click(screen.getByTestId('item-detail-log-time'));
    await waitFor(() =>
      expect(screen.getByTestId('time-log-modal-stub')).toBeInTheDocument()
    );
    expect(screen.getByTestId('time-log-modal-stub')).toHaveTextContent('create');
    expect(screen.getByTestId('time-log-modal-stub')).toHaveAttribute('data-item-id', '1');
  });
});

describe('ItemDetail background reconcile', () => {
  beforeEach(() => {
    itemDetailStore.reset();
    workspaceDataStore.reset();
    navigate.mockClear();
    itemEventStream.onReconcile = null;
    mockSuccessfulRelatedLoads();
    items.getDetailSummaryByKey.mockResolvedValue(detailSummary(summaryItem(1)));
  });

  it('does not dim the item view while a background SSE reconcile is in flight', async () => {
    render(ItemDetail, {
      props: {
        workspaceKey: 'WI',
        itemNumber: 1,
        itemId: 1,
        workspaceId: 1,
        canonicalizeKeyRoute: false,
        tab: 'comments',
      },
    });

    await waitFor(() => expect(screen.getByTestId('item-detail-ready')).toBeInTheDocument());
    const view = screen.getByTestId('item-detail-ready').closest('.transition-opacity');
    expect(view).not.toHaveClass('opacity-90');

    // Hold the reconcile's summary open so the in-flight render is observable.
    let release;
    items.getDetailSummaryByKey.mockReturnValue(
      new Promise((resolve) => {
        release = resolve;
      })
    );
    const reconcile = itemEventStream.onReconcile();
    await waitFor(() => expect(items.getDetailSummaryByKey).toHaveBeenCalledTimes(2));

    expect(screen.getByTestId('item-detail-ready').closest('.transition-opacity')).not.toHaveClass(
      'opacity-90'
    );

    release(detailSummary(summaryItem(1)));
    await reconcile;
    expect(screen.getByTestId('item-detail-ready').closest('.transition-opacity')).not.toHaveClass(
      'opacity-90'
    );
  });
});
