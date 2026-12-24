import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installBackgroundSyncEnvironment } from '../utils/backgroundSyncTestEnvironment.js';

const mocks = vi.hoisted(() => ({
  routeSubscriber: null,
  fetchCollectionBacklog: vi.fn(),
  fetchCollectionItemChanges: vi.fn(),
  fetchCollectionItems: vi.fn(),
  fetchItemsById: vi.fn(),
  fetchCollectionTotal: vi.fn().mockResolvedValue({ total: 300, watermark: 100 }),
  getBoardConfigurationBootstrap: vi.fn(),
  getCollection: vi.fn(),
  getLevelCounts: vi.fn().mockResolvedValue([]),
  preferences: { viewState: {} },
}));

vi.mock('../api/items.js', () => ({
  items: { getLevelCounts: mocks.getLevelCounts },
}));

vi.mock('./collectionPreferences.svelte.js', () => {
  const scopeId = (ws, col) => (col ? `collection-${col}` : `workspace-${ws ?? 'global'}`);
  return {
    collectionPreferences: {
      getViewState(ws, col, view) {
        return mocks.preferences.viewState[scopeId(ws, col)]?.[view] ?? null;
      },
      patchViewState(ws, col, view, patch) {
        const scope = scopeId(ws, col);
        const currentScope = mocks.preferences.viewState[scope] ?? {};
        mocks.preferences.viewState = {
          ...mocks.preferences.viewState,
          [scope]: {
            ...currentScope,
            [view]: { ...(currentScope[view] ?? {}), ...patch },
          },
        };
      },
    },
  };
});

vi.mock('../api/collections.js', () => ({
  collections: {
    getBoardConfigurationBootstrap: mocks.getBoardConfigurationBootstrap,
  },
  collectionCategories: { getAll: vi.fn().mockResolvedValue([]) },
}));

vi.mock('../features/collections/collectionService.js', () => ({
  fetchCollectionTotal: mocks.fetchCollectionTotal,
  fetchCollectionBacklog: mocks.fetchCollectionBacklog,
  fetchCollectionItemChanges: mocks.fetchCollectionItemChanges,
  fetchCollectionItems: mocks.fetchCollectionItems,
  fetchItemsById: mocks.fetchItemsById,
  getCollection: mocks.getCollection,
}));

vi.mock('../router.js', () => ({
  currentRoute: {
    subscribe(callback) {
      mocks.routeSubscriber = callback;
      callback({ view: 'home', params: {} });
      return vi.fn();
    },
  },
  GLOBAL_COLLECTION_VIEWS: new Set(['collection-board', 'collection-list']),
}));

vi.mock('./workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: {
    initialize: vi.fn(),
    initializeGlobal: vi.fn(),
    statuses: [],
  },
}));

const { collectionStore } = await import('./collectionContext.svelte.js');
const { withCollectionInvalidation } = await import('../utils/collectionChanges.js');

// The shell, not the singleton store, now activates and resets each route.
mocks.routeSubscriber = (route) => {
  collectionStore.reset();
  if (route.view.startsWith('collection-')) {
    return collectionStore.load(null, route.params.id, route.view);
  }
  if (route.view.startsWith('workspace-')) {
    return collectionStore.load(route.params.id, route.params.collectionId ?? null, route.view);
  }
};

function itemResult(options) {
  const page = options.page ?? 1;
  return {
    items: [{ id: page, status_id: 1 }],
    collectionName: 'Test board',
    pagination: { page, page_size: options.limit, total_items: 2, total_pages: 2 },
    sortableFields: [],
    watermark: 1,
  };
}

describe('current-view pagination metadata (WI-2208)', () => {
  beforeEach(() => {
    collectionStore.reset();
    vi.clearAllMocks();
    mocks.getCollection.mockResolvedValue({ id: 9, name: 'Global', workspace_id: null });
    const page = (_ws, _col, options) =>
      Promise.resolve({
        items: [{ id: options.page }],
        collectionName: options.collection?.name ?? 'Missing',
        pagination: { page: options.page, limit: options.limit, total_items: 150, total_pages: 3 },
      });
    mocks.fetchCollectionItems.mockImplementation(page);
    mocks.fetchCollectionBacklog.mockImplementation(page);
  });
  afterEach(() => collectionStore.reset());

  it.each(['workspace-list', 'collection-list', 'workspace-backlog', 'collection-backlog'])(
    'passes the active metadata to paging on %s',
    async (view) => {
      const ws = view.startsWith('collection') ? null : '4';
      await collectionStore.load(ws, '9', view);
      const backlog = view.endsWith('backlog');
      const fetch = backlog ? mocks.fetchCollectionBacklog : mocks.fetchCollectionItems;
      fetch.mockClear();
      if (backlog) await collectionStore.loadMoreBacklog();
      else {
        await collectionStore.setItemsPage(2, 50);
        await collectionStore.loadMoreItems();
      }
      expect(mocks.getCollection).toHaveBeenCalledTimes(1);
      expect(
        fetch.mock.calls.map(([workspace, col, options]) => [
          workspace,
          col,
          options.page,
          options.collection,
        ])
      ).toEqual(
        (backlog ? [2] : [2, 3]).map((page) => [
          ws,
          '9',
          page,
          { id: 9, name: 'Global', workspace_id: null },
        ])
      );
    }
  );

  it('replaces reused metadata after an authoritative refresh and never carries it across views', async () => {
    await collectionStore.load(null, '9', 'collection-list');
    mocks.getCollection.mockResolvedValue({
      id: 9,
      name: 'Private now',
      workspace_id: null,
      is_private: true,
    });
    await collectionStore.refresh();
    await collectionStore.setItemsPage(2);
    expect(mocks.fetchCollectionItems.mock.lastCall[2].collection.name).toBe('Private now');
    await collectionStore.load(null, '9', 'collection-backlog');
    expect(mocks.getCollection).toHaveBeenCalledTimes(3);
  });

  it('invalidates active collection metadata and aborts old paging only after a successful write', async () => {
    await collectionStore.load(null, '9', 'collection-list');
    let finish;
    mocks.fetchCollectionItems.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const oldPage = collectionStore.setItemsPage(2);
    const signal = mocks.fetchCollectionItems.mock.lastCall[2].requestOptions.signal;
    await expect(withCollectionInvalidation(Promise.reject(new Error('denied')))).rejects.toThrow(
      'denied'
    );
    expect(signal.aborted).toBe(false);
    mocks.getCollection.mockResolvedValue({ id: 9, name: 'New query', workspace_id: null });
    await withCollectionInvalidation(Promise.resolve({ id: 9 }));
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(signal.aborted).toBe(true);
    finish({ items: [{ id: 999 }], pagination: null });
    await oldPage;
    expect(collectionStore.items).toEqual([{ id: 1 }]);
    await collectionStore.setItemsPage(2);
    expect(mocks.fetchCollectionItems.mock.lastCall[2].collection.name).toBe('New query');
    expect(mocks.getCollection).toHaveBeenCalledTimes(2);
  });
});

