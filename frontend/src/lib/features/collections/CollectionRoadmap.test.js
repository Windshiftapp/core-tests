import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const state = vi.hoisted(() => ({ getHierarchy: vi.fn(), getBoardConfiguration: vi.fn() }));
vi.mock('../../stores/auth.svelte.js', () => ({ authStore: { currentUser: { id: 5 } } }));
vi.mock('../../stores/collectionContext.js', async () => {
  const { collectionTreeStore } = await import('./collectionTreeStoreMock.svelte.js');
  collectionTreeStore.getBoardConfiguration = state.getBoardConfiguration;
  return {
    collectionStore: collectionTreeStore,
    scheduleCollectionReconciliation: vi.fn(),
    reloadCollection: vi.fn(),
    refreshCollectionItem: vi.fn(),
  };
});
vi.mock('../../api/items.js', () => ({
  items: {
    getHierarchy: state.getHierarchy,
    getLevelCounts: vi.fn().mockResolvedValue([]),
  },
}));
vi.mock('../../api/collections.js', () => ({
  collections: {
    getBoardConfiguration: vi.fn().mockResolvedValue({
      id: 1,
      roadmap_config: {
        start_field_id: 'start_date',
        end_field_id: 'end_date',
      },
    }),
  },
}));
vi.mock('../../api/configuration.js', () => ({
  linkTypes: { getAll: vi.fn().mockResolvedValue([]) },
  customFields: { getAll: vi.fn().mockResolvedValue([]) },
  screens: { get: vi.fn().mockResolvedValue({ fields: [] }) },
}));
vi.mock('../../stores/workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: {
    workspace: { id: 1, name: 'Fixture', key: 'FX' },
    statuses: [],
    itemTypes: [],
    priorities: [],
    iterations: [],
    projects: [],
    labels: [],
    users: [],
    initialize: vi.fn().mockResolvedValue(undefined),
    initializeGlobal: vi.fn().mockResolvedValue(undefined),
    customFieldDefinitions: [],
    screenConfig: vi.fn().mockResolvedValue({}),
    hydrateUsers: vi.fn(),
  },
}));
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { canEdit: () => true, canAdminWorkspace: () => true },
}));
vi.mock('../../stores/workspaceGradient.svelte.js', () => ({
  useGradientStyles: () => ({
    backgroundStyle: '',
    contextVars: '',
    glassStyle: () => '',
  }),
  loadWorkspaceGradient: vi.fn(),
}));
vi.mock('./SubFilterBar.svelte', () => import('./EmptyBacklogChild.svelte'));
vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
  i18n: { locale: 'en' },
}));

import { customFields, linkTypes, screens } from '../../api/configuration.js';
import { collections } from '../../api/collections.js';
import { virtualEnvironment } from '../../virtualization/virtualEnvironment.js';
import CollectionRoadmap from './CollectionRoadmap.svelte';
import { collectionTreeStore } from './collectionTreeStoreMock.svelte.js';

let environment;
const originalScrollTo = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollTo');
beforeEach(() => {
  vi.clearAllMocks();
  linkTypes.getAll.mockResolvedValue([]);
  state.getBoardConfiguration.mockResolvedValue({
    id: 1,
    roadmap_config: { start_field_id: 'start_date', end_field_id: 'end_date' },
  });
  environment = virtualEnvironment();
  Object.defineProperty(HTMLElement.prototype, 'scrollTo', {
    configurable: true,
    value: function ({ top }) {
      this.scrollTop = top;
    },
  });
  state.getHierarchy.mockResolvedValue([]);
});

it('renders saved date fields before settings catalogs (WI-2209)', async () => {
  collectionTreeStore.items = [
    {
      id: 1,
      title: 'Scheduled',
      start_date: '2026-08-10',
      end_date: '2026-08-20',
      frac_index: 'a',
    },
  ];
  let finish;
  linkTypes.getAll.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      })
  );
  render(CollectionRoadmap, { workspaceId: 1 });
  expect(await screen.findByTestId('roadmap-bar-1')).toHaveAttribute('data-end-date', '2026-08-20');
  expect(state.getBoardConfiguration).toHaveBeenCalledExactlyOnceWith(1, null);
  expect(collections.getBoardConfiguration).not.toHaveBeenCalled();
  expect(linkTypes.getAll).not.toHaveBeenCalled();
  expect(screens.get).not.toHaveBeenCalled();
  expect(customFields.getAll).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByTestId('roadmap-settings-button'));
  expect(await screen.findByTestId('roadmap-settings-loading')).toBeVisible();
  finish([]);
  await waitFor(() => expect(document.getElementById('roadmap-start-field')).not.toBeDisabled());
});

