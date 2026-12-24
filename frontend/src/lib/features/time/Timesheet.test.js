import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { time } from '../../api/time.js';
import { surfaceError } from '../../stores/toasts.svelte.js';
import Timesheet from './Timesheet.svelte';

vi.mock('../../api/time.js', () => ({
  time: { worklogs: { getAll: vi.fn(), create: vi.fn() } },
}));
vi.mock('../../stores/timeEntryStore.svelte.js', () => ({
  timeEntryStore: {
    init: vi.fn(), customers: [], workspaces: [], workItems: [], activeProjects: [],
    projects: [{ id: 1, name: 'Project', status: 'Active' }],
  },
}));
vi.mock('../../stores/auth.svelte.js', () => ({ authStore: { currentUser: { timezone: 'UTC' } } }));
vi.mock('../../stores/toasts.svelte.js', () => ({ surfaceError: vi.fn(), errorToast: vi.fn() }));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: key => key, i18n: { locale: 'en' } }));

const entry = {
  id: 9, project_id: 1, start_time: Date.parse('2026-12-13T23:30Z') / 1000,
  end_time: Date.parse('2026-12-14T00:30Z') / 1000,
};

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-12-14T09:00Z'));
  time.worklogs.getAll.mockReset().mockResolvedValue([entry]);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

it('counts only the current week in each project total', async () => {
  render(Timesheet);
  await screen.findByText('Project');
  expect(document.querySelector('tbody td:last-child').textContent.trim()).toBe(
    document.querySelector('tfoot td:last-child').textContent.trim()
  );
  expect(document.querySelector('tbody td:last-child')).toHaveTextContent('30');
});

it('ignores a late read for the previous selection', async () => {
  const old = Promise.withResolvers();
  time.worklogs.getAll.mockReturnValueOnce(old.promise).mockResolvedValue([]);
  render(Timesheet);
  await waitFor(() => expect(time.worklogs.getAll).toHaveBeenCalledTimes(2));
  await fireEvent.click(screen.getByLabelText('time.calendar.nextWeek'));
  await screen.findByText('time.timesheet.noEntries');
  old.resolve([entry]);
  await old.promise;
  await vi.dynamicImportSettled();
  expect(screen.queryByText('Project')).not.toBeInTheDocument();
});

it('keeps the draft available for retry when booking fails', async () => {
  time.worklogs.create.mockRejectedValueOnce(new Error('offline'));
  render(Timesheet);
  await screen.findByText('Project');
  await fireEvent.click(document.querySelector('tbody td[role=button]'));
  const description = document.getElementById('time-log-description');
  await fireEvent.input(description, { target: { value: 'Planning' } });
  await fireEvent.input(document.getElementById('time-log-duration'), { target: { value: '1h' } });
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  await waitFor(() => expect(time.worklogs.create).toHaveBeenCalledTimes(1));
  expect(description).toBeInTheDocument();
  expect(description).toHaveValue('Planning');
  expect(surfaceError).toHaveBeenCalled();
});