describe('authoritative board patches (WI-2205)', () => {
  let rows;
  beforeEach(async () => {
    collectionStore.reset();
    vi.clearAllMocks();
    installBackgroundSyncEnvironment();
    rows = [1, 2].map((id) => ({
      id,
      workspace_id: 4,
      status_id: 1,
      frac_index: `a${id}`,
      title: `Item ${id}`,
    }));
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {},
      statuses: [],
    });
    mocks.fetchCollectionBacklog.mockResolvedValue({ items: [], pagination: null, watermark: 10 });
    mocks.fetchCollectionItems.mockImplementation((_ws, _col, options) =>
      Promise.resolve({
        items: options.sub_ql?.includes('id IN') ? [rows[0]] : rows.map((row) => ({ ...row })),
        pagination: {
          page: 1,
          limit: options.limit,
          total_items: options.sub_ql?.includes('id IN') ? 1 : 2,
          total_pages: 1,
        },
        watermark: 10,
      })
    );
    await collectionStore.load('4', null, 'workspace-board');
    await vi.waitFor(() => expect(collectionStore.boardBackgroundLoading).toBe(false));
    mocks.fetchCollectionItemChanges.mockResolvedValue({
      watermark: 11,
      changed_item_ids: [1],
      removed_item_ids: [],
    });
  });
  afterEach(() => {
    collectionStore.reset();
    vi.restoreAllMocks();
  });

  it('starts a board in the collection-default mode without reloading it', async () => {
    // The board UI defaults to "Collection default"; the store must agree so
    // mounting it does not fetch the pages the routed load already fetched.
    mocks.fetchCollectionItems.mockClear();
    collectionStore.setBoardSortMode('default');
    await Promise.resolve();
    expect(mocks.fetchCollectionItems).not.toHaveBeenCalled();
  });

  it('leaves rows to a full reconcile when the collection has an imported default order', async () => {
    // An imported order pages by its own keys, so a rank-key row patch cannot
    // prove the row stayed on this page.
    collectionStore.boardCollection = {
      id: 9,
      default_sort: [{ field: 'priority', direction: 'asc' }],
    };
    const refresh = vi.spyOn(collectionStore, 'refresh').mockResolvedValue(true);
    mocks.fetchCollectionItems.mockClear();
    await expect(collectionStore.refreshDeltas()).resolves.toBe(true);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(
      mocks.fetchCollectionItems.mock.calls.some((call) => call[2]?.sub_ql?.includes('id IN'))
    ).toBe(false);
  });

  it('clears the last label when a scoped card snapshot omits empty labels', async () => {
    collectionStore.patchItem(1, { labels: [{ id: 9, name: 'ready' }] });
    await collectionStore.refreshDeltas();
    expect(collectionStore.items[0].labels).toEqual([]);
  });

  it('patches a title from a scoped server snapshot without reloading other cards or counts', async () => {
    rows[0] = { ...rows[0], title: 'Edited' };
    const refresh = vi.spyOn(collectionStore, 'refresh');
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionTotal.mockClear();
    await expect(collectionStore.refreshDeltas()).resolves.toBe(true);
    expect(refresh).not.toHaveBeenCalled();
    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(1);
    expect(mocks.fetchCollectionItems.mock.calls[0][2]).toMatchObject({
      limit: 1,
      sub_ql: 'id IN (1)',
    });
    expect(collectionStore.items.map((row) => [row.id, row.title])).toEqual([
      [1, 'Edited'],
      [2, 'Item 2'],
    ]);
    expect(mocks.fetchCollectionTotal).not.toHaveBeenCalled();
  });

  it('patches an overlapping backlog row without changing either partition count', async () => {
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [{ ...rows[0] }],
      pagination: { page: 1, limit: 100, total_items: 1, total_pages: 1 },
    });
    await collectionStore.load('4', null, 'workspace-board');
    rows[0] = { ...rows[0], title: 'Both projections' };
    const refresh = vi.spyOn(collectionStore, 'refresh');
    await collectionStore.refreshDeltas();
    expect(refresh).not.toHaveBeenCalled();
    expect(collectionStore.items[0].title).toBe('Both projections');
    expect(collectionStore.backlogItems[0].title).toBe('Both projections');
    expect(collectionStore.backlogPagination.total_items).toBe(1);
    expect(collectionStore.itemsPagination.total_items).toBe(2);
  });

  it('does not trust optimistic rank changes as an authoritative page baseline', async () => {
    collectionStore.applyItem({ ...rows[0], frac_index: 'z9' });
    rows[0] = { ...rows[0], frac_index: 'z9' };
    const refresh = vi.spyOn(collectionStore, 'refresh');
    await collectionStore.refreshDeltas();
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it('does not commit denied snapshots or advance the replay cursor', async () => {
    mocks.fetchCollectionItems.mockRejectedValueOnce(
      Object.assign(new Error('denied'), { status: 403, code: 'forbidden' })
    );
    await expect(collectionStore.refreshDeltas()).resolves.toBe(false);
    expect(collectionStore.items[0].title).toBe('Item 1');
    mocks.fetchCollectionItemChanges.mockClear();
    await collectionStore.refreshDeltas();
    expect(mocks.fetchCollectionItemChanges.mock.calls[0][2].since).toBe(10);
  });

  it.each([{ frac_index: 'z9' }, { status_id: 2 }, { workspace_id: 5 }])(
    'fully reconciles changed ordering or partition keys %j',
    async (patch) => {
      rows[0] = { ...rows[0], ...patch };
      const refresh = vi.spyOn(collectionStore, 'refresh');
      await collectionStore.refreshDeltas();
      expect(refresh).toHaveBeenCalledTimes(1);
    }
  );

  it.each(['bubble', 'partial-completed', 'initial-paging', 'missing-member'])(
    'uses full reconciliation for %s uncertainty',
    async (scenario) => {
      if (scenario === 'bubble') {
        collectionStore.setBoardSortMode('bubble');
        await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
      }
      if (scenario === 'partial-completed')
        collectionStore.boardDeferred = { statusIds: [1], total: 20 };
      if (scenario === 'initial-paging') collectionStore.boardBackgroundLoading = true;
      if (scenario === 'missing-member')
        mocks.fetchCollectionItems.mockResolvedValueOnce({
          items: [],
          pagination: { total_items: 0 },
        });
      const refresh = vi.spyOn(collectionStore, 'refresh');
      await collectionStore.refreshDeltas();
      expect(refresh).toHaveBeenCalledTimes(1);
      expect(collectionStore.items.map((item) => item.id)).toEqual([1, 2]);
    }
  );

  it('rejects a late board snapshot after switching to List', async () => {
    let finish;
    mocks.fetchCollectionItems.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const old = collectionStore.refreshDeltas();
    await vi.waitFor(() => expect(finish).toBeTypeOf('function'));
    await collectionStore.load('5', null, 'workspace-list');
    const destination = [...collectionStore.items];
    finish({ items: [{ ...rows[0], title: 'Outgoing' }], pagination: { total_items: 1 } });
    await expect(old).resolves.toBe(false);
    expect(collectionStore.items).toEqual(destination);
  });
});

describe('hierarchy to List qualification (WI-2204)', () => {
  beforeEach(() => {
    collectionStore.reset();
    vi.clearAllMocks();
    vi.spyOn(Storage.prototype, 'getItem').mockReturnValue(null);
    mocks.getLevelCounts.mockResolvedValue([0, 1, 2].map((level) => ({ level, count: 60 })));
    mocks.getCollection.mockResolvedValue({ id: 9, name: 'Named' });
  });
  afterEach(() => {
    collectionStore.reset();
    mocks.preferences.viewState = {};
    vi.restoreAllMocks();
  });
  const scenarios = ['tree', 'map', 'roadmap'].flatMap((source) =>
    ['default', 'named', 'global'].flatMap((scope) =>
      [false, true].map((completed) => ({ source, scope, completed }))
    )
  );
  it.each(scenarios)(
    '$source → List: $scope, completed=$completed resets scope and pages every level',
    async ({ source, scope, completed }) => {
      const ws = scope === 'global' ? null : '4';
      const col = scope === 'default' ? null : '9';
      const prefix = scope === 'global' ? 'collection' : 'workspace';
      const cohort = Array.from({ length: 181 }, (_, i) => ({
        id: i + 1,
        level: i % 3,
        completed: i === 180,
      })).filter((row) => scope !== 'named' || row.id <= 170);
      const expected = cohort.filter((row) => completed || !row.completed);
      mocks.preferences.viewState = {
        [col ? 'collection-9' : 'workspace-4']: { list: { show_completed: completed } },
      };
      mocks.fetchCollectionItems.mockImplementation((_ws, _col, options) => {
        const matching = cohort.filter(
          (row) =>
            (options.level == null || row.level === options.level) &&
            (!options.sub_ql?.includes('status_completed = false') || !row.completed)
        );
        return Promise.resolve({
          items: matching.slice((options.page - 1) * options.limit, options.page * options.limit),
          collectionName: scope,
          pagination: {
            page: options.page,
            limit: options.limit,
            total_items: matching.length,
            total_pages: Math.ceil(matching.length / options.limit),
          },
          watermark: 1,
        });
      });
      await collectionStore.load(ws, col, `${prefix}-${source}`);
      collectionStore.subFilterQL = 'title ~ "outgoing"';
      mocks.fetchCollectionItems.mockClear();
      await collectionStore.load(ws, col, `${prefix}-list`);
      const first = mocks.fetchCollectionItems.mock.calls[0];
      expect(first.slice(0, 2)).toEqual([ws, col]);
      expect(first[2]).toMatchObject({ page: 1, limit: 50 });
      expect(first[2]).not.toHaveProperty('level');
      expect(first[2].sub_ql ?? '').not.toContain('outgoing');
      expect(collectionStore.itemsPagination.total_items).toBe(expected.length);
      let actual = [...collectionStore.items];
      for (let page = 2; page <= Math.ceil(expected.length / 50); page++) {
        await collectionStore.setItemsPage(page, 50);
        actual.push(...collectionStore.items);
      }
      expect(actual).toEqual(expected);
      expect(new Set(actual.map((row) => row.level))).toEqual(new Set([0, 1, 2]));
    }
  );

  it('a failed List load cannot retain outgoing hierarchy rows', async () => {
    mocks.fetchCollectionItems
      .mockResolvedValueOnce({ items: [{ id: 1, level: 0 }], pagination: null })
      .mockRejectedValueOnce(new Error('offline'));
    await collectionStore.load('4', null, 'workspace-tree');
    await collectionStore.load('4', null, 'workspace-list');
    expect(collectionStore.items).toEqual([]);
    expect(collectionStore.itemsPagination).toBeNull();
    expect(collectionStore.loading).toBe(false);
  });
});

