import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  aggregate: vi.fn(),
  getPage: vi.fn(),
  getProjects: vi.fn(),
  getProjectPage: vi.fn(),
  getCustomers: vi.fn(),
  getSavedReports: vi.fn(),
  createSavedReport: vi.fn(),
  deleteSavedReport: vi.fn(),
}));

vi.mock('../../api/portal.js', () => ({
  customerOrganisations: { getAll: mocks.getCustomers },
}));

vi.mock('../../api/time.js', () => ({
  time: {
    projects: { getAll: mocks.getProjects, getWorklogsPage: mocks.getProjectPage },
    worklogs: { aggregate: mocks.aggregate, getPage: mocks.getPage },
    savedReports: {
      getAll: mocks.getSavedReports,
      create: mocks.createSavedReport,
      delete: mocks.deleteSavedReport,
    },
  },
}));

vi.mock('../../router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ path: '/time/worklogs', params: {}, query: {} }),
    navigate: vi.fn(),
  };
});

vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: null },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

const { currentRoute } = await import('../../router.js');
const { savedTimeReports } = await import('../../stores/savedTimeReports.svelte.js');
const { default: TimeReports } = await import('./TimeReports.svelte');

function worklog(id) {
  const start = 1_767_225_600 + id * 3600; // deterministic unix seconds
  return {
    id,
    user_id: 1,
    user_name: 'Agent',
    customer_name: 'Customer',
    project_name: 'Project',
    description: `entry-${id}`,
    start_time: start,
    end_time: start + 1800,
    duration_minutes: 30,
  };
}

let originalCreateObjectURL;
let originalRevokeObjectURL;
let capturedBlob;

beforeEach(() => {
  vi.clearAllMocks();
  savedTimeReports.reset();
  currentRoute.set({ path: '/time/worklogs', params: {}, query: {} });
  mocks.getProjects.mockResolvedValue([]);
  mocks.getCustomers.mockResolvedValue([]);
  mocks.getSavedReports.mockResolvedValue([]);
  mocks.aggregate.mockResolvedValue({ totals: { duration_ms: 1_800_000, entry_count: 1 } });
  mocks.getPage.mockResolvedValue({
    data: [worklog(1)],
    pagination: { total: 1, total_pages: 1 },
  });

  capturedBlob = null;
  originalCreateObjectURL = URL.createObjectURL;
  originalRevokeObjectURL = URL.revokeObjectURL;
  URL.createObjectURL = vi.fn((blob) => {
    capturedBlob = blob;
    return 'blob:mock';
  });
  URL.revokeObjectURL = vi.fn();
});

afterEach(() => {
  URL.createObjectURL = originalCreateObjectURL;
  URL.revokeObjectURL = originalRevokeObjectURL;
  document.body.innerHTML = '';
});

describe('TimeReports', () => {
  it('keeps personal scope and applied dates when loading the next page', async () => {
    mocks.getPage.mockResolvedValueOnce({
      data: Array.from({ length: 100 }, (_, i) => worklog(i + 1)),
      pagination: { total_items: 101, total_pages: 2 },
    });
    render(TimeReports);
    await waitFor(() => expect(mocks.getPage).toHaveBeenCalledTimes(1));
    expect(mocks.aggregate).toHaveBeenCalledWith(expect.objectContaining({ mine: true }));
    const applied = mocks.getPage.mock.calls[0][0];
    expect(applied.mine).toBe(true);
    await fireEvent.click(screen.getByTestId('time-report-date-from-clear'));
    await fireEvent.click(await screen.findByTestId('time-report-load-more'));
    expect(mocks.getPage).toHaveBeenLastCalledWith({ ...applied, page: 2 });
  });

  it('does not refetch or clear the report when a date bound is cleared (WI-1584)', async () => {
    render(TimeReports, { props: { workspaceId: 1 } });

    await waitFor(() => expect(mocks.getPage).toHaveBeenCalledTimes(1));
    const pageCalls = mocks.getPage.mock.calls.length;
    const aggregateCalls = mocks.aggregate.mock.calls.length;

    await fireEvent.click(screen.getByTestId('time-report-date-from-clear'));
    await fireEvent.click(screen.getByTestId('time-report-apply-filters'));

    // The incomplete range must not issue a rejected query that resets the
    // report to an empty/zero state.
    await Promise.resolve();
    expect(mocks.getPage.mock.calls.length).toBe(pageCalls);
    expect(mocks.aggregate.mock.calls.length).toBe(aggregateCalls);
  });

  it('exports every personal worklog exactly once across pagination (WI-1583)', async () => {
    const firstPage = Array.from({ length: 100 }, (_, i) => worklog(i + 1));
    const exportPage = Array.from({ length: 150 }, (_, i) => worklog(i + 1));
    mocks.getPage.mockImplementation((filters) => {
      if (filters.page_size === 100) {
        return Promise.resolve({ data: firstPage, pagination: { total: 150, total_pages: 2 } });
      }
      return Promise.resolve({ data: exportPage, pagination: { total: 150, total_pages: 1 } });
    });

    render(TimeReports, { props: { workspaceId: 1 } });
    await waitFor(() =>
      expect(mocks.getPage).toHaveBeenCalledWith(expect.objectContaining({ page_size: 100 }))
    );

    const applied = mocks.getPage.mock.calls[0][0];
    await fireEvent.click(screen.getByTestId('time-report-date-from-clear'));
    await fireEvent.click(screen.getByTestId('time-report-export-csv'));
    await waitFor(() => expect(capturedBlob).not.toBeNull());
    expect(mocks.getPage).toHaveBeenLastCalledWith(
      expect.objectContaining({ date_from: applied.date_from, date_to: applied.date_to, mine: true })
    );

    const csv = await new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(reader.result);
      reader.onerror = () => reject(reader.error);
      reader.readAsText(capturedBlob);
    });
    const entryRows = csv.split('\n').filter((line) => line.includes('entry-'));
    expect(entryRows).toHaveLength(150);
    expect(new Set(entryRows).size).toBe(150);
  });
});


