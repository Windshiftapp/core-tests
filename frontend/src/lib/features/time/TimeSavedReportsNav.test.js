import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getSavedReports: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock('../../router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ path: '/time/worklogs', params: {}, query: {} }),
    navigate: mocks.navigate,
  };
});

vi.mock('../../stores/permissions.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    permissionStore: writable({
      userPermissionKeys: new Set(['customers.manage', 'project.manage']),
    }),
    isSystemAdmin: writable(false),
  };
});

vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../layout/NavigationSidebar.svelte', async () => ({
  default: (await import('./TimeNavChildrenStub.svelte')).default,
}));
vi.mock('../../api/time.js', () => ({
  time: {
    savedReports: { getAll: mocks.getSavedReports },
  },
}));
vi.mock('./TimeEntry.svelte', async () => ({
  default: (await import('./TimeEntryStub.svelte')).default,
}));
vi.mock('./Timesheet.svelte', async () => ({
  default: (await import('./TimesheetStub.svelte')).default,
}));
vi.mock('./TimeCustomers.svelte', async () => ({
  default: (await import('./TimeCustomersStub.svelte')).default,
}));
vi.mock('./TimeProjects.svelte', async () => ({
  default: (await import('./TimeProjectsStub.svelte')).default,
}));
const { savedTimeReports } = await import('../../stores/savedTimeReports.svelte.js');
const { default: Time } = await import('./Time.svelte');

function savedReport(id) {
  return {
    id,
    name: `Report ${id}`,
    mode: 'personal',
    customer_id: null,
    customer_name: '',
    project_id: null,
    project_name: '',
    date_from: '2026-01-01',
    date_to: '2026-01-31',
    description_filter: '',
    created_at: 1_767_225_600 - id,
    updated_at: 1_767_225_600 - id,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  savedTimeReports.reset();
  mocks.getSavedReports.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
});

describe('Time saved reports navigation', () => {
  it('shows the ten newest reports and a link to the full list', async () => {
    mocks.getSavedReports.mockResolvedValue(
      Array.from({ length: 12 }, (_, index) => savedReport(index + 1))
    );

    render(Time);

    await screen.findByTestId('time-saved-report-1');
    expect(screen.queryByTestId('time-saved-report-11')).toBeNull();
    expect(screen.queryByTestId('time-saved-report-12')).toBeNull();

    await fireEvent.click(screen.getByTestId('time-saved-reports-show-more'));
    expect(mocks.navigate).toHaveBeenCalledWith('/time/worklogs?reports=all');
  });

  it('opens a saved report from the navigation list', async () => {
    mocks.getSavedReports.mockResolvedValue([savedReport(4)]);

    render(Time);

    await screen.findByTestId('time-saved-reports-show-more');
    await fireEvent.click(await screen.findByTestId('time-saved-report-4'));
    expect(mocks.navigate).toHaveBeenCalledWith('/time/worklogs?report=4');
  });

  it('keeps the saved-report section out of the navigation when none exist', async () => {
    render(Time);

    await waitFor(() => expect(mocks.getSavedReports).toHaveBeenCalledTimes(1));
    expect(screen.queryByText('time.reports.savedReports')).toBeNull();
    expect(screen.queryByTestId('time-saved-reports-show-more')).toBeNull();
  });
});
