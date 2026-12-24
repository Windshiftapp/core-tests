import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// WI-1932: the workspace dashboard is the second consumer of
// useDashboardCustomization. These tests cover the adapters it injects, which
// the composable's own unit tests cannot see.

const mocks = vi.hoisted(() => ({
  loadWorkspaceGradient: vi.fn(),
  snapshot: vi.fn(),
  collection: vi.fn(),
}));

vi.mock('../stores/workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: { getReferenceSnapshot: mocks.snapshot },
}));
vi.mock('../api/collections.js', () => ({
  collections: {
    get: mocks.collection,
    getAll: vi.fn().mockResolvedValue([{ id: 9, name: 'Release queue', workspace_id: 7 }]),
  },
}));

vi.mock('../stores/workspaceGradient.svelte.js', () => ({
  useGradientStyles: () => ({ glassTextStyle: '', glassSubtleTextStyle: '' }),
  loadWorkspaceGradient: mocks.loadWorkspaceGradient,
  hydrateWorkspaceGradientLayout: vi.fn(),
  workspaceGradientIndex: writable(null),
  applyToAllViews: writable(false),
  workspaceBackgroundImageUrl: writable(''),
}));

vi.mock('../api/workspaces.js', () => ({
  workspaces: {
    get: vi.fn().mockResolvedValue({ id: 7, name: 'Workspace', key: 'WS' }),
    getStats: vi.fn().mockResolvedValue({
      totalCollections: 0,
      itemsByStatusCategory: {},
      totalItems: 0,
    }),
    updateHomepageLayout: vi.fn().mockResolvedValue({}),
    getOverviewCharts: vi.fn(),
  },
}));

vi.mock('../api/workflows.js', () => ({
  statusCategories: { getAll: vi.fn().mockResolvedValue([]) },
  statuses: { getAll: vi.fn().mockResolvedValue([]) },
}));

vi.mock('../api/items.js', () => ({
  items: { getAll: vi.fn().mockResolvedValue({ items: [], total: 0 }) },
}));

vi.mock('../features/collections/collectionService.js', () => ({
  getCollection: vi.fn().mockResolvedValue(null),
}));

vi.mock('./WorkspaceCustomizationSidebar.svelte', () => ({
  default: function WorkspaceCustomizationSidebar() {},
}));

vi.mock('../widgets/WidgetWrapper.svelte', async () => ({
  default: (await import('./OverviewWidgetWrapperStub.svelte')).default,
}));
vi.mock('../widgets/CompletionChartWidget.svelte', async () => ({
  default: (await import('./OverviewChartStub.svelte')).default,
}));
vi.mock('../widgets/CreatedChartWidget.svelte', async () => ({
  default: (await import('./OverviewChartStub.svelte')).default,
}));

const { default: WorkspaceWelcome } = await import('./WorkspaceWelcome.svelte');
const { workspaces } = await import('../api/workspaces.js');
const { workspacePermissions } = await import('../stores/workspacePermissions.svelte.js');

const layout = () => ({
  sections: [
    { id: 's1', title: 'Alpha', subtitle: '', display_order: 0, widget_ids: [] },
    { id: 's2', title: 'Beta', subtitle: '', display_order: 1, widget_ids: [] },
  ],
  widgets: [],
  gradient: null,
  applyToAllViews: false,
  backgroundImageUrl: '',
});

beforeEach(() => {
  vi.clearAllMocks();
  workspacePermissions.permissions = new Map([[7, new Set(['workspace.admin'])]]);
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2030-01-09T23:30:00Z'));
  mocks.loadWorkspaceGradient.mockResolvedValue(layout());
  mocks.snapshot.mockImplementation(async (id) => ({
    workspace: { id, name: `Workspace ${id}` },
    status_categories: [],
  }));
  mocks.collection.mockResolvedValue({ id: 9, name: 'Collection', ql_query: '' });
  workspaces.getOverviewCharts.mockReset().mockResolvedValue({ buckets: [] });
});

afterEach(() => {
  workspacePermissions.clear();
  vi.useRealTimers();
});

