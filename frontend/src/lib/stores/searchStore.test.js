import { beforeEach, describe, expect, test, vi } from 'vitest';
import { items } from '../api/items.js';
import { queryLanguage } from '../api/queryLanguage.js';
import { createWorkItemSearchStore } from './searchStore.svelte.js';

vi.mock('../api/items.js', () => ({
  items: { getAll: vi.fn() },
}));

vi.mock('../composables/useConfirm.js', () => ({
  confirm: vi.fn(async () => true),
}));

vi.mock('../api/queryLanguage.js', () => ({
  queryLanguage: {
    getCatalog: vi.fn(async () => ({
      fields: [
        {
          name: 'requestType',
          label: 'requestType',
          aliases: ['request_type'],
          value_type: 'string',
          operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
        },
        {
          name: 'cfid_7',
          label: 'Due',
          aliases: ['cf_due'],
          field_type: 'date',
          value_type: 'date',
          operators: ['=', '!=', '<', '<=', '>', '>=', 'IS NULL', 'IS NOT NULL'],
        },
        {
          name: 'cfid_8',
          label: 'Stage',
          aliases: ['cf_stage'],
          field_type: 'text',
          value_type: 'string',
          operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
        },
      ],
    })),
  },
}));

beforeEach(() => vi.resetAllMocks());

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

describe('createWorkItemSearchStore request ordering', () => {
  test('a superseded success cannot overwrite newer results', async () => {
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    store.subscribe((value) => {
      state = value;
    });
    const first = deferred();
    const second = deferred();
    items.getAll
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);

    const firstRun = store.executeSearch({ page: 1, limit: 50 });
    const secondRun = store.executeSearch({ page: 2, limit: 50 });

    second.resolve({
      data: [{ id: 2 }],
      pagination: { page: 2, page_size: 50, total_items: 1, total_pages: 1 },
    });
    await secondRun;
    expect(state.workItems).toEqual([{ id: 2 }]);

    first.resolve({
      data: [{ id: 1 }],
      pagination: { page: 1, page_size: 50, total_items: 1, total_pages: 1 },
    });
    await firstRun;
    expect(state.workItems).toEqual([{ id: 2 }]);
    expect(state.pagination.page).toBe(2);
  });

  test('a stale failure leaves newer results and error state intact', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    store.subscribe((value) => {
      state = value;
    });
    const first = deferred();
    const second = deferred();
    items.getAll
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);

    const firstRun = store.executeSearch();
    const secondRun = store.executeSearch();

    second.resolve({ data: [{ id: 2 }], pagination: null });
    await secondRun;
    first.reject(new Error('stale failure'));
    await firstRun;
    errorSpy.mockRestore();

    expect(state.workItems).toEqual([{ id: 2 }]);
    expect(state.qlError).toBe(null);
  });

  test('the current failure clears results and reports the error', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    store.subscribe((value) => {
      state = value;
    });
    const failing = deferred();
    items.getAll.mockImplementationOnce(() => failing.promise);

    const run = store.executeSearch();
    failing.reject(new Error('boom'));
    await run;
    errorSpy.mockRestore();

    expect(state.qlError).toBe('boom');
    expect(state.workItems).toEqual([]);
    expect(state.loadingItems).toBe(false);
  });
});

test('collection searches treat an empty query as unrestricted and preserve v2 pagination', async () => {
  const store = createWorkItemSearchStore({ allowEmptyQuery: true });
  let state;
  const unsubscribe = store.subscribe((value) => {
    state = value;
  });
  const pagination = { page: 2, page_size: 25, total_items: 26, total_pages: 2 };
  items.getAll.mockResolvedValue({ data: [{ id: 26 }], pagination });
  try {
    await store.executeSearch({ page: 2, limit: 25 });
    expect(items.getAll).toHaveBeenCalledWith({ ql: '', page: 2, limit: 25 });
    expect(state.workItems).toEqual([{ id: 26 }]);
    expect(state.pagination).toEqual(pagination);
  } finally {
    unsubscribe();
  }
});

