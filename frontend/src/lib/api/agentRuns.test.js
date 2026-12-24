import { expect, it, vi } from 'vitest';
import { agentRuns } from './agentRuns.js';
import { fetchV2Data } from './core.js';

vi.mock('./core.js', () => ({ fetchV2Data: vi.fn() }));

it('keeps each reader’s opaque cursor through empty polls and interleaved reads', async () => {
  fetchV2Data
    .mockResolvedValueOnce({ events: [{ id: 9 }], next_cursor: 'a+b', has_more: true })
    .mockResolvedValueOnce({ events: [{ id: 10 }], next_cursor: 'other', has_more: false })
    .mockResolvedValueOnce({ events: [], has_more: false });
  const first = await agentRuns.listEventsAfter(7);
  expect(first).toEqual({ events: [{ id: 9 }], cursor: 'a+b', hasMore: true });
  await agentRuns.listEventsAfter(7);
  const empty = await agentRuns.listEventsAfter(7, first.cursor);
  expect(fetchV2Data).toHaveBeenLastCalledWith('/agent-runs/7/events?page_size=200&cursor=a%2Bb');
  expect(empty).toEqual({ events: [], cursor: first.cursor, hasMore: false });
});