describe('TimeReports saved reports', () => {
  it('saves the applied personal filters from the header dialog', async () => {
    render(TimeReports);

    await waitFor(() => expect(mocks.getPage).toHaveBeenCalledTimes(1));
    const saveButton = screen.getByTestId('time-report-save');
    expect(saveButton).toBeDisabled();

    await fireEvent.click(screen.getByTestId('time-report-apply-filters'));
    await waitFor(() => expect(mocks.getPage).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(saveButton).not.toBeDisabled());

    await fireEvent.click(saveButton);
    const nameInput = await screen.findByTestId('time-report-name');
    await fireEvent.input(nameInput, { target: { value: 'Monthly customer hours' } });
    await fireEvent.click(screen.getByTestId('time-report-save-confirm'));

    await waitFor(() =>
      expect(mocks.createSavedReport).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Monthly customer hours',
          mode: 'personal',
          date_from: expect.any(String),
          date_to: expect.any(String),
          description_filter: '',
        })
      )
    );
  });

  it('does not offer saving until edited filters are applied again', async () => {
    render(TimeReports);

    await waitFor(() => expect(mocks.getPage).toHaveBeenCalledTimes(1));
    const saveButton = screen.getByTestId('time-report-save');
    expect(saveButton).toBeDisabled();

    await fireEvent.click(screen.getByTestId('time-report-apply-filters'));
    await waitFor(() => expect(saveButton).not.toBeDisabled());

    await fireEvent.click(screen.getByTestId('time-report-date-from-clear'));

    await waitFor(() => expect(saveButton).toBeDisabled());
  });

  it('loads a saved report selected through the report query parameter', async () => {
    mocks.getSavedReports.mockResolvedValue([
      {
        id: 7,
        name: 'February hours',
        mode: 'personal',
        customer_id: 5,
        customer_name: 'Acme',
        project_id: null,
        project_name: '',
        date_from: '2026-02-01',
        date_to: '2026-02-28',
        description_filter: 'review',
        created_at: 1_767_225_600,
        updated_at: 1_767_225_600,
      },
    ]);
    currentRoute.set({ path: '/time/worklogs', params: {}, query: { report: '7' } });

    render(TimeReports);

    await waitFor(() =>
      expect(mocks.getPage).toHaveBeenCalledWith(
        expect.objectContaining({
          customer_id: 5,
          date_from: '2026-02-01',
          date_to: '2026-02-28',
          description_filter: 'review',
        })
      )
    );
  });
});

