import { describe, expect, it } from 'vitest';
import { overviewChartData, overviewChartRange } from './overviewChartData.js';

describe('overview UTC chart buckets', () => {
  it.each([
    ['2030-01-06T00:30:00Z', { from: '2029-12-16', to: '2030-01-06' }],
    ['2030-03-10T23:30:00-02:00', { from: '2030-02-17', to: '2030-03-11' }],
    ['2028-03-01T00:00:00Z', { from: '2028-02-06', to: '2028-03-01' }],
  ])('uses Sunday-start weeks and UTC calendar dates at %s', (at, expected) => {
    expect(overviewChartRange(new Date(at))).toEqual(expected);
  });

  it('includes today and leap day in the seven-day creation series', () => {
    expect(overviewChartRange(new Date('2028-03-01T00:00:00Z'), false)).toEqual({
      from: '2028-02-24',
      to: '2028-03-01',
    });
    const result = overviewChartData(
      [
        { date: '2028-02-23', created: 999 },
        { date: '2028-02-24', created: 1007 },
        { date: '2028-02-29', created: 3 },
        { date: '2028-03-01', created: 1 },
        { date: '2028-03-02', created: 999 },
      ],
      '2028-03-01'
    );
    expect(result.created.map((point) => point.count)).toEqual([1007, 0, 0, 0, 0, 3, 1]);
    expect(result.created.map((point) => point.date)).toEqual([
      '2028-02-24', '2028-02-25', '2028-02-26', '2028-02-27', '2028-02-28', '2028-02-29', '2028-03-01',
    ]);
  });
});
