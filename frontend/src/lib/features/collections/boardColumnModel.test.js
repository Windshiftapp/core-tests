import { describe, expect, it, vi } from 'vitest';
import { buildBoardColumnModel, boardSortDisablesManualReorder } from './boardColumnModel.js';
import { boardStatusIdForItem } from './boardColumns.js';
import { buildBoardSwimlanes } from './boardSwimlanes.js';

const columns = [
  { id: 'open', status_ids: [10, 11], wip_limit: 2 },
  { id: 'doing', status_ids: [20] },
  { id: 'done', status_ids: [30] },
];
const ids = (model) =>
  model.lanes.map(({ columns }) => columns.map(({ items }) => items.map(({ id }) => id)));

describe('board column model', () => {
  it('preserves rank order, empty columns, loaded counts and WIP state', () => {
    const items = [
      { id: 3, status_id: 11 },
      { id: 1, status_id: 10 },
      { id: 5, status_id: 99 },
      { id: 2, status_id: 10 },
      { id: 4, status_id: 30 },
    ];
    const lane = { id: 'all', items };
    const model = buildBoardColumnModel({ lanes: [lane], columns });

    expect(ids(model)).toEqual([[[3, 1, 2], [], [4]]]);
    expect(model.totalVisibleItems).toBe(4);
    expect(model.lanes[0].lane).toBe(lane);
    expect(
      model.lanes[0].columns.map(
        ({ columnIndex, total, hiddenItemCount, wipCount, isOverWip }) => ({
          columnIndex,
          total,
          hiddenItemCount,
          wipCount,
          isOverWip,
        })
      )
    ).toEqual([
      { columnIndex: 0, total: 3, hiddenItemCount: 0, wipCount: 3, isOverWip: true },
      { columnIndex: 1, total: 0, hiddenItemCount: 0, wipCount: 0, isOverWip: false },
      { columnIndex: 2, total: 1, hiddenItemCount: 0, wipCount: 1, isOverWip: false },
    ]);
    expect(items.map(({ id }) => id)).toEqual([3, 1, 5, 2, 4]);
  });

  it('sorts bubble buckets by recency fallback then descending ID without mutating rank order', () => {
    const items = [
      { id: 1, status_id: 10, last_active_at: '2026-11-01T00:00:00Z' },
      { id: 2, status_id: 10, updated_at: '2026-11-02T00:00:00Z' },
      { id: 3, status_id: 10, created_at: '2026-11-02T00:00:00Z' },
      { id: 4, status_id: 10, last_active_at: 'invalid' },
      { id: 5, status_id: 10 },
    ];
    const options = { lanes: [{ id: 'all', items }], columns };
    expect(ids(buildBoardColumnModel({ ...options, sortMode: 'bubble' }))).toEqual([
      [[3, 2, 1, 5, 4], [], []],
    ]);
    expect(ids(buildBoardColumnModel(options))).toEqual([[[1, 2, 3, 4, 5], [], []]]);
  });

  it('retains deferred totals without inflating loaded totals or WIP', () => {
    const model = buildBoardColumnModel({
      lanes: [
        {
          id: 'all',
          items: [
            { id: 1, status_id: 10 },
            { id: 2, status_id: 11 },
          ],
        },
      ],
      columns,
      deferred: { statusIds: [11], total: 50 },
    });
    expect(model.totalVisibleItems).toBe(2);
    expect(model.lanes[0].columns[0]).toMatchObject({
      total: 51,
      hiddenItemCount: 49,
      wipCount: 2,
      isOverWip: false,
    });
    expect(model.lanes[0].columns[1]).toMatchObject({ total: 0, hiddenItemCount: 0 });
  });

  it('uses loaded totals when a deferred partition spans multiple columns or its total lags a patch', () => {
    const lanes = [
      {
        id: 'all',
        items: [
          { id: 1, status_id: 10 },
          { id: 2, status_id: 20 },
        ],
      },
    ];
    const split = buildBoardColumnModel({
      lanes,
      columns,
      deferred: { statusIds: [10, 20], total: 99 },
    });
    expect(split.lanes[0].columns.map(({ total }) => total)).toEqual([1, 1, 0]);
    const lagging = buildBoardColumnModel({
      lanes,
      columns,
      deferred: { statusIds: [10], total: 0 },
    });
    expect(lagging.lanes[0].columns[0]).toMatchObject({ total: 1, hiddenItemCount: 0 });
  });

  it('maps personal endpoints without changing regular workspace membership', () => {
    const items = [
      { id: 1, workspace_id: 7, status_id: 1 },
      { id: 2, workspace_id: 7, status_id: 3 },
      { id: 3, workspace_id: 8, status_id: 20 },
      { id: 4, workspace_id: 8, status_id: 3 },
    ];
    const model = buildBoardColumnModel({
      lanes: [{ id: 'all', items }],
      columns,
      statusIdForItem: (item) => boardStatusIdForItem(item, columns, new Set([7])),
    });
    expect(ids(model)).toEqual([[[1], [3], [2]]]);
    expect(items.map(({ status_id }) => status_id)).toEqual([1, 3, 20, 3]);
  });

  it('retains overlapping column membership but does not duplicate repeated status IDs', () => {
    const model = buildBoardColumnModel({
      lanes: [
        { id: 'one', items: [{ id: 1, status_id: 10 }] },
        { id: 'empty', items: [] },
      ],
      columns: [
        { id: 'a', status_ids: [10, 10] },
        { id: 'b', status_ids: [10] },
      ],
    });
    expect(ids(model)).toEqual([
      [[1], [1]],
      [[], []],
    ]);
    expect(model.totalVisibleItems).toBe(2);
    expect(buildBoardColumnModel()).toEqual({ lanes: [], totalVisibleItems: 0 });
  });

  it('rebuilds filtered milestone buckets after a status patch and page append', () => {
    const milestone = { id: 1, name: 'Release', status: 'planning' };
    const initial = [
      { id: 1, status_id: 10, milestones: [milestone] },
      { id: 2, status_id: 20, milestones: [] },
      { id: 3, status_id: 10, milestones: [milestone] },
    ];
    const build = (items, filteredItems = items) =>
      buildBoardColumnModel({
        columns,
        lanes: buildBoardSwimlanes({
          groupBy: { dimension: 'milestone' },
          items,
          filteredItems,
          milestones: [milestone],
        }),
      });
    const original = build(initial);
    expect(ids(original)).toEqual([
      [[1, 3], [], []],
      [[], [2], []],
    ]);
    expect(ids(build(initial, [initial[2]]))).toEqual([
      [[3], [], []],
      [[], [], []],
    ]);

    const patched = initial.map((item) => (item.id === 1 ? { ...item, status_id: 30 } : item));
    expect(ids(build(patched))).toEqual([
      [[3], [], [1]],
      [[], [2], []],
    ]);
    const appended = [...patched, { id: 4, status_id: 20, milestones: [milestone] }];
    const next = build(appended);
    expect(ids(next)).toEqual([
      [[3], [4], [1]],
      [[], [2], []],
    ]);
    expect(next.totalVisibleItems).toBe(4);
    expect(ids(original)).toEqual([
      [[1, 3], [], []],
      [[], [2], []],
    ]);
  });

  it('keeps item-type parents out of the card counts and preserves empty parent lanes', () => {
    const parent = { id: 1, item_type_id: 5, status_id: 10 };
    const child = { id: 2, item_type_id: 6, parent_id: 1, status_id: 20 };
    const emptyParent = { id: 3, item_type_id: 5, status_id: 10 };
    const items = [parent, child, emptyParent];
    const lanes = buildBoardSwimlanes({
      groupBy: { dimension: 'item-type', itemTypeId: 5 },
      items,
      filteredItems: items,
    });
    const model = buildBoardColumnModel({ lanes, columns });
    expect(ids(model)).toEqual([
      [[], [2], []],
      [[], [], []],
      [[], [], []],
    ]);
    expect(model.totalVisibleItems).toBe(1);
  });

  it.each([500, 1000])('resolves each of %i items once, independent of column count', (size) => {
    const items = Array.from({ length: size }, (_, id) => ({ id, status_id: id % 12 }));
    const manyColumns = Array.from({ length: 12 }, (_, id) => ({ id, status_ids: [id] }));
    const statusIdForItem = vi.fn((item) => boardStatusIdForItem(item, manyColumns));
    const model = buildBoardColumnModel({
      lanes: [{ id: 'all', items }],
      columns: manyColumns,
      statusIdForItem,
    });

    expect(model.totalVisibleItems).toBe(size);
    expect(statusIdForItem).toHaveBeenCalledTimes(size);
  });

  it('reads each bubble timestamp once rather than in each comparison', () => {
    let reads = 0;
    const items = Array.from({ length: 1000 }, (_, id) => ({
      id,
      status_id: 10,
      get last_active_at() {
        reads++;
        return `2026-11-${String(((id * 17) % 28) + 1).padStart(2, '0')}T00:00:00Z`;
      },
    }));
    const model = buildBoardColumnModel({
      lanes: [{ id: 'all', items }],
      columns,
      sortMode: 'bubble',
    });

    expect(model.totalVisibleItems).toBe(1000);
    expect(model.lanes[0].columns[0].items[0].id).toBe(975);
    expect(reads).toBe(1000);
  });
});

describe('board manual reorder guard', () => {
  it('disables manual reorder for bubble and for an imported collection default', () => {
    expect(boardSortDisablesManualReorder('bubble', false)).toBe(true);
    expect(boardSortDisablesManualReorder('bubble', true)).toBe(true);
    expect(boardSortDisablesManualReorder('default', true)).toBe(true);
  });

  it('keeps manual reorder for explicit rank and for a default with no saved sort', () => {
    expect(boardSortDisablesManualReorder('rank', true)).toBe(false);
    expect(boardSortDisablesManualReorder('rank', false)).toBe(false);
    // A collection with no saved sort falls back to native rank, which is the
    // directly editable manual order.
    expect(boardSortDisablesManualReorder('default', false)).toBe(false);
  });
});
