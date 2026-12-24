import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  return { currentRoute: writable({}), navigate: vi.fn() };
});
vi.mock('../stores/timerStore.svelte.js', () => ({
  timerStore: { activeTimer: null, canStart: true, start: vi.fn() },
}));
vi.mock('../stores/itemModalStore.svelte.js', () => ({
  itemModalStore: { isOpen: false },
}));
vi.mock('../api/time.js', () => ({ time: { projects: { getAll: vi.fn(async () => []) } } }));
vi.mock('../api/items.js', () => ({ items: { getAll: vi.fn(async () => ({ data: [] })) } }));
vi.mock('../api/portal.js', () => ({ customerOrganisations: { getAll: vi.fn(async () => []) } }));
vi.mock('../stores/workspaces.svelte.js', () => ({
  workspacesStore: { load: vi.fn(async () => [{ id: 42 }]) },
}));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../stores/toasts.svelte.js', () => ({
  errorToast: vi.fn(),
  infoToast: vi.fn(),
  warningToast: vi.fn(),
  surfaceError: vi.fn(),
}));
vi.mock('../stores/ui.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  return { uiStore: writable({ navExpanded: true }) };
});

import { currentRoute } from '../router.js';
import { timeLogStore } from '../stores/timeLogStore.svelte.js';
import { timerStore } from '../stores/timerStore.svelte.js';
import { errorToast } from '../stores/toasts.svelte.js';
import TimeNavMenu from './TimeNavMenu.svelte';

beforeEach(() => {
  vi.clearAllMocks();
  timeLogStore.reset();
  timerStore.start.mockResolvedValue({ id: 1 });
});
afterEach(() => {
  cleanup();
  document.body.innerHTML = '';
});

function renderMenu() {
  render(TimeNavMenu, { props: { activeSurface: 'time' } });
}

const workspaceRoute = {
  view: 'workspace-board',
  path: '/workspaces/42/board',
  params: { id: '42' },
};

const workspaceTimer = {
  workspace_id: 42,
  project_id: null,
  item_id: null,
  description: '',
};

test('hides start timer and leaves the shortcut inert outside a workspace', async () => {
  currentRoute.set({
    view: 'collection-board',
    path: '/collections/42/board',
    params: { id: '42' },
  });
  // A coincident accessible workspace must not leak into the collection scope.
  await timeLogStore.ensurePickerData();
  renderMenu();

  expect(screen.queryByTestId('time-menu-start-timer')).toBeNull();
  await fireEvent.keyDown(document.body, { key: 't' });
  expect(errorToast).not.toHaveBeenCalled();
  expect(timerStore.start).not.toHaveBeenCalled();
});

test('starts a workspace timer from the menu item', async () => {
  currentRoute.set(workspaceRoute);
  renderMenu();

  await fireEvent.click(screen.getByTestId('time-menu-start-timer'));

  await waitFor(() => expect(timerStore.start).toHaveBeenCalledExactlyOnceWith(workspaceTimer));
});

test('starts a workspace timer from the shortcut', async () => {
  currentRoute.set(workspaceRoute);
  renderMenu();

  await fireEvent.keyDown(document.body, { key: 't' });

  await waitFor(() => expect(timerStore.start).toHaveBeenCalledExactlyOnceWith(workspaceTimer));
});

test('surfaces a start denial without another attempt', async () => {
  currentRoute.set(workspaceRoute);
  timerStore.start.mockRejectedValue(new Error('Forbidden'));
  renderMenu();

  await fireEvent.click(screen.getByTestId('time-menu-start-timer'));

  await waitFor(() =>
    expect(errorToast).toHaveBeenCalledWith('items.failedToStartTimer', 'Forbidden')
  );
  expect(timerStore.start).toHaveBeenCalledExactlyOnceWith(workspaceTimer);
});
