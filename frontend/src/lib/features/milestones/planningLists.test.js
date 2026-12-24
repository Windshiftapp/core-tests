import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, vi } from 'vitest';
import { test as it } from '../../../test-support/http.js';

vi.mock('../../stores/permissions.svelte.js', () => ({
  permissionStore: {
    subscribe: (run) => {
      run({ userPermissionKeys: new Set() });
      return () => {};
    },
  },
  isSystemAdmin: {
    subscribe: (run) => {
      run(false);
      return () => {};
    },
  },
}));
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: {
    canEdit: () => false,
    hasPermission: () => false,
  },
}));
vi.mock('../../router.js', () => ({
  currentRoute: {
    subscribe: (run) => {
      run({ params: {} });
      return () => {};
    },
  },
  navigate: vi.fn(),
}));
vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));

import { setProfileTimezone } from '../../stores/calendar.svelte.js';
import { categoriesStore } from '../../stores/categories.js';
import { milestonesStore } from '../../stores/milestones.js';
import { moduleSettings } from '../../stores/moduleSettings.js';
import { workspacesStore } from '../../stores/workspaces.svelte.js';
import Iterations from '../iterations/Iterations.svelte';
import Milestones from './Milestones.svelte';

const globalRelease = { id: 1, name: 'Shared release', is_global: true, status: 'planning' };
const localRelease = {
  id: 2,
  name: 'Workspace release',
  is_global: false,
  workspace_id: 23,
  status: 'planning',
};
let previousModuleSettings;

beforeEach(({ http }) => {
  vi.spyOn(console, 'error');
  milestonesStore.reset();
  categoriesStore.reset();
  workspacesStore.clear();
  previousModuleSettings = get(moduleSettings);
  moduleSettings.hydrate({ test_management_enabled: false });
  http.json('GET', '/api/milestone-categories', []);
  http.json('GET', '/api/iteration-types', []);
  http.json('GET', '/api/setup/modules', { test_management_enabled: false });
  http.json('GET', '/api/v2/workspaces?page=1&page_size=200', {
    data: [{ id: 23, name: 'Engineering' }],
    pagination: { total: 1, total_pages: 1 },
  });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  setProfileTimezone('UTC');
  milestonesStore.reset();
  categoriesStore.reset();
  workspacesStore.clear();
  moduleSettings.hydrate(previousModuleSettings);
  try {
    expect(console.error).not.toHaveBeenCalled();
  } finally {
    vi.restoreAllMocks();
  }
});

describe('milestones list scope', () => {
  it('keeps the calendar date and only marks past targets overdue', async ({ http }) => {
    vi.stubEnv('TZ', 'America/Los_Angeles');
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(2026, 11, 15, 12));
    http.json('GET', '/api/v2/milestones?page_size=100&page=1', {
      data: [
        { ...globalRelease, target_date: '2026-12-15' },
        { ...localRelease, target_date: '2026-12-14' },
      ],
      pagination: { total_pages: 1 },
    });
    render(Milestones);
    const today = within((await screen.findByText('Shared release')).closest('tr'));
    expect(today.getByText('Dec 15, 2026')).toBeVisible();
    expect(today.getByText('milestones.dueToday')).toBeVisible();
    expect(today.queryByText('milestones.overdue')).toBeNull();
    expect(screen.getByText('milestones.overdue')).toBeVisible();
  });

  it('shows global and accessible workspace entries on the global list', async ({ http }) => {
    http.json('GET', '/api/v2/milestones?page_size=100&page=1', {
      data: [globalRelease, localRelease],
      pagination: { total_pages: 1 },
    });
    render(Milestones);
    await screen.findByText('Shared release');
    expect(screen.getByText('Workspace release')).toBeInTheDocument();
    await waitFor(() => expect(get(workspacesStore).loaded).toBe(true));
    expect(get(workspacesStore).workspaces).toEqual([{ id: 23, name: 'Engineering' }]);
  });

  it('includes local and global entries in a workspace', async ({ http }) => {
    http.json('GET', '/api/v2/workspaces/23/milestones?include_global=true&page_size=100&page=1', {
      data: [globalRelease, localRelease],
      pagination: { total_pages: 1 },
    });
    render(Milestones, { workspaceId: 23 });
    await screen.findByText('Workspace release');
    expect(screen.getByText('Shared release')).toBeInTheDocument();
    await waitFor(() => expect(get(workspacesStore).loaded).toBe(true));
  });
});

describe('iterations list scope', () => {
  it('shows the inclusive date range and keeps today active until profile midnight', async ({ http }) => {
    setProfileTimezone('America/Los_Angeles');
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-12-16T05:00:00Z'));
    http.json('GET', '/api/v2/iterations?is_global=true&page_size=100&page=1', {
      data: [{ ...globalRelease, status: 'active', start_date: '2026-12-10', end_date: '2026-12-15' }],
      pagination: { total_pages: 1 },
    });
    render(Iterations);
    await screen.findByText('Shared release');
    expect(screen.getByText('Dec 10, 2026 → Dec 15, 2026')).toBeVisible();
    expect(screen.getByText('iterations.endsToday')).toBeVisible();
    expect(screen.queryByText('iterations.overdue')).toBeNull();
  });

  it.for(['type', 'date_range'])('sorts by %s in both directions', async (column, { http }) => {
    http.json('GET', '/api/v2/iterations?is_global=true&page_size=100&page=1', {
      data: [
        { ...globalRelease, type_name: 'Cycle', start_date: '2026-12-01', end_date: '2026-12-07' },
        {
          ...globalRelease,
          id: 3,
          name: 'Early',
          type_name: 'Sprint',
          start_date: '2026-11-01',
          end_date: '2026-11-07',
        },
      ],
      pagination: { total_pages: 1 },
    });
    render(Iterations);
    await screen.findByText('Shared release');
    const header = screen.getByTestId(`table-column-${column}`);
    const names = () => screen.getAllByTestId(/^iteration-name-/).map((node) => node.textContent);
    const ascending = column === 'type' ? ['Shared release', 'Early'] : ['Early', 'Shared release'];
    await fireEvent.click(header);
    expect(names()).toEqual(ascending);
    await fireEvent.click(header);
    expect(names()).toEqual(ascending.toReversed());
  });

  it('shows only global entries on the global list', async ({ http }) => {
    http.json('GET', '/api/v2/iterations?is_global=true&page_size=100&page=1', {
      data: [globalRelease],
      pagination: { total_pages: 1 },
    });
    render(Iterations);
    await screen.findByText('Shared release');
    expect(screen.queryByText('Workspace release')).not.toBeInTheDocument();
  });

  it('includes local and global entries in a workspace', async ({ http }) => {
    http.json('GET', '/api/v2/workspaces/23/iterations?include_global=true&page_size=100&page=1', {
      data: [globalRelease, localRelease],
      pagination: { total_pages: 1 },
    });
    render(Iterations, { workspaceId: 23 });
    await screen.findByText('Workspace release');
    expect(screen.getByText('Shared release')).toBeInTheDocument();
  });
});