describe('superseded search qualification (WI-2207)', () => {
  afterEach(() => {
    collectionStore.reset();
    vi.restoreAllMocks();
  });
  it('aborts the previous physical search and rejects its late failure without changing the latest result', async () => {
    collectionStore.reset();
    mocks.fetchCollectionItems.mockResolvedValue({ items: [], pagination: null });
    await collectionStore.load('4', null, 'workspace-list');
    let fail;
    mocks.fetchCollectionItems
      .mockImplementationOnce(
        () =>
          new Promise((_resolve, reject) => {
            fail = reject;
          })
      )
      .mockResolvedValueOnce({ items: [{ id: 2, title: 'latest' }], pagination: null });
    const old = collectionStore.runSearch('old');
    const signal = mocks.fetchCollectionItems.mock.lastCall[2].requestOptions.signal;
    await collectionStore.runSearch('latest');
    expect(signal.aborted).toBe(true);
    fail(new Error('late failure'));
    await old;
    expect(collectionStore.searchItems).toEqual([{ id: 2, title: 'latest' }]);
    expect(collectionStore.searchError).toBe(false);
    expect(collectionStore.searchLoading).toBe(false);
  });
});

describe('CollectionStore board ordering', () => {
  it('aborts outgoing board paging and never starts its next page after reset', async () => {
    collectionStore.reset();
    let finish;
    const pageTwo = new Promise((resolve) => {
      finish = resolve;
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {},
      statuses: [],
    });
    mocks.fetchCollectionBacklog.mockResolvedValue({ items: [], pagination: null });
    mocks.fetchCollectionItems.mockImplementation((ws, _col, options) => {
      if (ws === 'board' && options.page === 2) return pageTwo;
      return Promise.resolve({
        items: [{ id: ws === 'board' ? 1 : 99 }],
        pagination: {
          page: 1,
          limit: 100,
          total_items: ws === 'board' ? 300 : 1,
          total_pages: ws === 'board' ? 3 : 1,
        },
      });
    });
    await collectionStore.load('board', null, 'workspace-board');
    const request = mocks.fetchCollectionItems.mock.calls.find(
      ([ws, , options]) => ws === 'board' && options.page === 2
    );
    expect(request).toBeDefined();
    const signal = request[2].requestOptions.signal;

    collectionStore.reset();
    expect(signal.aborted).toBe(true);
    await collectionStore.load('destination', null, 'workspace-list');
    finish({ items: [{ id: 2 }], pagination: { page: 2, limit: 100, total_pages: 3 } });
    await pageTwo;

    expect(collectionStore.items).toEqual([{ id: 99 }]);
    expect(
      mocks.fetchCollectionItems.mock.calls.filter(
        ([ws, , options]) => ws === 'board' && options.page > 2
      )
    ).toEqual([]);
    expect(collectionStore.boardBackgroundLoading).toBe(false);
  });

  it('discards old board configuration after A-B-A even when its key matches again', async () => {
    collectionStore.reset();
    let finish;
    mocks.getBoardConfigurationBootstrap
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = resolve;
          })
      )
      .mockResolvedValueOnce({ board_configuration: { id: 2 }, statuses: [{ id: 20 }] })
      .mockResolvedValueOnce({ board_configuration: { id: 3 }, statuses: [{ id: 30 }] });
    const old = collectionStore.getBoardConfiguration('1', null);
    collectionStore.reset();
    await collectionStore.getBoardConfiguration('2', null);
    collectionStore.reset();
    await collectionStore.getBoardConfiguration('1', null);
    finish({ board_configuration: { id: 1 }, statuses: [{ id: 10 }] });
    await old;

    expect(collectionStore.boardConfiguration).toEqual({ id: 3 });
    expect(collectionStore.boardStatuses).toEqual([{ id: 30 }]);
  });

  it('reloads the full list and clears hierarchy filters on a same-collection view switch', async () => {
    const rows = Array.from({ length: 100 }, (_, index) => ({ id: index + 1 }));
    mocks.fetchCollectionItems.mockResolvedValue({
      items: rows,
      collectionName: 'Hierarchy',
      sortableFields: [],
      pagination: { page: 1, limit: 100, total_items: 100, total_pages: 1 },
    });
    mocks.getLevelCounts.mockResolvedValue([{ level: 1, count: 100 }]);
    await collectionStore.load('901', null, 'workspace-tree');
    mocks.fetchCollectionItems.mockClear();

    await collectionStore.load('901', null, 'workspace-list');

    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(1);
    const [wsId, colId, options] = mocks.fetchCollectionItems.mock.calls[0];
    expect([wsId, colId, options.page, options.limit]).toEqual(['901', null, 1, 50]);
    expect(options).not.toHaveProperty('level');
    expect(collectionStore.hierarchyLevel).toBeNull();
  });

  beforeEach(() => {
    // These partition and retention tests explicitly include completed work.
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation((key) =>
      key.startsWith('collection-show-completed:') ? 'true' : null
    );
  });
  afterAll(() => collectionStore.destroy());
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('renders the first unfinished page without waiting for background pages', async () => {
    let resolveSecondPage;
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id === '2') {
        return Promise.resolve({
          items: [],
          pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
          watermark: 1,
        });
      }
      if (options.page === 1) {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: 'Large board',
          pagination: { page: 1, page_size: 100, total_items: 200, total_pages: 2 },
          watermark: 1,
        });
      }
      return new Promise((resolve) => {
        resolveSecondPage = resolve;
      });
    });
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 1,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: { columns: [], show_rightmost_column_last_50: false },
      statuses: [{ id: 1, category_name: 'To Do', is_completed: false }],
      referenced_workspace_ids: [60],
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '60' } });

    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(collectionStore.items).toContainEqual({ id: 1, status_id: 1 });
    expect(resolveSecondPage).toBeTypeOf('function');
    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '60',
      null,
      expect.objectContaining({ page: 1, limit: 1000 })
    );

    resolveSecondPage({
      items: [{ id: 2, status_id: 1 }],
      collectionName: 'Large board',
      pagination: { page: 2, page_size: 100, total_items: 200, total_pages: 2 },
      watermark: 1,
    });
    await vi.waitFor(() => expect(collectionStore.items).toHaveLength(2));
  });

  it('paces unfinished board pages after the first thousand items', async () => {
    vi.useFakeTimers();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id === '2') {
        return Promise.resolve({
          items: [],
          pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
          watermark: 1,
        });
      }
      return Promise.resolve({
        items: Array.from({ length: 100 }, (_, index) => ({
          id: (options.page - 1) * 100 + index + 1,
          status_id: 1,
        })),
        collectionName: 'Very large board',
        pagination: { page: options.page, page_size: 100, total_items: 1100, total_pages: 11 },
        watermark: 1,
      });
    });
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 1,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: { columns: [], show_rightmost_column_last_50: false },
      statuses: [
        { id: 1, category_name: 'To Do', is_completed: false },
        { id: 2, category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [61],
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '61' } });
    await vi.advanceTimersByTimeAsync(0);

    const unfinishedCalls = () =>
      mocks.fetchCollectionItems.mock.calls.filter(
        ([, , options]) => options.status_id_not === '2'
      );
    expect(collectionStore.loading).toBe(false);
    expect(unfinishedCalls()).toHaveLength(10);
    expect(collectionStore.items).toHaveLength(1000);

    await vi.advanceTimersByTimeAsync(249);
    expect(unfinishedCalls()).toHaveLength(10);
    await vi.advanceTimersByTimeAsync(1);
    expect(unfinishedCalls()).toHaveLength(11);
    await vi.waitFor(() => expect(collectionStore.items).toHaveLength(1100));
  });

  it('reuses the collection returned by the board bootstrap', async () => {
    const collection = { id: 62, name: 'Aggregate board', ql_query: 'workspace_id = 7' };
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: { columns: [] },
      collection,
      statuses: [],
      referenced_workspace_ids: [7],
    });
    mocks.fetchCollectionItems.mockResolvedValue({
      items: [],
      collectionName: collection.name,
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 1,
    });
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 1,
    });

    mocks.routeSubscriber({ view: 'collection-board', params: { id: '62' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.getCollection).not.toHaveBeenCalled();
    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      null,
      '62',
      expect.objectContaining({ collection })
    );
  });

  it('loads all unfinished board items before paging completed work', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 4,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: { columns: [], show_rightmost_column_last_50: false },
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [41],
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: Array.from({ length: 38 }, (_, index) => ({
            id: index + 1,
            status_id: 1,
          })),
          collectionName: 'Split board',
          pagination: { page: 1, page_size: 1000, total_items: 38, total_pages: 1 },
          watermark: 4,
        });
      }
      if (options.status_id === '2') {
        const count = options.page === 1 ? 100 : 5;
        const start = options.page === 1 ? 1000 : 1100;
        return Promise.resolve({
          items: Array.from({ length: count }, (_, index) => ({
            id: start + index,
            status_id: 2,
          })),
          collectionName: 'Split board',
          pagination: {
            page: options.page,
            page_size: 100,
            total_items: 105,
            total_pages: 2,
          },
          watermark: 4,
        });
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '41' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2);
    expect(collectionStore.items.filter((item) => item.status_id === 1)).toHaveLength(38);
    expect(collectionStore.items.filter((item) => item.status_id === 2)).toHaveLength(100);
    expect(collectionStore.itemsTotalCount).toBe(143);
    expect(collectionStore.itemsRemainingCount).toBe(5);
    expect(collectionStore.itemsHasMore).toBe(true);

    await collectionStore.loadMoreItems();

    expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
      '41',
      null,
      expect.objectContaining({ page: 2, limit: 100, status_id: '2' })
    );
    expect(collectionStore.items.filter((item) => item.status_id === 2)).toHaveLength(105);
    expect(collectionStore.itemsRemainingCount).toBe(0);
    expect(collectionStore.itemsHasMore).toBe(false);
  });

  it('keeps load-more completed rows across a background refresh', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 4,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: { columns: [], show_rightmost_column_last_50: false },
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [63],
    });
    const deferredPage = (page, count) => ({
      items: Array.from({ length: count }, (_, index) => ({
        id: 1000 + (page - 1) * 100 + index,
        status_id: 2,
      })),
      collectionName: 'Deep completed board',
      pagination: {
        page,
        page_size: count,
        total_items: 250,
        total_pages: Math.ceil(250 / count),
      },
      watermark: 4,
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: 'Deep completed board',
          pagination: { page: 1, page_size: 1000, total_items: 1, total_pages: 1 },
          watermark: 4,
        });
      }
      if (options.status_id === '2') {
        if (options.page === 1 && options.limit === 100) return deferredPage(1, 100);
        if (options.page === 2 && options.limit === 100) return deferredPage(2, 100);
        if (options.page === 1 && options.limit === 200) return deferredPage(1, 200);
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '63' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(collectionStore.items.filter((item) => item.status_id === 2)).toHaveLength(100);

    await collectionStore.loadMoreItems();
    expect(collectionStore.items.filter((item) => item.status_id === 2)).toHaveLength(200);

    mocks.fetchCollectionItems.mockClear();
    await collectionStore.refresh();

    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '63',
      null,
      expect.objectContaining({ page: 1, limit: 200, status_id: '2' })
    );
    expect(collectionStore.items.filter((item) => item.status_id === 2)).toHaveLength(200);
    expect(collectionStore.itemsRemainingCount).toBe(50);
    expect(collectionStore.itemsHasMore).toBe(true);
  });

  it('sends one completed-activity day window to initial and later completed pages', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 5,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {
        columns: [],
        show_rightmost_column_last_50: false,
        completed_item_retention_days: 30,
      },
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [47],
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: 'Age-trimmed board',
          pagination: { page: 1, page_size: 1000, total_items: 1, total_pages: 1 },
          watermark: 5,
        });
      }
      if (options.status_id === '2') {
        return Promise.resolve({
          items: [{ id: 100 + options.page, status_id: 2 }],
          collectionName: 'Age-trimmed board',
          pagination: {
            page: options.page,
            page_size: 100,
            total_items: 2,
            total_pages: 2,
          },
          watermark: 5,
        });
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '47' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '47',
      null,
      expect.objectContaining({
        page: 1,
        status_id: '2',
        completed_activity_days: 30,
      })
    );

    await collectionStore.loadMoreItems();
    expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
      '47',
      null,
      expect.objectContaining({
        page: 2,
        status_id: '2',
        completed_activity_days: 30,
      })
    );
  });

  it('hides completed work entirely for the none preset', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 7,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {
        columns: [],
        show_rightmost_column_last_50: false,
        view_settings: { completed_visibility: 'none' },
      },
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [71],
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: 'No completed',
          pagination: { page: 1, page_size: 1000, total_items: 1, total_pages: 1 },
          watermark: 7,
        });
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '71' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(1);
    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '71',
      null,
      expect.objectContaining({ status_id_not: '2' })
    );
    expect(collectionStore.boardDeferred).toBeNull();
    expect(collectionStore.items).toEqual([{ id: 1, status_id: 1 }]);
  });

  it('applies the last_week completed preset as a seven-day window', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 7,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {
        columns: [],
        show_rightmost_column_last_50: false,
        view_settings: { completed_visibility: 'last_week' },
      },
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [72],
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: 'Week window',
          pagination: { page: 1, page_size: 1000, total_items: 1, total_pages: 1 },
          watermark: 7,
        });
      }
      if (options.status_id === '2') {
        return Promise.resolve({
          items: [{ id: 2, status_id: 2 }],
          collectionName: 'Week window',
          pagination: { page: 1, page_size: 100, total_items: 1, total_pages: 1 },
          watermark: 7,
        });
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '72' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '72',
      null,
      expect.objectContaining({ status_id: '2', completed_activity_days: 7 })
    );
  });

  it('caps the completed fetch at the configured limit', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 7,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {
        columns: [],
        show_rightmost_column_last_50: false,
        view_settings: { completed_visibility: 'limit', completed_limit: 50 },
      },
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [74],
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: 'Limited done',
          pagination: { page: 1, page_size: 1000, total_items: 1, total_pages: 1 },
          watermark: 7,
        });
      }
      if (options.status_id === '2') {
        return Promise.resolve({
          items: Array.from({ length: 50 }, (_, index) => ({ id: 100 + index, status_id: 2 })),
          collectionName: 'Limited done',
          pagination: { page: 1, page_size: 50, total_items: 900, total_pages: 18 },
          watermark: 7,
        });
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '74' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '74',
      null,
      expect.objectContaining({ status_id: '2', limit: 50 })
    );
    // The cap is the whole completed set, so the board never pages past it.
    expect(collectionStore.itemsHasMore).toBe(false);
  });

  it('searches the complete collection scope without board trimming filters', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 6,
    });
    const collection = { id: 88, name: 'Scoped search collection' };
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: {
        columns: [
          { id: 1, status_ids: [1] },
          { id: 2, status_ids: [2] },
        ],
      },
      collection,
      statuses: [
        { id: 1, name: 'Open', category_name: 'To Do', is_completed: false },
        { id: 2, name: 'Done', category_name: 'Done', is_completed: true },
      ],
      referenced_workspace_ids: [51],
    });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      if (options.search) {
        return Promise.resolve({
          items: [{ id: 900 + options.page, status_id: 2 }],
          collectionName: collection.name,
          pagination: {
            page: options.page,
            page_size: 100,
            total_items: 2,
            total_pages: 2,
          },
          watermark: 6,
        });
      }
      if (options.status_id_not === '2') {
        return Promise.resolve({
          items: [{ id: 1, status_id: 1 }],
          collectionName: collection.name,
          pagination: { page: 1, page_size: 1000, total_items: 1, total_pages: 1 },
          watermark: 6,
        });
      }
      if (options.status_id === '2') {
        return Promise.resolve({
          items: [{ id: 2, status_id: 2 }],
          collectionName: collection.name,
          pagination: { page: 1, page_size: 50, total_items: 55, total_pages: 2 },
          watermark: 6,
        });
      }
      throw new Error(`unexpected item request: ${JSON.stringify(options)}`);
    });

    mocks.routeSubscriber({ view: 'collection-board', params: { id: '88' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    collectionStore.subFilterQL = 'status = "Done"';

    await collectionStore.runSearch('description needle');

    const searchCall = mocks.fetchCollectionItems.mock.calls.find(
      ([, , options]) => options.search === 'description needle'
    );
    expect(searchCall).toBeDefined();
    expect(searchCall[0]).toBeNull();
    expect(searchCall[1]).toBe('88');
    expect(searchCall[2]).toEqual(
      expect.objectContaining({
        page: 1,
        limit: 100,
        search: 'description needle',
        sub_ql: 'status = "Done"',
        collection,
      })
    );
    expect(searchCall[2]).not.toHaveProperty('status_id');
    expect(searchCall[2]).not.toHaveProperty('status_id_not');
    expect(searchCall[2]).not.toHaveProperty('completed_activity_days');
    expect(collectionStore.searchItems).toEqual([{ id: 901, status_id: 2 }]);
    expect(collectionStore.searchRemainingCount).toBe(1);
    expect(collectionStore.searchHasMore).toBe(true);

    await collectionStore.loadMoreSearchItems();
    expect(collectionStore.searchItems).toEqual([
      { id: 901, status_id: 2 },
      { id: 902, status_id: 2 },
    ]);
    expect(collectionStore.searchRemainingCount).toBe(0);
    expect(collectionStore.searchHasMore).toBe(false);
  });

  it('applies Bubble Mode before pagination on loads, refreshes, and later pages', async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
    });
    mocks.fetchCollectionItemChanges.mockResolvedValue({ watermark: 1 });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '42' } });
    await vi.waitFor(() => expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2));
    // The board starts in the collection-default mode, so the pages carry no
    // explicit order and the server applies the saved collection order.
    expect(mocks.fetchCollectionItems.mock.calls.map(([, , options]) => options.page)).toEqual([
      1, 2,
    ]);
    for (const [, , options] of mocks.fetchCollectionItems.mock.calls) {
      expect(options.order_by).toBeUndefined();
      expect(options.sort_direction).toBeUndefined();
    }

    mocks.fetchCollectionItems.mockClear();
    collectionStore.setBoardSortMode('bubble');
    await vi.waitFor(() => expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2));
    for (const [, , options] of mocks.fetchCollectionItems.mock.calls) {
      expect(options).toEqual(
        expect.objectContaining({ order_by: 'last_active_at', sort_direction: 'desc' })
      );
    }

    mocks.fetchCollectionItems.mockClear();
    await collectionStore.loadMoreItems();
    expect(mocks.fetchCollectionItems).not.toHaveBeenCalled();

    mocks.fetchCollectionItems.mockClear();
    await collectionStore.refresh();
    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2);
    for (const [, , options] of mocks.fetchCollectionItems.mock.calls) {
      expect(options).toEqual(
        expect.objectContaining({ order_by: 'last_active_at', sort_direction: 'desc' })
      );
    }

    mocks.fetchCollectionItems.mockClear();
    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '43' } });
    // A workspace change must synchronously hide the previous board while the
    // new request is in flight. Ordering starts fresh for the destination.
    expect(collectionStore.items).toEqual([]);
    expect(collectionStore.backlogItems).toEqual([]);
    expect(collectionStore.itemsPagination).toBeNull();
    await vi.waitFor(() => expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2));
    for (const [workspaceId, , options] of mocks.fetchCollectionItems.mock.calls) {
      expect(workspaceId).toBe('43');
      // The destination starts from the collection default, so Bubble Mode
      // cannot leak into it.
      expect(options.order_by).toBeUndefined();
      expect(options.sort_direction).toBeUndefined();
    }

    mocks.fetchCollectionItems.mockClear();
    collectionStore.setBoardSortMode('bubble');
    await vi.waitFor(() => expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2));
    mocks.fetchCollectionItems.mockClear();
    collectionStore.setBoardSortMode('rank');
    await vi.waitFor(() => expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(2));
    for (const [, , options] of mocks.fetchCollectionItems.mock.calls) {
      expect(options).toEqual(
        expect.objectContaining({ order_by: 'frac_index', sort_direction: 'asc' })
      );
    }
  });

  it('follows the collection default order when no sort mode is chosen', async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
    });
    mocks.fetchCollectionItemChanges.mockResolvedValue({ watermark: 1 });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '42' } });
    await vi.waitFor(() => expect(mocks.fetchCollectionItems).toHaveBeenCalled());

    for (const [, , options] of mocks.fetchCollectionItems.mock.calls) {
      // No explicit order_by leaves the server's collection default in effect.
      expect(options.order_by).toBeUndefined();
      expect(options.sort_direction).toBeUndefined();
    }

    // Default is the store's starting mode, so re-selecting it must not refetch
    // the board the mount just loaded.
    mocks.fetchCollectionItems.mockClear();
    collectionStore.setBoardSortMode('default');
    await Promise.resolve();
    expect(mocks.fetchCollectionItems).not.toHaveBeenCalled();
  });

  it('does not log expected connectivity failures from delta polling', async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '44' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    mocks.fetchCollectionItemChanges.mockRejectedValueOnce(
      Object.assign(new Error('offline'), { code: 'NETWORK_ERROR' })
    );

    await collectionStore.refreshDeltas();

    expect(errorSpy).not.toHaveBeenCalled();
  });

  it('loads only items for list views and only backlog for backlog views', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockClear();
    mocks.fetchCollectionItemChanges.mockClear();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [{ id: 2, status_id: 1 }],
      collectionName: 'Backlog',
      pagination: { page: 1, page_size: 100, total_items: 1, total_pages: 1 },
      watermark: 3,
    });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '45' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(1);
    expect(mocks.fetchCollectionBacklog).not.toHaveBeenCalled();
    expect(mocks.fetchCollectionItemChanges).not.toHaveBeenCalled();

    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionBacklog.mockClear();
    mocks.routeSubscriber({ view: 'workspace-backlog', params: { id: '46' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(mocks.fetchCollectionItems).not.toHaveBeenCalled();
    expect(mocks.fetchCollectionBacklog).toHaveBeenCalledTimes(1);
  });

  it('keeps the current list page across a background refresh', async () => {
    mocks.fetchCollectionItems.mockClear();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 1,
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '50' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    await collectionStore.setItemsPage(2, 50);
    expect(collectionStore.itemsPagination?.page).toBe(2);

    mocks.fetchCollectionItems.mockClear();
    await collectionStore.refresh();

    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(1);
    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '50',
      null,
      expect.objectContaining({ page: 2, limit: 50 })
    );
    expect(collectionStore.itemsPagination?.page).toBe(2);
  });

  it('polls from the oldest watermark returned by parallel board snapshots', async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({ ...itemResult(options), watermark: 5 })
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
      watermark: 7,
    });
    mocks.fetchCollectionItemChanges.mockResolvedValue({
      watermark: 7,
      changed_item_ids: [],
      removed_item_ids: [],
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-board', params: { id: '47' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    await collectionStore.refreshDeltas();

    expect(mocks.fetchCollectionItemChanges).toHaveBeenLastCalledWith(
      '47',
      null,
      expect.objectContaining({ since: 5 })
    );
  });

  it('single-flights board configuration for store and view consumers', async () => {
    mocks.getBoardConfigurationBootstrap.mockClear();
    let resolveConfiguration;
    mocks.getBoardConfigurationBootstrap.mockReturnValue(
      new Promise((resolve) => {
        resolveConfiguration = resolve;
      })
    );

    const storeLoad = collectionStore.getBoardConfiguration(48, null, { force: true });
    const viewLoad = collectionStore.getBoardConfiguration(48, null);

    expect(mocks.getBoardConfigurationBootstrap).toHaveBeenCalledTimes(1);
    resolveConfiguration({
      board_configuration: { id: 9, columns: [] },
      collection: { id: 7, ql_query: 'workspace_id = 48' },
      referenced_workspace_ids: [48],
    });
    await Promise.all([storeLoad, viewLoad]);
    expect(collectionStore.boardWorkspaceScopeLoaded).toBe(true);
    expect(collectionStore.boardWorkspaceIds).toEqual([48]);
    expect(collectionStore.boardCollection).toEqual({ id: 7, ql_query: 'workspace_id = 48' });
  });
});

