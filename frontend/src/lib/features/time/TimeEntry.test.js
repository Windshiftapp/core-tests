import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  drafts: [],
  openDraft: vi.fn(),
  removeDraft: vi.fn(),
}));

vi.mock('../../router.js', async () => {
  const { writable } = await import('svelte/store');
  const currentRoute = writable({ path: '/time', params: {}, query: {} });
  return {
    currentRoute,
    navigate: vi.fn((path) => {
      const [pathname, search] = path.split('?');
      currentRoute.set({
        path: pathname,
        params: {},
        query: Object.fromEntries(new URLSearchParams(search || '')),
      });
    }),
  };
});

vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));

vi.mock('../../stores/permissions.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    permissionStore: writable({ userPermissionKeys: new Set(['project.manage']) }),
    isSystemAdmin: writable(false),
  };
});

vi.mock('../../stores/auth.svelte.js', () => ({ authStore: { currentUser: null } }));

vi.mock('../../stores/timeEntryStore.svelte.js', () => ({
  timeEntryStore: {
    worklogs: [
      {
        id: 1,
        project_name: 'Project A',
        item_title: null,
        description: 'Logged work',
        start_time: 0,
        end_time: 1800,
        duration_minutes: 30,
      },
    ],
    customers: [],
    showOnboarding: false,
    filters: { customer_id: '', project_id: '', date_from: '', date_to: '' },
    activeProjects: [{ id: 1 }],
    filteredProjects: [],
    totalDuration: 30,
    init: vi.fn(),
    loadWorklogs: vi.fn(),
    applyFilters: vi.fn(),
    clearFilters: vi.fn(),
    setFilter: vi.fn(),
    formatTime: () => '00:00',
    formatDuration: () => '30m',
    openOnboarding: vi.fn(),
    closeOnboarding: vi.fn(),
    handleOnboardingCompleted: vi.fn(),
    deleteWorklog: vi.fn(),
  },
}));

vi.mock('../../stores/timeLogStore.svelte.js', () => ({
  timeLogStore: {
    show: false,
    revision: 0,
    get drafts() {
      return mocks.drafts;
    },
    get draftCount() {
      return mocks.drafts.length;
    },
    refreshDrafts: vi.fn(),
    open: vi.fn(),
    openDraft: mocks.openDraft,
    removeDraft: mocks.removeDraft,
  },
}));

vi.mock('../../composables/useConfirm.js', () => ({ confirm: vi.fn() }));

const { currentRoute } = await import('../../router.js');
const { default: TimeEntry } = await import('./TimeEntry.svelte');

function draft(id, overrides = {}) {
  return {
    id,
    item_title: `Draft ${id}`,
    project_name: 'Project B',
    description: '',
    duration_minutes: 45,
    ...overrides,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.drafts = [draft(7)];
  currentRoute.set({ path: '/time', params: {}, query: {} });
});

describe('TimeEntry tabs', () => {
  it('shows the worklogs tab by default without the drafts card', async () => {
    render(TimeEntry);

    await screen.findByTestId('worklog-row-1');
    expect(screen.queryByTestId('time-drafts-card')).toBeNull();
  });

  it('switches to the drafts tab from the tab bar', async () => {
    render(TimeEntry);
    await screen.findByTestId('worklog-row-1');

    await fireEvent.click(screen.getByTestId('time-entry-tab-drafts'));

    await screen.findByTestId('time-drafts-card');
    expect(screen.getByTestId('time-draft-7')).not.toBeNull();
    expect(screen.queryByTestId('worklog-row-1')).toBeNull();
  });

  it('opens the drafts tab from a deep link', async () => {
    currentRoute.set({ path: '/time', params: {}, query: { subtab: 'drafts' } });

    render(TimeEntry);

    await screen.findByTestId('time-drafts-card');
    expect(screen.getByTestId('time-draft-7')).not.toBeNull();
    expect(screen.queryByTestId('worklog-row-1')).toBeNull();
  });

  it('shows an empty state when there are no drafts', async () => {
    mocks.drafts = [];
    currentRoute.set({ path: '/time', params: {}, query: { subtab: 'drafts' } });

    render(TimeEntry);

    await screen.findByTestId('time-drafts-card');
    expect(screen.getByText('time.draftsEmptyTitle')).not.toBeNull();
    expect(screen.queryByTestId('time-draft-7')).toBeNull();
  });
});