describe('TimeReports saved report re-run', () => {
  it('re-runs the open saved report when its shortcut is activated again', async () => {
    mocks.getSavedReports.mockResolvedValue([
      {
        id: 9,
        name: 'Monthly hours',
        mode: 'personal',
        customer_id: null,
        customer_name: '',
        project_id: null,
        project_name: '',
        date_from: '2026-02-01',
        date_to: '2026-02-28',
        description_filter: '',
        created_at: 1_767_225_600,
        updated_at: 1_767_225_600,
      },
    ]);
    currentRoute.set({ path: '/time/worklogs', params: {}, query: { report: '9' } });

    render(TimeReports);

    await waitFor(() =>
      expect(mocks.getPage).toHaveBeenCalledWith(
        expect.objectContaining({ date_from: '2026-02-01', date_to: '2026-02-28' })
      )
    );
    const callsBeforeRerun = mocks.getPage.mock.calls.length;

    savedTimeReports.requestRun(9);

    await waitFor(() => expect(mocks.getPage.mock.calls.length).toBeGreaterThan(callsBeforeRerun));
  });
});

describe('TimeReports mode load isolation', () => {
  it('shows lifetime project budget usage even when the report covers only 30 minutes', async () => {
    mocks.getProjects.mockResolvedValue([
      { id: 99, name: 'Project', is_manager: true, total_hours: 15, settings: { max_hours: 20 } },
    ]);
    mocks.getSavedReports.mockResolvedValue([
      { id: 5, name: 'February', mode: 'project', project_id: 99, date_from: '2026-02-01', date_to: '2026-02-28' },
    ]);
    mocks.aggregate.mockResolvedValue({ daily: [], totals: [{ user_id: 1, duration_minutes: 30, entries: 1 }] });
    mocks.getProjectPage.mockResolvedValue({ data: [worklog(1)], pagination: { total_pages: 1 } });
    currentRoute.set({ path: '/time/worklogs', params: {}, query: { report: '5' } });

    render(TimeReports);

    expect(await screen.findByText('15 / 20h (75%)')).toBeVisible();
  });

  it('exports the applied project range after the form changes', async () => {
    const range = { date_from: '2026-02-01', date_to: '2026-02-28' };
    mocks.getProjects.mockResolvedValue([{ id: 99, name: 'Project', is_manager: true }]);
    mocks.getSavedReports.mockResolvedValue([
      { id: 5, name: 'February', mode: 'project', project_id: 99, ...range },
    ]);
    mocks.aggregate.mockResolvedValue({ daily: [], totals: [{ user_id: 1, duration_minutes: 30, entries: 1 }] });
    mocks.getProjectPage.mockResolvedValue({ data: [worklog(1)], pagination: { total_pages: 1 } });
    currentRoute.set({ path: '/time/worklogs', params: {}, query: { report: '5' } });
    render(TimeReports);
    const button = await screen.findByTestId('time-report-export-csv');
    await waitFor(() => expect(button).toBeEnabled());
    await fireEvent.click(screen.getByTestId('project-report-date-from-clear'));
    await fireEvent.click(button);
    expect(mocks.getProjectPage).toHaveBeenCalledWith(99, expect.objectContaining(range));
  });

  it('clears personal loading when a project request supersedes it', async () => {
    mocks.getProjects.mockResolvedValue([
      { id: 99, name: 'Project', is_manager: true, customer_id: 1 },
    ]);
    mocks.getSavedReports.mockResolvedValue([
      {
        id: 5,
        name: 'Project report',
        mode: 'project',
        customer_id: null,
        customer_name: '',
        project_id: 99,
        project_name: 'Project',
        date_from: '2026-02-01',
        date_to: '2026-02-28',
        description_filter: '',
        created_at: 1_767_225_600,
        updated_at: 1_767_225_600,
      },
    ]);

    let resolvePersonalAggregate;
    let resolvePersonalPage;
    mocks.aggregate.mockImplementation((filters) => {
      if (filters.project_id) {
        return Promise.resolve({ daily: [], totals: [] });
      }
      return new Promise((resolve) => {
        resolvePersonalAggregate = resolve;
      });
    });
    mocks.getPage.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolvePersonalPage = resolve;
        })
    );

    render(TimeReports);
    await waitFor(() => expect(mocks.getPage).toHaveBeenCalledTimes(1));

    currentRoute.set({ path: '/time/worklogs', params: {}, query: { report: '5' } });
    await waitFor(() =>
      expect(mocks.aggregate).toHaveBeenCalledWith(expect.objectContaining({ project_id: 99 }))
    );

    resolvePersonalAggregate({ totals: { duration_ms: 1_800_000, entry_count: 1 }, daily: [] });
    resolvePersonalPage({
      data: [worklog(1)],
      pagination: { total: 1, total_pages: 1 },
    });

    await fireEvent.click(screen.getByText('time.reports.personal'));
    await waitFor(() => expect(screen.getByTestId('time-report-apply-filters')).toBeEnabled());
  });
});