describe('CollectionStore backlog refresh', () => {
  afterAll(() => collectionStore.destroy());
  afterEach(() => {
    vi.restoreAllMocks();
    mocks.fetchCollectionBacklog.mockReset();
  });

  // Mirrors the API: page_size is clamped to 100, so a single request cannot
  // return more than one page of an accumulated backlog.
  function backlogPage(options, { total = 250, titleFor150 = 'Item 150' } = {}) {
    const pageSize = Math.min(options.limit ?? 100, 100);
    const page = options.page ?? 1;
    const start = (page - 1) * pageSize;
    const items = [];
    for (let index = 0; index < pageSize; index++) {
      const id = start + index + 1;
      if (id > total) break;
      items.push({ id, status_id: 1, title: id === 150 ? titleFor150 : `Item ${id}` });
    }
    return {
      items,
      collectionName: 'Backlog',
      pagination: {
        page,
        page_size: pageSize,
        total_items: total,
        total_pages: Math.ceil(total / pageSize),
      },
      watermark: 10,
    };
  }

  it.each([[46, null], [null, 9]])('keeps closed iteration visibility across paging, refresh and search (%s, %s)', async (ws, col) => {
    mocks.fetchCollectionBacklog.mockClear();
    mocks.fetchCollectionBacklog.mockImplementation((_ws, _col, options) =>
      Promise.resolve(backlogPage(options, { total: options.sub_ql?.includes('iterationId IS NOT NULL') ? 0 : 150 }))
    );
    await collectionStore.loadBacklog(ws, col, 'hidden');
    expect(collectionStore.backlogTotal).toBe(150);
    await collectionStore.loadMoreBacklog();
    await collectionStore.refresh();
    await collectionStore.runSearch('report');
    const hidden = 'iterationStatus IS NULL OR iterationStatus NOT IN ("completed", "cancelled")';
    const options = mocks.fetchCollectionBacklog.mock.calls.map(([, , options]) => options);
    expect(options.every(o => o.sub_ql.includes(hidden))).toBe(true);
    const remainder = ws ? `(${hidden}) AND (iterationId IS NULL)` : hidden;
    expect(options).toContainEqual(expect.objectContaining({ page: 2, sub_ql: remainder }));
    if (ws) expect(options[0].sub_ql).toBe(`(${hidden}) AND (iterationId IS NOT NULL)`);
    expect(options.at(-1)).toMatchObject({ search: 'report', sub_ql: hidden });

    collectionStore.subFilterQL = 'priority = 1 OR priority = 2';
    await collectionStore.setBacklogIterationScope('open');
    await collectionStore.runSearch('report');
    expect(mocks.fetchCollectionBacklog.mock.lastCall[2].sub_ql).toBe(
      `(priority = 1 OR priority = 2) AND (${hidden} OR statusCompleted = false)`
    );
    await collectionStore.setBacklogIterationScope('all');
    await collectionStore.runSearch('report');
    expect(mocks.fetchCollectionBacklog.mock.lastCall[2].sub_ql).toBe('priority = 1 OR priority = 2');
    collectionStore.reset();
  });

  it('pages every match exactly once after moving the first match past the loaded page', async () => {
    const ranked = Array.from({ length: 101 }, (_, i) => ({ id: i + 1 }));
    mocks.fetchCollectionBacklog.mockImplementation(async (_ws, _col, options) => {
      const page = backlogPage(options, { total: ranked.length });
      const offset = (options.page - 1) * options.limit;
      return { ...page, items: ranked.slice(offset, offset + options.limit) };
    });
    await collectionStore.loadBacklog(null, 9, 'all');
    await collectionStore.runSearch('report');
    expect(collectionStore.searchItems).toHaveLength(100);
    const moved = ranked.shift();
    ranked.push(moved);
    await collectionStore.moveBacklogItemToBoundary(moved, 'end');
    await collectionStore.loadMoreSearchItems();
    expect(collectionStore.searchItems.map((item) => item.id)).toEqual(ranked.map((item) => item.id));
    expect(collectionStore.searchHasMore).toBe(false);
    collectionStore.reset();
  });

  it('preserves more than one page of loaded backlog across a background refresh', async () => {
    let titleFor150 = 'Item 150';
    mocks.fetchCollectionBacklog.mockImplementation((_ws, _col, options) =>
      Promise.resolve(backlogPage(options, { titleFor150 }))
    );

    mocks.routeSubscriber({ view: 'workspace-backlog', params: { id: '46' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(collectionStore.backlogItems).toHaveLength(100);

    await collectionStore.loadMoreBacklog();
    expect(collectionStore.backlogItems).toHaveLength(200);

    titleFor150 = 'Updated after refresh';
    await collectionStore.refresh();

    expect(collectionStore.backlogItems).toHaveLength(200);
    expect(collectionStore.backlogItems.map((item) => item.id)).toEqual(
      Array.from({ length: 200 }, (_, index) => index + 1)
    );
    expect(collectionStore.backlogItems.find((item) => item.id === 150).title).toBe(
      'Updated after refresh'
    );
  });

  it('refreshes a backlog smaller than one page without extra requests', async () => {
    mocks.fetchCollectionBacklog.mockImplementation((_ws, _col, options) =>
      Promise.resolve(backlogPage(options, { total: 50 }))
    );

    mocks.routeSubscriber({ view: 'workspace-backlog', params: { id: '47' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    mocks.fetchCollectionBacklog.mockClear();

    await collectionStore.refresh();

    expect(mocks.fetchCollectionBacklog).toHaveBeenCalledTimes(1);
    expect(collectionStore.backlogItems).toHaveLength(50);
  });

  it('drops backlog rows the server no longer returns', async () => {
    let total = 250;
    mocks.fetchCollectionBacklog.mockImplementation((_ws, _col, options) =>
      Promise.resolve(backlogPage(options, { total }))
    );

    mocks.routeSubscriber({ view: 'workspace-backlog', params: { id: '48' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    await collectionStore.loadMoreBacklog();
    expect(collectionStore.backlogItems).toHaveLength(200);

    total = 150;
    await collectionStore.refresh();

    expect(collectionStore.backlogItems).toHaveLength(150);
    expect(collectionStore.backlogItems.some((item) => item.id > 150)).toBe(false);
  });
});

describe('CollectionStore list-view sorting', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });
  afterAll(() => collectionStore.destroy());

  it('sends server-side sort options from setSorting and resets to page 1', async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({
        ...itemResult(options),
        sortableFields: ['key', 'status', 'priority'],
      })
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '49' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    // The server's sortable fields surface in the store for the header UI.
    expect(collectionStore.sortableFields).toEqual(['key', 'status', 'priority']);

    mocks.fetchCollectionItems.mockClear();
    collectionStore.setSorting('priority', 'desc');

    // Sorting reloads from page 1 with the sort options on every page request.
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(mocks.fetchCollectionItems).toHaveBeenCalledTimes(1);
    expect(mocks.fetchCollectionItems).toHaveBeenCalledWith(
      '49',
      null,
      expect.objectContaining({
        page: 1,
        order_by: 'priority',
        sort_direction: 'desc',
      })
    );
  });
});

describe('CollectionStore local reconciliation coalescing', () => {
  it('defers a scheduled delta read when hidden during its debounce and recovers once', async () => {
    vi.useFakeTimers();
    const environment = installBackgroundSyncEnvironment();
    collectionStore.scheduleLocalReconciliation();
    environment.visibility(true);
    await vi.advanceTimersByTimeAsync(200);
    expect(mocks.fetchCollectionItemChanges).not.toHaveBeenCalled();
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(200);
    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(1);
  });

  it('defers a trailing delta read until connectivity recovers', async () => {
    vi.useFakeTimers();
    const environment = installBackgroundSyncEnvironment();
    let finish;
    mocks.fetchCollectionItemChanges.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const first = collectionStore.refreshDeltas();
    collectionStore.refreshDeltas();
    environment.connectivity(false);
    finish({ watermark: 11, changed_item_ids: [], removed_item_ids: [] });
    await first;
    await vi.advanceTimersByTimeAsync(200);
    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(1);
    environment.connectivity(true);
    await vi.advanceTimersByTimeAsync(200);
    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(2);
  });

  it('removes deferred recovery on navigation away', async () => {
    vi.useFakeTimers();
    const environment = installBackgroundSyncEnvironment();
    environment.visibility(true);
    collectionStore.scheduleLocalReconciliation();
    mocks.routeSubscriber({ view: 'home', params: {} });
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(500);
    expect(mocks.fetchCollectionItemChanges).not.toHaveBeenCalled();
  });
  beforeEach(async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
    });
    mocks.fetchCollectionItemChanges.mockResolvedValue({
      watermark: 10,
      changed_item_ids: [],
      removed_item_ids: [],
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '60' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    // Commit the cursor to 10 so later calls can assert the preserved value.
    await collectionStore.refreshDeltas();
    mocks.fetchCollectionItemChanges.mockClear();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('coalesces a burst of 20 local events into one reconciliation', async () => {
    vi.useFakeTimers();

    for (let i = 0; i < 20; i += 1) {
      collectionStore.scheduleLocalReconciliation();
    }
    await vi.advanceTimersByTimeAsync(200);

    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(1);
  });

  it('shares one delta fetch between concurrent direct reconciliation requests', async () => {
    let resolveFirst;
    mocks.fetchCollectionItemChanges.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve;
        })
    );

    // SSE and cross-tab callbacks can fire in the same tick. Both must join
    // one physical delta fetch instead of issuing parallel reads.
    const first = collectionStore.refreshDeltas();
    const second = collectionStore.refreshDeltas();
    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(1);

    resolveFirst({ watermark: 11, changed_item_ids: [], removed_item_ids: [] });
    await expect(first).resolves.toBe(true);
    await expect(second).resolves.toBe(true);

    // The second caller still gets the trailing run it asked for.
    await vi.waitFor(() => expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(2));
  });

  it('runs exactly one trailing reconciliation for events during in-flight work', async () => {
    vi.useFakeTimers();
    let resolveFirst;
    mocks.fetchCollectionItemChanges.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve;
        })
    );

    collectionStore.scheduleLocalReconciliation();
    await vi.advanceTimersByTimeAsync(200);
    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(1);

    // Events that arrive while the first run is still in flight must not start
    // a parallel run; they set a pending flag for one trailing run.
    collectionStore.scheduleLocalReconciliation();
    await vi.advanceTimersByTimeAsync(200);
    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(1);

    resolveFirst({ watermark: 11, changed_item_ids: [], removed_item_ids: [] });
    await vi.advanceTimersByTimeAsync(0);

    expect(mocks.fetchCollectionItemChanges).toHaveBeenCalledTimes(2);
  });

  it('reports failure and preserves the cursor for replay', async () => {
    mocks.fetchCollectionItemChanges.mockRejectedValueOnce(new Error('offline'));

    await expect(collectionStore.refreshDeltas()).resolves.toBe(false);

    mocks.fetchCollectionItemChanges.mockResolvedValueOnce({
      watermark: 12,
      changed_item_ids: [],
      removed_item_ids: [],
    });
    await collectionStore.refreshDeltas();

    // The failed run must not have advanced the cursor past the committed 10.
    expect(mocks.fetchCollectionItemChanges).toHaveBeenLastCalledWith(
      '60',
      null,
      expect.objectContaining({ since: 10 })
    );
  });

  it('discards a reconciliation that resolves after a scope switch', async () => {
    let resolveChanges;
    mocks.fetchCollectionItemChanges.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveChanges = resolve;
        })
    );

    const pending = collectionStore.refreshDeltas();

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '61' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    resolveChanges({ watermark: 99, changed_item_ids: [1], removed_item_ids: [] });

    await expect(pending).resolves.toBe(false);
  });
});