test('an unconfigured global search waits for a query', async () => {
  const store = createWorkItemSearchStore();
  await store.executeSearch();
  expect(items.getAll).not.toHaveBeenCalled();
});

describe('createWorkItemSearchStore URL round-trip', () => {
  const nullFilter = {
    field: { id: 'cf_due', type: 'date', name: 'Due' },
    operator: 'IS NULL',
    value: '',
    values: [],
  };

  test('serializes and restores a value-free null filter', async () => {
    window.history.replaceState({}, '', '/');
    const store = createWorkItemSearchStore();
    store.setDynamicFilters([nullFilter]);
    store.syncToURL();

    const params = new URLSearchParams(window.location.search);
    expect(JSON.parse(params.get('dynamicFilters'))).toEqual([nullFilter]);

    const restored = createWorkItemSearchStore();
    let state;
    restored.subscribe((value) => {
      state = value;
    });
    await restored.restoreFromURL();
    expect(state.dynamicFilters).toHaveLength(1);
    expect(state.dynamicFilters[0]).toMatchObject({
      operator: 'IS NULL',
      value: '',
      values: [],
      invalid: false,
    });
    expect(state.dynamicFilters[0].field).toMatchObject({ id: 'cfid_7', name: 'Due' });
  });

  test('refreshes a URL row and blocks execution when its operator was removed', async () => {
    window.history.replaceState({}, '', '/');
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    const staleRow = {
      field: {
        id: 'requestType',
        name: 'Request Type',
        type: 'text',
        completion: {
          operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
        },
      },
      operator: '~',
      value: 'Support',
      values: [],
    };
    store.setDynamicFilters([staleRow]);
    store.syncToURL();

    const restored = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    restored.subscribe((value) => {
      state = value;
    });
    await restored.restoreFromURL();

    expect(state.dynamicFilters[0].operator).toBe('~');
    expect(state.dynamicFilters[0].invalid).toBe(true);
    expect(state.qlQuery).toBe('`requestType` ~ "Support"');

    await restored.executeSearch({ page: 1, limit: 50 });
    expect(items.getAll).not.toHaveBeenCalled();
    expect(state.qlError).toBe('collections.savedFilterInvalid');
  });

  test('keeps null filters alongside value filters', () => {
    window.history.replaceState({}, '', '/');
    const store = createWorkItemSearchStore();
    const valueFilter = {
      field: { id: 'cf_stage', type: 'text' },
      operator: '=',
      value: 'draft',
      values: [],
    };
    store.setSelectedStatuses([3]);
    store.setDynamicFilters([
      { ...nullFilter, operator: 'IS NOT NULL' },
      valueFilter,
    ]);
    store.syncToURL();

    const params = new URLSearchParams(window.location.search);
    expect(params.get('statuses')).toBe('3');
    expect(JSON.parse(params.get('dynamicFilters'))).toEqual([
      { ...nullFilter, operator: 'IS NOT NULL' },
      valueFilter,
    ]);
  });

  test('a null-only filter counts as an active filter', () => {
    const store = createWorkItemSearchStore();
    let state;
    store.subscribe((value) => {
      state = value;
    });
    store.setDynamicFilters([nullFilter]);
    expect(state.hasFilters).toBe(true);
  });

  test('counts a blocking-only row as an active filter', () => {
    const store = createWorkItemSearchStore();
    let state;
    store.subscribe((value) => {
      state = value;
    });
    store.setDynamicFilters([
      {
        field: { id: 'requestType', type: 'text' },
        operator: '=',
        value: '',
        values: [],
        invalid: true,
        invalidReason: 'value_required',
      },
    ]);
    expect(state.hasFilters).toBe(true);
  });

  test('discards a stale catalog response after a newer navigation', async () => {
    const firstCatalog = deferred();
    queryLanguage.getCatalog.mockImplementationOnce(() => firstCatalog.promise);

    const olderRow = {
      field: { id: 'cf_stage', type: 'text', name: 'Stage' },
      operator: '=',
      value: 'older',
      values: [],
    };
    window.history.replaceState(
      {},
      '',
      `/?dynamicFilters=${encodeURIComponent(JSON.stringify([olderRow]))}`
    );
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    store.subscribe((value) => {
      state = value;
    });
    const olderRestore = store.restoreFromURL();

    // A newer history entry replaces the pending restore before its catalog
    // resolves; the late rows must not be merged into the new state.
    window.history.replaceState({}, '', '/?search=newer');
    await store.restoreFromURL();

    firstCatalog.resolve({ fields: [] });
    await olderRestore;

    expect(state.searchQuery).toBe('newer');
    expect(state.dynamicFilters).toHaveLength(0);
  });

  test('marks URL rows pending and blocks execution when the catalog fails', async () => {
    queryLanguage.getCatalog.mockRejectedValueOnce(new Error('offline'));
    const staleRow = {
      field: {
        id: 'requestType',
        name: 'Request Type',
        type: 'text',
        completion: { operators: ['=', '!=', '~', 'IN', 'NOT IN'] },
      },
      operator: '~',
      value: 'Support',
      values: [],
    };
    window.history.replaceState(
      {},
      '',
      `/?dynamicFilters=${encodeURIComponent(JSON.stringify([staleRow]))}`
    );
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    store.subscribe((value) => {
      state = value;
    });

    await store.restoreFromURL();

    expect(state.dynamicFilters[0].validationState).toBe('pending');
    expect(state.dynamicFilters[0].invalid).toBe(true);

    await store.executeSearch();
    expect(items.getAll).not.toHaveBeenCalled();
    expect(state.qlError).toBe('collections.savedFilterValidationPending');
  });

  test('keeps a blocking row in the URL so a reload cannot run a partial query', () => {
    window.history.replaceState({}, '', '/');
    const store = createWorkItemSearchStore();
    const complete = {
      field: { id: 'title', type: 'text' },
      operator: '=',
      value: 'first',
      values: [],
    };
    const incomplete = {
      field: { id: 'requestType', type: 'text' },
      operator: '=',
      value: '',
      values: [],
      invalid: true,
      invalidReason: 'value_required',
    };
    store.setDynamicFilters([complete, incomplete]);
    store.syncToURL();

    const params = new URLSearchParams(window.location.search);
    const rows = JSON.parse(params.get('dynamicFilters'));
    expect(rows).toHaveLength(2);
    expect(rows.some((row) => row.invalidReason === 'value_required')).toBe(true);
  });

  test('refuses to switch to raw mode while a row needs repair', async () => {
    const store = createWorkItemSearchStore({ allowEmptyQuery: true });
    let state;
    store.subscribe((value) => {
      state = value;
    });
    store.setDynamicFilters([
      {
        field: { id: 'requestType', type: 'text' },
        operator: '~',
        value: 'Support',
        values: [],
        invalid: true,
        invalidReason: 'operator_unsupported',
      },
    ]);

    await store.enterRawMode();
    expect(state.rawMode).toBe(false);
  });
});

describe('createWorkItemSearchStore workspace queries', () => {
  test('serializes selected workspace IDs as stable workspace keys', () => {
    const store = createWorkItemSearchStore();
    let state;
    const unsubscribe = store.subscribe((value) => {
      state = value;
    });

    store.setWorkspaces([
      { id: 7, key: 'WI', name: 'Windshift' },
      { id: 8, key: 'OPS', name: 'Operations' },
    ]);
    store.setSelectedWorkspaces([7, 8]);

    expect(state.qlQuery).toBe('workspaceKey IN ("WI", "OPS")');
    unsubscribe();
  });
});
