import { describe, expect, it } from 'vitest';
import { mergePageUpdate, selectOverviewPages } from './pageState.js';

describe('mergePageUpdate', () => {
  it('preserves hydrated labels when an update response omits them', () => {
    const labels = [{ id: 7, name: 'Founding', color: '#2563eb' }];

    expect(
      mergePageUpdate(
        { id: 3, title: 'Draft', content: 'Body', labels },
        { id: 3, title: 'Draft', content: 'Body', metadata: { icon: 'Check' } }
      )
    ).toEqual({
      id: 3,
      title: 'Draft',
      content: 'Body',
      metadata: { icon: 'Check' },
      labels,
    });
  });

  it('uses labels returned by the update endpoint when present', () => {
    const updatedLabels = [{ id: 8, name: 'Legal', color: '#059669' }];

    expect(
      mergePageUpdate(
        { id: 3, labels: [{ id: 7, name: 'Founding' }] },
        { id: 3, labels: updatedLabels }
      ).labels
    ).toBe(updatedLabels);
  });

  it('can preserve a newer local content draft', () => {
    expect(
      mergePageUpdate(
        { id: 3, labels: [] },
        { id: 3, content: 'Saved snapshot' },
        'Newer local draft'
      ).content
    ).toBe('Newer local draft');
  });
});

const page = (id, updated_at, extra = {}) => ({ id, title: `Page ${id}`, updated_at, ...extra });

describe('selectOverviewPages', () => {
  it('orders the most recently updated documents first', () => {
    const result = selectOverviewPages([
      page(1, '2026-01-01T00:00:00Z'),
      page(2, '2026-03-01T00:00:00Z'),
      page(3, '2026-02-01T00:00:00Z'),
    ]);

    expect(result.map((p) => p.id)).toEqual([2, 3, 1]);
  });

  it('caps the overview at the requested limit', () => {
    const pages = Array.from({ length: 12 }, (_, index) =>
      page(index + 1, `2026-01-${String(index + 1).padStart(2, '0')}T00:00:00Z`)
    );

    expect(selectOverviewPages(pages, 8)).toHaveLength(8);
    // The newest twelve are 12..1, so the first eight are 12..5.
    expect(selectOverviewPages(pages, 8).map((p) => p.id)).toEqual([12, 11, 10, 9, 8, 7, 6, 5]);
  });

  it('falls back to the incoming tree order when no page has a timestamp', () => {
    const pages = [page(1), page(2), page(3)];

    expect(selectOverviewPages(pages).map((p) => p.id)).toEqual([1, 2, 3]);
  });

  it('keeps undated pages after the dated ones', () => {
    const result = selectOverviewPages([
      page(1),
      page(2, '2026-03-01T00:00:00Z'),
      page(3),
      page(4, '2026-01-01T00:00:00Z'),
    ]);

    expect(result.map((p) => p.id)).toEqual([2, 4, 1, 3]);
  });

  it('drops entries without an id and tolerates missing input', () => {
    expect(
      selectOverviewPages([page(1, '2026-01-01T00:00:00Z'), { title: 'draft' }]).map((p) => p.id)
    ).toEqual([1]);
    expect(selectOverviewPages(null)).toEqual([]);
  });
});