function chartLayout(...types) {
  return {
    ...layout(),
    widgets: types.map((type, index) => ({
      id: `widget-${index}`,
      section_id: 's1',
      type,
      position: index,
      width: 1,
      config: {},
    })),
  };
}

describe('overview aggregate loading', () => {
  it('requests only created counts for seven UTC dates including today', async () => {
    mocks.loadWorkspaceGradient.mockResolvedValue(chartLayout('created-chart'));
    workspaces.getOverviewCharts.mockResolvedValue({
      buckets: [{ date: '2030-01-09', created: 1007 }],
    });
    render(WorkspaceWelcome, { workspaceId: 7, collectionId: 9 });
    expect(await screen.findByTestId('overview-chart-data')).toHaveTextContent(
      '[0,0,0,0,0,0,1007]'
    );
    expect(workspaces.getOverviewCharts).toHaveBeenCalledExactlyOnceWith(
      7,
      {
        from: '2030-01-03',
        to: '2030-01-09',
        collection_id: 9,
        series: 'created',
      },
      { signal: expect.any(AbortSignal) }
    );
    expect(workspaces.getStats).not.toHaveBeenCalled();
    expect(workspaces.get).not.toHaveBeenCalled();
  });

  it('shares one aggregate request for both charts and groups first completions into four weeks', async () => {
    mocks.loadWorkspaceGradient.mockResolvedValue(chartLayout('created-chart', 'completion-chart'));
    workspaces.getOverviewCharts.mockResolvedValue({
      buckets: [
        { date: '2029-12-16', completed: 3 },
        { date: '2030-01-05', completed: 2 },
        { date: '2030-01-06', completed: 1001, created: 4 },
      ],
    });
    render(WorkspaceWelcome, { workspaceId: 7 });
    await waitFor(() =>
      expect(screen.getByTestId('overview-widget-completion-chart')).toHaveTextContent(
        '[3,0,2,1001]'
      )
    );
    expect(screen.getByTestId('overview-widget-created-chart')).toHaveTextContent(
      '[0,0,0,4,0,0,0]'
    );
    expect(workspaces.getOverviewCharts).toHaveBeenCalledExactlyOnceWith(
      7,
      {
        from: '2029-12-16',
        to: '2030-01-09',
        series: 'created,completed',
      },
      { signal: expect.any(AbortSignal) }
    );
  });

  it('shows aggregate failure instead of zero counts and retries the requested dataset', async () => {
    mocks.loadWorkspaceGradient.mockResolvedValue(chartLayout('created-chart'));
    workspaces.getOverviewCharts.mockRejectedValueOnce(new Error('offline'));
    render(WorkspaceWelcome, { workspaceId: 7 });
    const error = await screen.findByTestId('workspace-chart-error');
    expect(screen.queryByTestId('overview-chart-data')).not.toBeInTheDocument();
    await fireEvent.click(error.querySelector('button'));
    expect(await screen.findByTestId('overview-chart-data')).toHaveTextContent('[0,0,0,0,0,0,0]');
    expect(workspaces.getOverviewCharts).toHaveBeenCalledTimes(2);
  });

  it.each(['success', 'failure'])(
    'aborts outgoing aggregate reads and ignores their late %s after A-B-A',
    async (outcome) => {
      mocks.loadWorkspaceGradient.mockResolvedValue(chartLayout('created-chart'));
      let finish;
      let fail;
      workspaces.getOverviewCharts.mockImplementationOnce(
        () =>
          new Promise((resolve, reject) => {
            finish = resolve;
            fail = reject;
          })
      );
      const { rerender } = render(WorkspaceWelcome, { workspaceId: 7 });
      await waitFor(() => expect(workspaces.getOverviewCharts).toHaveBeenCalledTimes(1));
      const signal = workspaces.getOverviewCharts.mock.calls[0][2].signal;
      await rerender({ workspaceId: 8 });
      await screen.findByTestId('overview-chart-data');
      await rerender({ workspaceId: 7 });
      await waitFor(() => expect(workspaces.getOverviewCharts).toHaveBeenCalledTimes(3));
      if (outcome === 'success') finish({ buckets: [{ date: '2030-01-09', created: 999 }] });
      else fail(new Error('Outgoing failed'));
      expect(signal.aborted).toBe(true);
      await waitFor(() =>
        expect(screen.getByTestId('overview-chart-data')).toHaveTextContent('[0,0,0,0,0,0,0]')
      );
      expect(screen.queryByTestId('workspace-chart-error')).not.toBeInTheDocument();
    }
  );

  it('does not broaden a denied collection to workspace charts', async () => {
    mocks.loadWorkspaceGradient.mockResolvedValue(chartLayout('created-chart'));
    mocks.collection.mockRejectedValueOnce(Object.assign(new Error('Not found'), { status: 404 }));
    render(WorkspaceWelcome, { workspaceId: 7, collectionId: 9 });
    expect(await screen.findByTestId('workspace-overview-error')).toBeVisible();
    expect(workspaces.getOverviewCharts).not.toHaveBeenCalled();
    expect(workspaces.getStats).not.toHaveBeenCalled();
  });
});

