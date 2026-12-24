import { render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { SvelteMap } from 'svelte/reactivity';
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../services/authenticatedShellUI.js', () => ({
  hydrateCurrentWorkspaceFromSharedData: vi.fn().mockResolvedValue(true),
}));
vi.mock('../stores/workspaceGradient.svelte.js', () => ({
  clearWorkspaceGradient: vi.fn(),
  loadWorkspaceGradient: vi.fn().mockResolvedValue({}),
}));
vi.mock('../stores/workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: { initializeGlobal: vi.fn(), reset: vi.fn() },
}));
vi.mock('../stores/workspaces.svelte.js', () => ({
  currentWorkspace: { clear: vi.fn() },
  workspacesStore: { loadPersonalWorkspace: vi.fn() },
}));
vi.mock('../stores/collectionContext.svelte.js', () => ({
  collectionStore: { load: vi.fn() },
}));
vi.mock('../stores/scopedNavigation.js', async () => {
  const { workspaceDataStore } = await import('../stores/workspaceDataStore.svelte.js');
  const { clearWorkspaceGradient } = await import('../stores/workspaceGradient.svelte.js');
  return {
    resetScopedNavigation: vi.fn(() => {
      workspaceDataStore.reset();
      clearWorkspaceGradient();
    }),
  };
});

import { hydrateCurrentWorkspaceFromSharedData } from '../services/authenticatedShellUI.js';
import { workspaceDataStore } from '../stores/workspaceDataStore.svelte.js';
import { clearWorkspaceGradient } from '../stores/workspaceGradient.svelte.js';
import { workspacesStore } from '../stores/workspaces.svelte.js';
import Harness from './__test-fixtures__/WorkspaceRouteContextHarness.svelte';

const workspaceRoute = (view, id = '12') => ({
  view: `workspace-${view}`,
  path: `/workspaces/${id}/${view}`,
  params: { id },
});
const globalRoute = (view) => ({
  view: `collection-${view}`,
  path: `/collections/8/${view}`,
  params: { id: '8' },
});

beforeEach(() => vi.clearAllMocks());