describe('CollectionStore board configuration peek', () => {
  it('reports a pending then cached board configuration for the loaded scope', async () => {
    let resolveBootstrap;
    mocks.getBoardConfigurationBootstrap.mockReturnValue(
      new Promise((resolve) => {
        resolveBootstrap = resolve;
      })
    );

    const request = collectionStore.getBoardConfiguration('81', '71');
    expect(collectionStore.peekBoardConfiguration('81', '71')).toEqual({ pending: request });

    resolveBootstrap({
      board_configuration: { id: 3 },
      collection: null,
      referenced_workspace_ids: [],
      statuses: [],
    });
    await request;

    expect(collectionStore.peekBoardConfiguration('81', '71')).toEqual({ config: { id: 3 } });
  });

  it('returns null for a scope this store has not loaded', () => {
    expect(collectionStore.peekBoardConfiguration('999', '999')).toBeNull();
  });
});

describe('CollectionStore hierarchy continuation', () => {
  it('appends the next page for map and roadmap views and clears has-more', async () => {
    collectionStore.invalidate();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({
        items: Array.from({ length: options.page === 1 ? 250 : 50 }, (_, index) => ({
          id: (options.page - 1) * 250 + index + 1,
          status_id: 1,
        })),
        collectionName: 'Big hierarchy',
        // collectionService adds `limit` from the response page_size.
        pagination: {
          page: options.page,
          page_size: 250,
          limit: 250,
          total_items: 300,
          total_pages: 2,
        },
        watermark: 1,
      })
    );
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-map', params: { id: '77' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(collectionStore.items).toHaveLength(250);
    expect(collectionStore.itemsHasMore).toBe(true);
    expect(collectionStore.itemsRemainingCount).toBe(50);

    await collectionStore.loadMoreItems();

    expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
      '77',
      null,
      expect.objectContaining({ page: 2, limit: 250 })
    );
    expect(collectionStore.items).toHaveLength(300);
    expect(collectionStore.itemsHasMore).toBe(false);
    expect(collectionStore.itemsRemainingCount).toBe(0);
  });

  it('refreshes an accumulated tree from page 1 instead of offsetting past the loaded set', async () => {
    collectionStore.invalidate();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      const limit = options.limit ?? 100;
      const page = options.page ?? 1;
      const total = 150;
      const offset = (page - 1) * limit;
      const count = Math.max(0, Math.min(limit, total - offset));
      return Promise.resolve({
        items: Array.from({ length: count }, (_, index) => ({
          id: offset + index + 1,
          status_id: 1,
        })),
        collectionName: 'Big tree',
        pagination: {
          page,
          page_size: limit,
          limit,
          total_items: total,
          total_pages: Math.ceil(total / limit),
        },
        watermark: 1,
      });
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-tree', params: { id: '88' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(collectionStore.items).toHaveLength(100);

    await collectionStore.loadMoreItems();
    expect(collectionStore.items).toHaveLength(150);

    await collectionStore.refresh();

    // Reloading page 2 with limit 150 would offset to item 150 and blank the
    // tree; an accumulated hierarchy must reload from page 1.
    expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
      '88',
      null,
      expect.objectContaining({ page: 1, limit: 150 })
    );
    expect(collectionStore.items).toHaveLength(150);
  });

  it('completes a hierarchy refresh past the 1000-item request cap', async () => {
    collectionStore.invalidate();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) => {
      const limit = Math.min(options.limit ?? 100, 1000);
      const page = options.page ?? 1;
      const total = 1200;
      const offset = (page - 1) * limit;
      const count = Math.max(0, Math.min(limit, total - offset));
      return Promise.resolve({
        items: Array.from({ length: count }, (_, index) => ({
          id: offset + index + 1,
          status_id: 1,
        })),
        collectionName: 'Huge tree',
        pagination: {
          page,
          page_size: limit,
          limit,
          total_items: total,
          total_pages: Math.ceil(total / limit),
        },
        watermark: 1,
      });
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-tree', params: { id: '99' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    for (let index = 0; index < 11; index += 1) {
      await collectionStore.loadMoreItems();
    }
    expect(collectionStore.items).toHaveLength(1200);

    await collectionStore.refresh();

    expect(collectionStore.items).toHaveLength(1200);
    expect(collectionStore.items.at(-1)).toMatchObject({ id: 1200 });
  });
});