it('shows first-use settings errors and retries without hiding the timeline', async () => {
  linkTypes.getAll.mockRejectedValueOnce(new Error('offline'));
  render(CollectionRoadmap, { workspaceId: 1 });
  await screen.findByTestId('roadmap-view');
  await fireEvent.click(screen.getByTestId('roadmap-settings-button'));
  const error = await screen.findByTestId('roadmap-settings-error');
  expect(document.getElementById('roadmap-start-field')).toBeDisabled();
  await fireEvent.click(error.querySelector('button'));
  await waitFor(() => expect(document.getElementById('roadmap-start-field')).not.toBeDisabled());
  expect(linkTypes.getAll).toHaveBeenCalledTimes(2);
});

it('aborts old settings on a switch to a workspace-independent collection', async () => {
  collectionTreeStore.boardCollection = { id: 9, created_by: 5 };
  let finish;
  linkTypes.getAll.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      })
  );
  const { rerender } = render(CollectionRoadmap, { workspaceId: 1 });
  await screen.findByTestId('roadmap-view');
  await fireEvent.click(screen.getByTestId('roadmap-settings-button'));
  await screen.findByTestId('roadmap-settings-loading');
  const signal = linkTypes.getAll.mock.calls[0][1].signal;
  await rerender({ workspaceId: null, collectionId: 9 });
  await screen.findByTestId('roadmap-view');
  finish([{ id: 99, name: 'Outgoing' }]);
  expect(signal.aborted).toBe(true);
  await fireEvent.click(screen.getByTestId('roadmap-settings-button'));
  await waitFor(() => expect(document.getElementById('roadmap-start-field')).not.toBeDisabled());
  expect(linkTypes.getAll).toHaveBeenCalledTimes(2);
  expect(screen.queryByText('Outgoing')).not.toBeInTheDocument();
});
it('keeps shared date settings read-only for a non-owner workspace admin', async () => {
  collectionTreeStore.boardCollection = { id: 9, created_by: 6 };
  render(CollectionRoadmap, { workspaceId: 1, collectionId: 9 });
  await screen.findByTestId('roadmap-view');
  await fireEvent.click(screen.getByTestId('roadmap-settings-button'));
  await waitFor(() => expect(linkTypes.getAll).toHaveBeenCalled());
  await waitFor(() => expect(screen.queryByTestId('roadmap-settings-loading')).toBeNull());
  expect(document.getElementById('roadmap-start-field')).toBeDisabled();
});
afterEach(() => {
  collectionTreeStore.boardCollection = null;
  cleanup();
  environment.destroy();
  if (originalScrollTo) Object.defineProperty(HTMLElement.prototype, 'scrollTo', originalScrollTo);
  else delete HTMLElement.prototype.scrollTo;
  collectionTreeStore.items = [];
});

it('updates the scheduled body when an item snapshot changes without a reactive loop', async () => {
  collectionTreeStore.items = [
    {
      id: 1,
      workspace_id: 1,
      title: 'Scheduled',
      start_date: '2026-08-10',
      end_date: '2026-08-20',
      frac_index: 'a',
    },
  ];
  render(CollectionRoadmap, { workspaceId: 1 });
  await screen.findByTestId('roadmap-bar-1');
  await fireEvent.click(screen.getByTestId('roadmap-bar-1').parentElement);
  await screen.findByTestId('roadmap-item-preview-1');
  collectionTreeStore.items = [{ ...collectionTreeStore.items[0], end_date: '2026-08-18' }];
  await waitFor(() =>
    expect(screen.getByTestId('roadmap-bar-1')).toHaveAttribute('data-end-date', '2026-08-18')
  );
});