describe('workspace route context ownership', () => {
  it('resets before bootstrap and does not mount destination content until bootstrap settles', async () => {
    let finish;
    hydrateCurrentWorkspaceFromSharedData.mockImplementationOnce(() => {
      expect(workspaceDataStore.reset).toHaveBeenCalledTimes(1);
      return new Promise((resolve) => {
        finish = resolve;
      });
    });
    render(Harness, { route: workspaceRoute('iterations', '7') });
    await waitFor(() => expect(hydrateCurrentWorkspaceFromSharedData).toHaveBeenCalledTimes(1));
    expect(screen.queryByTestId('mounted-workspace')).not.toBeInTheDocument();
    finish(true);
    await waitFor(() => expect(screen.getByTestId('mounted-workspace')).toHaveTextContent('7'));
  });

  it('resets and freshly hydrates every same-workspace view switch', async () => {
    const { rerender } = render(Harness, { route: workspaceRoute('board') });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: workspaceRoute('tree', 12) });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: workspaceRoute('list') });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: workspaceRoute('board') });
    await screen.findByTestId('mounted-workspace');

    expect(screen.getByTestId('route-context-path')).toHaveTextContent('/workspaces/12/board');
    expect(hydrateCurrentWorkspaceFromSharedData).toHaveBeenCalledTimes(4);
    expect(hydrateCurrentWorkspaceFromSharedData).toHaveBeenCalledWith('12');
    expect(workspaceDataStore.reset).toHaveBeenCalledTimes(4);
  });

  it('keeps wiki navigation mounted when selecting a page in the same workspace', async () => {
    const route = workspaceRoute('pages');
    const { rerender } = render(Harness, { route });
    const mounted = await screen.findByTestId('mounted-workspace');

    await rerender({
      route: { ...route, path: `${route.path}/5`, params: { ...route.params, pageId: '5' } },
    });
    await screen.findByTestId('mounted-workspace');

    expect(screen.getByTestId('route-context-path')).toHaveTextContent('/workspaces/12/pages/5');
    expect(screen.getByTestId('mounted-workspace')).toBe(mounted);
    expect(hydrateCurrentWorkspaceFromSharedData).toHaveBeenCalledTimes(1);
    expect(workspaceDataStore.reset).toHaveBeenCalledTimes(1);
  });

  it('resets global context and appearance on every collection view', async () => {
    const { rerender } = render(Harness, { route: globalRoute('board') });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: globalRoute('tree') });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: globalRoute('list') });
    await screen.findByTestId('mounted-workspace');

    expect(workspaceDataStore.initializeGlobal).toHaveBeenCalledTimes(3);
    expect(clearWorkspaceGradient).toHaveBeenCalledTimes(3);
    expect(hydrateCurrentWorkspaceFromSharedData).not.toHaveBeenCalled();
  });

  it('does not subscribe route setup to reactive reads inside workspace initialization', async () => {
    const snapshot = new SvelteMap([['revision', 1]]);
    hydrateCurrentWorkspaceFromSharedData.mockImplementationOnce(() => {
      snapshot.get('revision');
      return Promise.resolve(true);
    });
    render(Harness, { route: workspaceRoute('board') });
    await screen.findByTestId('mounted-workspace');
    snapshot.set('revision', 2);
    await tick();

    expect(hydrateCurrentWorkspaceFromSharedData).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('route-context-path')).toHaveTextContent('/workspaces/12/board');
  });

  it('invalidates pending appearance ownership when the shell unmounts', () => {
    const { unmount } = render(Harness, { route: workspaceRoute('board') });
    const clearsBeforeUnmount = clearWorkspaceGradient.mock.calls.length;
    unmount();

    expect(clearWorkspaceGradient).toHaveBeenCalledTimes(clearsBeforeUnmount + 1);
  });

  it('hydrates a different workspace and resets data when leaving workspace surfaces', async () => {
    const { rerender } = render(Harness, { route: workspaceRoute('board') });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: workspaceRoute('list', '13') });
    await screen.findByTestId('mounted-workspace');
    expect(hydrateCurrentWorkspaceFromSharedData.mock.calls).toEqual([['12'], ['13']]);

    await rerender({ route: { view: 'homepage', path: '/', params: {} } });
    await screen.findByTestId('mounted-workspace');
    expect(workspaceDataStore.reset).toHaveBeenCalledTimes(3);
    expect(screen.getByTestId('route-context-path')).toHaveTextContent('/');
  });

  it('loads a pending personal workspace once and hydrates when its ID resolves', async () => {
    const { rerender } = render(Harness, {
      route: { view: 'workspace-board', path: '/personal/board', params: {} },
    });
    await screen.findByTestId('mounted-workspace');
    await rerender({ route: { view: 'workspace-list', path: '/personal/list', params: {} } });
    await screen.findByTestId('mounted-workspace');
    expect(workspacesStore.loadPersonalWorkspace).toHaveBeenCalledTimes(2);

    await rerender({
      route: { view: 'workspace-list', path: '/personal/list', params: {} },
      personalWorkspaceId: 42,
    });
    await waitFor(() => expect(screen.getByTestId('mounted-workspace')).toHaveTextContent('42'));
    expect(hydrateCurrentWorkspaceFromSharedData).toHaveBeenCalledWith(42);
  });

  it('remounts a mount-only tool on A-B-A and does not remount for a query change', async () => {
    const { rerender } = render(Harness, { route: workspaceRoute('iterations', '1') });
    await waitFor(() => expect(screen.getByTestId('mounted-workspace')).toHaveTextContent('1'));
    await rerender({ route: workspaceRoute('iterations', '2') });
    await waitFor(() => expect(screen.getByTestId('mounted-workspace')).toHaveTextContent('2'));
    await rerender({ route: workspaceRoute('iterations', '1') });
    await waitFor(() => expect(screen.getByTestId('mounted-workspace')).toHaveTextContent('1'));
    await rerender({ route: { ...workspaceRoute('iterations', '1'), query: { search: 'test' } } });
    expect(hydrateCurrentWorkspaceFromSharedData.mock.calls).toEqual([['1'], ['2'], ['1']]);
  });
});
