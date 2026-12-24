// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fetchAPI } from '../../api/core.js';
import { items } from '../../api/items.js';
import { setWeekStartPreference } from '../../stores/calendar.svelte.js';
import { i18n } from '../../stores/i18n.svelte.js';
import WeeklyCalendar from './WeeklyCalendar.svelte';

const permissions = vi.hoisted(() => ({ canEdit: vi.fn(() => true) }));

vi.mock('../../api/core.js', async (importOriginal) => ({
  ...(await importOriginal()),
  fetchAPI: vi.fn().mockResolvedValue({}),
}));
vi.mock('../../api/items.js', () => ({
  items: { getAll: vi.fn().mockResolvedValue({ data: [] }) },
}));
vi.mock('../../api/workflows.js', () => ({ statuses: { getAll: vi.fn().mockResolvedValue([]) } }));
vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 7, timezone: 'UTC' } },
}));
vi.mock('../../stores/workspaces.svelte.js', () => {
  const store = writable({ personalWorkspace: { id: 3 } });
  return {
    workspacesStore: { ...store, loadPersonalWorkspace: vi.fn().mockResolvedValue(undefined) },
  };
});
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: permissions,
}));

beforeEach(async () => {
  permissions.canEdit.mockReset().mockReturnValue(true);
  vi.mocked(items.getAll).mockReset().mockResolvedValue({ data: [] });
  vi.mocked(fetchAPI).mockReset().mockResolvedValue({});
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-01-07T12:00:00Z'));
  await i18n.setLocale('en');
  setWeekStartPreference('monday');
});
afterEach(() => {
  cleanup();
  setWeekStartPreference('auto');
  vi.useRealTimers();
  vi.clearAllMocks();
});

it('realigns displayed columns and scheduled-item requests when the week start changes', async () => {
  render(WeeklyCalendar);
  await waitFor(() =>
    expect(fetchAPI).toHaveBeenLastCalledWith(
      '/calendar/scheduled-items?user_id=7&start_date=2026-01-05&end_date=2026-01-11'
    )
  );
  expect(
    screen.getAllByTestId('calendar-day-header').map((header) => header.getAttribute('data-date'))
  ).toEqual([
    '2026-01-05',
    '2026-01-06',
    '2026-01-07',
    '2026-01-08',
    '2026-01-09',
    '2026-01-10',
    '2026-01-11',
  ]);
  setWeekStartPreference('saturday');
  await waitFor(() =>
    expect(fetchAPI).toHaveBeenLastCalledWith(
      '/calendar/scheduled-items?user_id=7&start_date=2026-01-03&end_date=2026-01-09'
    )
  );
  expect(screen.getAllByTestId('calendar-day-header')[0].getAttribute('data-date')).toBe(
    '2026-01-03'
  );
  await fireEvent.click(screen.getByTestId('next-week'));
  await waitFor(() =>
    expect(fetchAPI).toHaveBeenLastCalledWith(
      '/calendar/scheduled-items?user_id=7&start_date=2026-01-10&end_date=2026-01-16'
    )
  );
  expect(screen.getAllByTestId('calendar-day-header')[0].getAttribute('data-date')).toBe(
    '2026-01-10'
  );
});

it('only offers scheduling controls for items the user can edit', async () => {
  permissions.canEdit.mockImplementation((workspaceId) => workspaceId === 30);
  vi.mocked(items.getAll).mockImplementation(async (filters) => {
    if (filters.workspace_id) return { data: [] };
    return {
      data: [
        { id: 10, workspace_id: 20, title: 'Read-only assignment' },
        { id: 11, workspace_id: 30, title: 'Editable assignment' },
      ],
    };
  });
  vi.mocked(fetchAPI).mockImplementation(async (url) => {
    if (!url.startsWith('/calendar/scheduled-items')) return {};
    return {
      '2026-01-07': [
        {
          id: 21,
          workspace_id: 20,
          workspace_key: 'RO',
          title: 'Read-only scheduled',
          scheduled_time: '10:00',
          duration_minutes: 60,
        },
        {
          id: 22,
          workspace_id: 30,
          workspace_key: 'ED',
          title: 'Editable scheduled',
          scheduled_time: '11:00',
          duration_minutes: 60,
        },
      ],
    };
  });

  render(WeeklyCalendar);

  expect(await screen.findByTestId('calendar-scheduled-item-21')).toHaveAttribute(
    'draggable',
    'false'
  );
  expect(screen.queryByTestId('calendar-unschedule-21')).not.toBeInTheDocument();
  expect(screen.getByTestId('calendar-scheduled-item-22')).toHaveAttribute('draggable', 'true');
  expect(screen.getByTestId('calendar-unschedule-22')).toBeInTheDocument();

  await fireEvent.click(screen.getByTestId('calendar-toggle-tasks'));
  expect(screen.getByTestId('calendar-sidebar-item-10')).toHaveAttribute('draggable', 'false');
  expect(screen.getByTestId('calendar-sidebar-item-11')).toHaveAttribute('draggable', 'true');
  expect(screen.getByRole('button', { name: 'Read-only assignment' })).toBeInTheDocument();
});
