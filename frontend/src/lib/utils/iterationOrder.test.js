import { describe, expect, it } from 'vitest';
import { latestActiveLocalIteration, sortIterations } from './iterationOrder.js';

describe('latestActiveLocalIteration', () => {
  it('ignores display order, globals and inactive iterations when picking the board shortcut', () => {
    const local = { id: 2, status: 'active', start_date: '2026-03-01' };
    const others = [
      { id: 3, status: 'active', start_date: '2026-04-01', is_global: true },
      { id: 4, status: 'planned', start_date: '2026-05-01' },
    ];
    expect(latestActiveLocalIteration(others)).toBeUndefined();
    const rows = [...others, { ...local, id: 1 }, local, { ...local, id: 5, start_date: '2026-01-01' }];
    expect(latestActiveLocalIteration(rows)).toBe(local);
    expect(latestActiveLocalIteration(rows.reverse())).toBe(local);
  });
});

describe('sortIterations', () => {
  it('groups active first, then planned, then completed/cancelled', () => {
    const sorted = sortIterations([
      { id: 1, name: 'Completed', status: 'completed', start_date: '2026-01-01' },
      { id: 2, name: 'Planned', status: 'planned', start_date: '2026-01-01' },
      { id: 3, name: 'Active', status: 'active', start_date: '2026-01-01' },
      { id: 4, name: 'Cancelled', status: 'cancelled', start_date: '2026-01-01' },
    ]);

    expect(sorted.map((iteration) => iteration.status)).toEqual([
      'active',
      'planned',
      'completed',
      'cancelled',
    ]);
  });

  it('puts the soonest planned start first, with undated iterations last', () => {
    const sorted = sortIterations([
      { id: 1, name: 'Old', status: 'planned', start_date: '2026-01-01' },
      { id: 4, name: 'Undated', status: 'planned' },
      { id: 2, name: 'New', status: 'planned', start_date: '2026-06-01' },
      { id: 3, name: 'Middle', status: 'planned', start_date: '2026-03-01' },
    ]);

    expect(sorted.map((iteration) => iteration.name)).toEqual(['Old', 'Middle', 'New', 'Undated']);
  });

  it('orders equal planned start dates by ascending ID instead of name', () => {
    const sorted = sortIterations([
      { id: 10, name: 'Zulu', status: 'planned', start_date: '2026-01-01' },
      { id: 12, name: 'Bravo', status: 'planned', start_date: '2026-01-01' },
      { id: 11, name: 'Alpha', status: 'planned', start_date: '2026-01-01' },
    ]);

    expect(sorted.map((iteration) => iteration.name)).toEqual(['Zulu', 'Alpha', 'Bravo']);
  });

  it.each(['completed', 'cancelled'])('orders %s by newest start, then highest ID, then undated', (status) => {
    const sorted = sortIterations([
      { id: 1, status, start_date: '2026-05-01' },
      { id: 2, status, start_date: '2026-01-01' },
      { id: 3, status, start_date: '2026-05-01' },
      { id: 4, status, start_date: null },
    ]);
    expect(sorted.map(({ id }) => id)).toEqual([3, 1, 2, 4]);
  });

  it('interleaves local and global iterations by date', () => {
    const sorted = sortIterations([
      { id: 1, name: 'Local older', status: 'planned', start_date: '2026-01-01' },
      { id: 2, name: 'Global newer', status: 'planned', start_date: '2026-05-01', is_global: true },
      { id: 3, name: 'Local later', status: 'planned', start_date: '2026-06-01' },
    ]);

    expect(sorted.map((iteration) => iteration.name)).toEqual([
      'Local older',
      'Global newer',
      'Local later',
    ]);
  });

  it('does not mutate the input array', () => {
    const input = [
      { id: 1, status: 'planned', start_date: '2026-01-01' },
      { id: 2, status: 'active', start_date: '2026-01-01' },
    ];
    const before = [...input];

    sortIterations(input);

    expect(input).toEqual(before);
  });
});