describe('CollectionStore list label refresh', () => {
  afterEach(() => collectionStore.reset());

  it('clears the last label from a refreshed list row when the server omits the array', async () => {
    collectionStore.invalidate();
    mocks.fetchCollectionItems.mockResolvedValueOnce({
      items: [{ id: 1, labels: [{ id: 9, name: 'ready' }] }],
      pagination: null,
      watermark: 1,
    });
    await collectionStore.load('123', null, 'workspace-list');
    mocks.fetchCollectionItemChanges.mockResolvedValueOnce({ changed_item_ids: [1], watermark: 2 });
    mocks.fetchItemsById.mockResolvedValueOnce([{ id: 1 }]);
    await collectionStore.refreshDeltas();
    expect(collectionStore.items[0].labels).toEqual([]);
  });
});

describe('CollectionStore hierarchy level scope', () => {
  it('pages filtered tree matches through deeper levels and refreshes the level counts on removal', async () => {
    collectionStore.invalidate();
    mocks.fetchCollectionItems.mockImplementation((_ws, _col, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.getLevelCounts.mockResolvedValue([{ level: 1, total: 1 }]);
    await collectionStore.load('123', null, 'workspace-tree');
    collectionStore.setSubFilter('label = "ready"');
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    await collectionStore.loadMoreItems();
    const options = mocks.fetchCollectionItems.mock.calls.at(-1)[2];
    expect(options).toMatchObject({
      page: 2,
      min_level: 1,
      sub_ql: '(label = "ready") AND status_completed = false',
    });
    expect(options).not.toHaveProperty('level');
    await collectionStore.ensureLevelCounts();
    mocks.getLevelCounts.mockResolvedValue([]);
    mocks.fetchCollectionItemChanges.mockResolvedValueOnce({ removed_item_ids: [1], watermark: 2 });
    await collectionStore.refreshDeltas();
    await vi.waitFor(() => expect(collectionStore.levelCounts).toEqual([]));
  });

  afterEach(() => {
    vi.restoreAllMocks();
    collectionStore.collectionTotal = null;
    collectionStore.hierarchyLevel = null;
  });

  it('scopes hierarchy item reads to the selected level and opts into has_children', async () => {
    collectionStore.invalidate();
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({
        items: [{ id: 1, status_id: 1 }],
        collectionName: 'Tree',
        pagination: {
          page: options.page ?? 1,
          page_size: 100,
          limit: 100,
          total_items: 1,
          total_pages: 1,
        },
        watermark: 1,
      })
    );
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-tree', params: { id: '100' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    collectionStore.setHierarchyLevel(2);
    await vi.waitFor(() =>
      expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
        '100',
        null,
        expect.objectContaining({ level: 2, include_has_children: true })
      )
    );

    // A non-hierarchy view never carries the level scope.
    collectionStore.invalidate();
    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '101' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
      '101',
      null,
      expect.not.objectContaining({ level: expect.anything() })
    );
  });

  it('reuses the collection and count when only the hierarchy level changes', async () => {
    collectionStore.invalidate();
    mocks.getCollection.mockResolvedValue({ id: 55, name: 'Tree', ql_query: '' });
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({
        items: [{ id: 1, status_id: 1 }],
        collectionName: 'Tree',
        pagination: {
          page: options.page ?? 1,
          page_size: 100,
          limit: 100,
          total_items: 1,
          total_pages: 1,
        },
        watermark: 1,
      })
    );
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });

    mocks.routeSubscriber({ view: 'workspace-tree', params: { id: '100', collectionId: '55' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(300));

    const collectionCalls = mocks.getCollection.mock.calls.length;
    const totalCalls = mocks.fetchCollectionTotal.mock.calls.length;

    collectionStore.setHierarchyLevel(2);
    await vi.waitFor(() =>
      expect(mocks.fetchCollectionItems).toHaveBeenLastCalledWith(
        '100',
        '55',
        expect.objectContaining({ level: 2 })
      )
    );

    // The level only re-scopes the item page: the collection metadata and the
    // unfiltered count are unchanged and must not be re-read.
    expect(mocks.getCollection).toHaveBeenCalledTimes(collectionCalls);
    expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(totalCalls);
  });
});

