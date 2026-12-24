import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../api/configuration.js', () => ({
  catalogs: { getGlobalBootstrap: vi.fn() },
  customFields: { getAll: vi.fn() },
  itemTypes: { getAll: vi.fn() },
  priorities: { getAll: vi.fn() },
}));
vi.mock('../../api/misc.js', () => ({ labels: { getAll: vi.fn() } }));
vi.mock('../../api/planning.js', () => ({
  iterations: { getAll: vi.fn() },
  milestones: { getAll: vi.fn() },
  milestoneCategories: { getAll: vi.fn() },
}));
vi.mock('../../api/workspaces.js', () => ({
  workspaces: { get: vi.fn(), getBootstrap: vi.fn() },
}));
vi.mock('../../api/workflows.js', () => ({ statusCategories: { getAll: vi.fn() } }));
vi.mock('../../api/users.js', () => ({
  getAssignableUsers: vi.fn(),
  getUserDisplayBatch: vi.fn(),
}));
vi.mock('../../api/readScheduler.js', () => ({
  BACKGROUND_READ: {},
  FOREGROUND_READ: {},
}));
vi.mock('../../utils/backgroundSync.js', () => ({
  canRunBackgroundSync: () => false,
  isExpectedBackgroundSyncError: () => false,
  onBackgroundSyncAvailable: vi.fn(),
}));

const { workspaceDataStore } = await import('../../stores/workspaceDataStore.svelte.js');
const { default: Probe } = await import('./CollectionReferenceDisplayProbe.svelte');

beforeEach(() => {
  workspaceDataStore.reset();
});

afterEach(cleanup);

describe('collection reference display source', () => {
  it('prefers the workspace catalog and falls back to the search catalog when empty', async () => {
    workspaceDataStore.statuses = [{ id: 1, name: 'Workspace status' }];
    workspaceDataStore.statusCategories = [{ id: 1, name: 'Workspace category' }];
    workspaceDataStore.priorities = [{ id: 1, name: 'Workspace priority' }];
    const searchState = () => ({
      allStatuses: [{ id: 2, name: 'Search status' }],
      statusCategories: [{ id: 2, name: 'Search category' }],
      allPriorities: [{ id: 2, name: 'Search priority' }],
    });
    const { rerender } = render(Probe, { props: { getSearchState: searchState } });

    expect(screen.getByTestId('reference-statuses')).toHaveTextContent('Workspace status');
    expect(screen.getByTestId('reference-categories')).toHaveTextContent('Workspace category');
    expect(screen.getByTestId('reference-priorities')).toHaveTextContent('Workspace priority');

    workspaceDataStore.statuses = [];
    workspaceDataStore.statusCategories = [];
    workspaceDataStore.priorities = [];
    await rerender({ getSearchState: searchState });

    expect(screen.getByTestId('reference-statuses')).toHaveTextContent('Search status');
    expect(screen.getByTestId('reference-categories')).toHaveTextContent('Search category');
    expect(screen.getByTestId('reference-priorities')).toHaveTextContent('Search priority');
  });

  it('derives labels again when the workspace scope changes', async () => {
    workspaceDataStore.statuses = [{ id: 1, name: 'First scope' }];
    const { rerender } = render(Probe, { props: { getSearchState: () => ({}) } });

    expect(screen.getByTestId('reference-statuses')).toHaveTextContent('First scope');

    workspaceDataStore.statuses = [{ id: 2, name: 'Second scope' }];
    await rerender({ getSearchState: () => ({}) });

    expect(screen.getByTestId('reference-statuses')).toHaveTextContent('Second scope');
    expect(screen.getByTestId('reference-statuses')).not.toHaveTextContent('First scope');
  });
});
