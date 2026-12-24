import { afterEach, expect, it, vi } from 'vitest';
import { time } from '../api/time.js';
import { timeEntryStore } from './timeEntryStore.svelte.js';

vi.mock('../api/time.js', () => ({ time: { worklogs: { getAll: vi.fn().mockResolvedValue([]) } } }));
vi.mock('./auth.svelte.js', () => ({ authStore: { currentUser: { timezone: 'Europe/Berlin' } } }));

afterEach(() => {
  timeEntryStore.reset();
  vi.clearAllMocks();
});

it('keeps a matching project but drops a hidden project when switching customers', async () => {
  timeEntryStore.projects = [{ id: 4, status: 'Active', customer_id: 1 }];
  timeEntryStore.setFilter('project_id', 4);
  timeEntryStore.setFilter('customer_id', 1);
  await timeEntryStore.applyFilters();
  expect(time.worklogs.getAll).toHaveBeenLastCalledWith(
    expect.objectContaining({ customer_id: 1, project_id: 4 })
  );
  timeEntryStore.setFilter('customer_id', 2);
  await timeEntryStore.applyFilters();
  expect(time.worklogs.getAll).toHaveBeenLastCalledWith(
    expect.objectContaining({ customer_id: 2, project_id: '' })
  );
});

it('keeps unfiltered results when an older filtered request finishes after Clear', async () => {
  const pending = Promise.withResolvers();
  time.worklogs.getAll.mockReturnValueOnce(pending.promise).mockResolvedValueOnce([{ id: 1 }, { id: 2 }]);
  timeEntryStore.setFilter('customer_id', 1);
  const filtered = timeEntryStore.applyFilters();
  await timeEntryStore.clearFilters();
  expect(timeEntryStore.worklogs).toHaveLength(2);
  pending.resolve([{ id: 1 }]);
  await filtered;
  expect(timeEntryStore.worklogs).toEqual([{ id: 1 }, { id: 2 }]);
});

it('sends both date bounds and the reporting timezone when applying entry filters', async () => {
  timeEntryStore.setFilter('date_from', '2026-12-01');
  timeEntryStore.setFilter('date_to', '2026-12-31');
  await timeEntryStore.applyFilters();
  expect(time.worklogs.getAll).toHaveBeenCalledWith(expect.objectContaining({
    date_from: '2026-12-01', date_to: '2026-12-31', timezone: 'Europe/Berlin',
  }));
});