describe('CollectionStore hierarchy level resolution', () => {
  function levelCountsResult(levels) {
    return levels.map((level) => ({ level, name: `Level ${level}`, total: 1 }));
  }

  beforeEach(() => {
    collectionStore.invalidate();
    mocks.getLevelCounts.mockReset().mockResolvedValue([]);
    mocks.preferences.viewState = {};
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({
        items: [{ id: 1, status_id: 1 }],
        collectionName: 'Hierarchy',
        pagination: {
          page: options.page ?? 1,
          page_size: options.limit ?? 100,
          limit: options.limit ?? 100,
          total_items: 1,
          total_pages: 1,
        },
        watermark: 1,
      })
    );
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });
  });

  afterEach(() => {
    collectionStore.hierarchyLevel = null;
    collectionStore.levelCounts = [];
    mocks.preferences.viewState = {};
  });

  it('applies the resolved default level to the first item fetch', async () => {
    mocks.getLevelCounts.mockResolvedValue(
      levelCountsResult([0, 1]).map((entry, index) => ({ ...entry, total: index }))
    );

    mocks.routeSubscriber({ view: 'workspace-map', params: { id: '201' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    // The level resolves before the item page, so no unscoped page is issued.
    const itemCalls = mocks.fetchCollectionItems.mock.calls;
    expect(itemCalls.length).toBeGreaterThan(0);
    for (const [, , options] of itemCalls) {
      expect(options).toMatchObject({ level: 1, include_has_children: true });
    }
    expect(collectionStore.hierarchyLevel).toBe(1);
    expect(mocks.preferences.viewState['workspace-201'].map.hierarchy_level).toBe(1);
  });

  it('reloads level counts across hierarchy views in one scope', async () => {
    mocks.getLevelCounts.mockResolvedValue(levelCountsResult([1]));

    mocks.routeSubscriber({ view: 'workspace-map', params: { id: '202' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(mocks.getLevelCounts).toHaveBeenCalledTimes(1);

    // Switching to another hierarchy view in the same scope must not re-issue
    // the lookup, and the resolved level still applies.
    collectionStore.invalidate();
    mocks.routeSubscriber({ view: 'workspace-tree', params: { id: '202' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(mocks.getLevelCounts).toHaveBeenCalledTimes(2);
    expect(collectionStore.hierarchyLevel).toBe(1);
  });

  it('does not reuse a level or counts across workspace boundaries', async () => {
    mocks.getLevelCounts
      .mockResolvedValueOnce(levelCountsResult([1]))
      .mockResolvedValueOnce(levelCountsResult([2]));

    mocks.routeSubscriber({ view: 'workspace-map', params: { id: '210' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(collectionStore.hierarchyLevel).toBe(1);

    collectionStore.invalidate();
    mocks.routeSubscriber({ view: 'workspace-map', params: { id: '211' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    expect(collectionStore.hierarchyLevel).toBe(2);
    expect(mocks.getLevelCounts).toHaveBeenCalledTimes(2);
    expect(mocks.preferences.viewState['workspace-210'].map.hierarchy_level).toBe(1);
    expect(mocks.preferences.viewState['workspace-211'].map.hierarchy_level).toBe(2);
  });
});

describe('CollectionStore single-writer mutations', () => {
  beforeEach(() => {
    collectionStore.items = [];
    collectionStore.backlogItems = [];
    collectionStore.searchItems = [];
    collectionStore.boardConfiguration = null;
  });

  it('inserts created items into the right projection and deduplicates by id', () => {
    collectionStore.insertCreatedItem({ id: 1, status_id: 5 });
    collectionStore.insertCreatedItem({ id: 2, status_id: null }, { backlog: true });
    // A create event can arrive twice (modal plus delta or cross-tab frame).
    collectionStore.insertCreatedItem({ id: 1, status_id: 5 });
    collectionStore.insertCreatedItem({ id: 2, status_id: null }, { backlog: true });

    expect(collectionStore.items.map((item) => item.id)).toEqual([1]);
    expect(collectionStore.backlogItems.map((item) => item.id)).toEqual([2]);
  });

  it('patches the item across every projection that holds it', () => {
    const shared = { id: 7, status_id: 1, story_points: 1 };
    collectionStore.items = [{ ...shared }];
    collectionStore.backlogItems = [{ ...shared }];
    collectionStore.searchItems = [{ ...shared }];

    collectionStore.patchItem(7, { status_id: 2, story_points: 3 });

    expect(collectionStore.items[0]).toMatchObject({ status_id: 2, story_points: 3 });
    expect(collectionStore.backlogItems[0]).toMatchObject({ status_id: 2, story_points: 3 });
    expect(collectionStore.searchItems[0]).toMatchObject({ status_id: 2, story_points: 3 });
  });

  it('leaves projection identity untouched when the item is not loaded', () => {
    collectionStore.items = [{ id: 1 }];
    collectionStore.backlogItems = [{ id: 2 }];
    const items = collectionStore.items;
    const backlog = collectionStore.backlogItems;

    collectionStore.patchItem(99, { status_id: 3 });

    expect(collectionStore.items).toBe(items);
    expect(collectionStore.backlogItems).toBe(backlog);
  });

  it('moves a backlog row to the requested boundary', () => {
    collectionStore.backlogItems = [{ id: 1 }, { id: 2 }, { id: 3 }];

    collectionStore.moveBacklogItemToBoundary({ id: 3 }, 'start');
    expect(collectionStore.backlogItems.map((item) => item.id)).toEqual([3, 1, 2]);

    collectionStore.moveBacklogItemToBoundary({ id: 3 }, 'end');
    expect(collectionStore.backlogItems.map((item) => item.id)).toEqual([1, 2, 3]);
  });

  it('only caches a saved board configuration for the loaded scope', async () => {
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({
      board_configuration: { id: 3 },
      collection: null,
      referenced_workspace_ids: [],
      statuses: [],
    });
    await collectionStore.getBoardConfiguration('81', '71');

    collectionStore.setBoardConfiguration({ id: 4 }, '81', '71');
    expect(collectionStore.boardConfiguration).toEqual({ id: 4 });

    collectionStore.setBoardConfiguration({ id: 5 }, '82', '72');
    expect(collectionStore.boardConfiguration).toEqual({ id: 4 });
  });
});

describe('CollectionStore deferred collection count', () => {
  beforeEach(() => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve(itemResult(options))
    );
    mocks.fetchCollectionBacklog.mockResolvedValue({
      items: [],
      pagination: { page: 1, page_size: 100, total_items: 0, total_pages: 0 },
    });
    mocks.fetchCollectionItemChanges.mockResolvedValue({
      watermark: 100,
      changed_item_ids: [],
      removed_item_ids: [],
    });
    mocks.getBoardConfigurationBootstrap.mockResolvedValue({ board_configuration: null });
    mocks.fetchCollectionTotal.mockReset();
    mocks.fetchCollectionTotal.mockResolvedValue({ total: 300, watermark: 100 });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    collectionStore.collectionTotal = null;
  });

  it('publishes item rows before the count resolves', async () => {
    let resolveCount;
    mocks.fetchCollectionTotal.mockReturnValue(
      new Promise((resolve) => {
        resolveCount = resolve;
      })
    );

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '90' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    // Rows are visible while the count is still in flight.
    expect(collectionStore.items).toHaveLength(1);
    expect(collectionStore.collectionTotal).toBeNull();
    expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(1);

    resolveCount({ total: 7, watermark: 100 });
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(7));
  });

  it('folds many invalidations during a pending count into one follow-up', async () => {
    let resolveCount;
    mocks.fetchCollectionTotal.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveCount = resolve;
      })
    );
    mocks.fetchCollectionTotal.mockResolvedValue({ total: 8, watermark: 100 });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '91' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(1);

    for (let i = 0; i < 20; i += 1) {
      collectionStore.applyItem({ id: 1, status_id: 1 });
    }
    // All 20 collapse into the dirty flag; no parallel count reads.
    expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(1);

    resolveCount({ total: 7, watermark: 100 });
    await vi.waitFor(() => expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(8));
  });

  it('keeps the last known count when a refresh fails', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    mocks.fetchCollectionTotal.mockResolvedValueOnce({ total: 12, watermark: 100 });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '92' } });
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(12));

    mocks.fetchCollectionTotal.mockRejectedValueOnce(new Error('offline'));
    collectionStore.applyItem({ id: 1, status_id: 1 });
    await vi.waitFor(() => expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(errorSpy).toHaveBeenCalled());

    // A failed refresh keeps the stale value; it never degrades to 0 or null.
    expect(collectionStore.collectionTotal).toBe(12);
  });

  it('discards a count that resolves after a scope switch', async () => {
    let resolveFirst;
    mocks.fetchCollectionTotal.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveFirst = resolve;
      })
    );
    mocks.fetchCollectionTotal.mockResolvedValue({ total: 50, watermark: 100 });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '93' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '94' } });
    await vi.waitFor(() => expect(collectionStore.loading).toBe(false));
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(50));

    resolveFirst({ total: 999, watermark: 100 });
    await Promise.resolve();
    await Promise.resolve();

    expect(collectionStore.collectionTotal).toBe(50);
  });

  it('requests the unfiltered count for the loaded scope', async () => {
    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '95' } });
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(300));

    expect(mocks.fetchCollectionTotal).toHaveBeenCalledWith(
      '95',
      null,
      expect.objectContaining({ readPolicy: { priority: 'background' } })
    );
  });

  it('combines a late count watermark as a minimum for the delta cursor', async () => {
    mocks.fetchCollectionItems.mockImplementation((_workspaceId, _collectionId, options) =>
      Promise.resolve({ ...itemResult(options), watermark: 10 })
    );
    mocks.fetchCollectionTotal.mockResolvedValue({ total: 3, watermark: 4 });

    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '96' } });
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(3));

    await collectionStore.refreshDeltas();

    expect(mocks.fetchCollectionItemChanges).toHaveBeenLastCalledWith(
      '96',
      null,
      expect.objectContaining({ since: 4 })
    );
  });

  it('does not refetch the count for a delta with no loaded changes', async () => {
    mocks.routeSubscriber({ view: 'workspace-list', params: { id: '97' } });
    await vi.waitFor(() => expect(collectionStore.collectionTotal).toBe(300));
    const countCalls = mocks.fetchCollectionTotal.mock.calls.length;

    await collectionStore.refreshDeltas();

    expect(mocks.fetchCollectionTotal).toHaveBeenCalledTimes(countCalls);
  });
});
