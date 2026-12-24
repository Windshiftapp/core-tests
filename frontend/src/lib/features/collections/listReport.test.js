import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { items } from '../../api/items.js';
import ListReportHarness from './ListReportHarness.svelte';

vi.mock('../../api/items.js', () => ({ items: { groups: vi.fn() } }));
vi.mock('../../stores/toasts.svelte.js', () => ({ surfaceError: vi.fn() }));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function report(total, id) {
  return { total, group_count: 1, groups: [{ key: '7', count: total, items: [{ id }] }] };
}

test('a late continuation cannot append another workspace’s rows', async () => {
  const more = Promise.withResolvers();
  items.groups.mockResolvedValueOnce(report(2, 1)).mockReturnValueOnce(more.promise)
    .mockResolvedValueOnce(report(3, 3));
  const { rerender } = render(ListReportHarness, { workspaceId: 11 });
  await fireEvent.click(await screen.findByTestId('more'));
  const [filters, options] = items.groups.mock.calls[1];
  expect(filters).toMatchObject({ workspace_id: 11, group_key: '7', item_offset: 1 });
  await rerender({ workspaceId: 12 });
  expect(options.signal.aborted).toBe(true);
  expect(await screen.findByTestId('total')).toHaveTextContent('3');
  more.resolve(report(2, 2));
  await more.promise;
  await tick();
  expect(screen.getByTestId('more')).toHaveTextContent('1');
  expect(items.groups).toHaveBeenCalledTimes(3);
});

test('a failed refresh clears outdated totals and can be retried', async () => {
  items.groups.mockResolvedValueOnce(report(2, 1)).mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(report(1, 1));
  const { rerender } = render(ListReportHarness, { workspaceId: 11, revision: 1 });
  expect(await screen.findByTestId('total')).toHaveTextContent('2');
  await rerender({ workspaceId: 11, revision: 2 });
  const retry = await screen.findByTestId('retry');
  expect(screen.queryByTestId('total')).toBeNull();
  await fireEvent.click(retry);
  expect(await screen.findByTestId('total')).toHaveTextContent('1');
});

test('refreshes every loaded page in server order and stops at the new group size', async () => {
  items.groups
    .mockResolvedValueOnce(report(4, 1))
    .mockResolvedValueOnce(report(4, 2))
    .mockResolvedValueOnce(report(4, 3))
    .mockResolvedValueOnce(report(4, 3))
    .mockResolvedValueOnce(report(4, 1))
    .mockResolvedValueOnce(report(4, 4))
    .mockResolvedValueOnce(report(2, 4))
    .mockResolvedValueOnce(report(2, 3));
  const { rerender } = render(ListReportHarness, { workspaceId: 11 });
  const more = await screen.findByTestId('more');
  await fireEvent.click(more);
  await fireEvent.click(more);
  expect(screen.getByTestId('rows-7')).toHaveTextContent('1,2,3');
  await rerender({ workspaceId: 11, revision: 1 });
  await screen.findByText('3,1,4');
  await rerender({ workspaceId: 11, revision: 2 });
  await screen.findByText('4,3');
  expect(items.groups.mock.calls.map(([query]) => query.item_offset)).toEqual([
    undefined, 1, 2, undefined, 1, 2, undefined, 1,
  ]);
});

test('discarding a refresh while restoring a group does not carry its depth into the next scope', async () => {
  const restore = Promise.withResolvers();
  items.groups
    .mockResolvedValueOnce(report(2, 1))
    .mockResolvedValueOnce(report(2, 2))
    .mockResolvedValueOnce(report(2, 3))
    .mockReturnValueOnce(restore.promise)
    .mockResolvedValueOnce(report(3, 8));
  const { rerender } = render(ListReportHarness, { workspaceId: 11 });
  await fireEvent.click(await screen.findByTestId('more'));
  await rerender({ workspaceId: 11, revision: 1 });
  expect(items.groups).toHaveBeenCalledTimes(4);
  expect(screen.getByTestId('rows-7')).toHaveTextContent('1,2');
  await rerender({ workspaceId: 12, revision: 1 });
  expect(items.groups.mock.calls[3][1].signal.aborted).toBe(true);
  restore.resolve(report(2, 4));
  await restore.promise;
  await tick();
  expect(screen.getByTestId('rows-7')).toHaveTextContent(/^8$/);
  expect(items.groups).toHaveBeenCalledTimes(5);
});