// Wait for the normal debounce; navigation tests flush it by unmounting.
async function waitForPersistedSave() {
  await waitFor(() => expect(workspaces.updateHomepageLayout).toHaveBeenCalled(), {
    timeout: 3000,
  });
  return workspaces.updateHomepageLayout.mock.calls.at(-1)[1];
}

describe('workspace overview permissions', () => {
  it('keeps sections and saved searches readable without layout controls for viewers', async () => {
    workspacePermissions.permissions = new Map([
      [7, new Set(['item.view'])],
      [8, new Set(['workspace.admin'])],
    ]);
    const dashboard = chartLayout('saved-search', 'saved-search');
    dashboard.widgets[0].config = { collectionId: 9 };
    mocks.loadWorkspaceGradient.mockResolvedValue(dashboard);
    const { unmount } = render(WorkspaceWelcome, { workspaceId: 7 });

    expect(await screen.findByText('Alpha')).toBeVisible();
    expect(screen.queryByTestId('workspace-dashboard-edit-toggle')).not.toBeInTheDocument();
    expect(screen.queryByTestId('workspace-dashboard-customize')).not.toBeInTheDocument();
    expect(await screen.findByText('Release queue')).toBeVisible();
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
    expect(screen.queryByTestId('saved-search-setup')).not.toBeInTheDocument();
    unmount();
    expect(workspaces.updateHomepageLayout).not.toHaveBeenCalled();
  });

  it('closes an active editor and drops pending saves when admin access is revoked', async () => {
    const { unmount } = render(WorkspaceWelcome, { workspaceId: 7 });
    await fireEvent.click(await screen.findByTestId('workspace-dashboard-edit-toggle'));
    expect(screen.getByTestId('workspace-dashboard-customize')).toBeVisible();
    await fireEvent.click(screen.getAllByTestId('workspace-section-edit')[0]);
    const input = screen.getByTestId('workspace-section-title-input');
    await fireEvent.input(input, { target: { value: 'Renamed' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    await fireEvent.click(screen.getAllByTestId('workspace-section-edit')[1]);
    expect(screen.getByTestId('workspace-section-title-input')).toBeVisible();

    workspacePermissions.permissions = new Map([[7, new Set(['item.view'])]]);
    await tick();
    expect(screen.queryByTestId('workspace-section-title-input')).not.toBeInTheDocument();
    expect(screen.queryByTestId('workspace-add-section')).not.toBeInTheDocument();
    expect(screen.queryByTestId('workspace-section-edit')).not.toBeInTheDocument();
    unmount();
    expect(workspaces.updateHomepageLayout).not.toHaveBeenCalled();
  });
});

describe('WorkspaceWelcome dashboard section editing', () => {
  it('does not download chart items when the layout contains no charts', async () => {
    const { items } = await import('../api/items.js');
    render(WorkspaceWelcome, { props: { workspaceId: 7 } });
    await screen.findByText('Alpha');
    expect(items.getAll).not.toHaveBeenCalled();
    expect(workspaces.getOverviewCharts).not.toHaveBeenCalled();
  });

  it('flushes a pending section rename to its outgoing workspace when unmounted', async () => {
    const { unmount } = render(WorkspaceWelcome, { props: { workspaceId: 7 } });
    await screen.findByText('Alpha');
    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));
    await fireEvent.click(screen.getAllByTestId('workspace-section-edit')[0]);
    const input = await screen.findByTestId('workspace-section-title-input');
    await fireEvent.input(input, { target: { value: 'Saved on leave' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.getByText('Saved on leave')).toBeInTheDocument();
    expect(workspaces.updateHomepageLayout).not.toHaveBeenCalled();

    unmount();

    expect(workspaces.updateHomepageLayout).toHaveBeenCalledExactlyOnceWith(7, {
      ...layout(),
      sections: [{ ...layout().sections[0], title: 'Saved on leave' }, layout().sections[1]],
    });
  });

  it('renames a section through the shared state machine and persists it', async () => {
    render(WorkspaceWelcome, { props: { workspaceId: 7 } });

    await waitFor(() => expect(screen.getByText('Alpha')).toBeInTheDocument());
    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));

    await fireEvent.click(screen.getAllByTestId('workspace-section-edit')[0]);

    const titleInput = await screen.findByTestId('workspace-section-title-input');
    await fireEvent.input(titleInput, { target: { value: 'Renamed' } });
    await fireEvent.keyDown(titleInput, { key: 'Enter' });

    await waitFor(() => expect(screen.getByText('Renamed')).toBeInTheDocument());
    expect(screen.queryByText('Alpha')).not.toBeInTheDocument();

    // The injected updateSection adapter must also persist the layout, not just
    // update the local sections array.
    const savedLayout = await waitForPersistedSave();
    expect(savedLayout.sections.find((section) => section.id === 's1').title).toBe('Renamed');
  });

  it('keeps a new section when the title is set and discards it when cleared', async () => {
    render(WorkspaceWelcome, { props: { workspaceId: 7 } });

    await waitFor(() => expect(screen.getByText('Alpha')).toBeInTheDocument());
    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));

    // A new section starts with a non-empty default title, so clearing it is
    // what makes leaving edit mode discard the section.
    await fireEvent.click(screen.getByTestId('workspace-add-section'));
    const clearedInput = await screen.findByTestId('workspace-section-title-input');
    await fireEvent.input(clearedInput, { target: { value: '   ' } });
    expect(screen.getAllByTestId('workspace-section')).toHaveLength(3);

    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));
    await waitFor(() => expect(screen.getAllByTestId('workspace-section')).toHaveLength(2));

    // A typed title keeps the section instead.
    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));
    await fireEvent.click(screen.getByTestId('workspace-add-section'));
    const titledInput = await screen.findByTestId('workspace-section-title-input');
    await fireEvent.input(titledInput, { target: { value: 'Kept' } });

    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));
    await waitFor(() => expect(screen.getByText('Kept')).toBeInTheDocument());
    expect(screen.getAllByTestId('workspace-section')).toHaveLength(3);

    const savedLayout = await waitForPersistedSave();
    expect(savedLayout.sections.some((section) => section.title === 'Kept')).toBe(true);
  });

  it('discards a new section on Escape', async () => {
    render(WorkspaceWelcome, { props: { workspaceId: 7 } });

    await waitFor(() => expect(screen.getByText('Alpha')).toBeInTheDocument());
    await fireEvent.click(screen.getByTestId('workspace-dashboard-edit-toggle'));
    await fireEvent.click(screen.getByTestId('workspace-add-section'));

    const titleInput = await screen.findByTestId('workspace-section-title-input');
    await fireEvent.keyDown(titleInput, { key: 'Escape' });

    await waitFor(() => expect(screen.getAllByTestId('workspace-section')).toHaveLength(2));
  });
});
