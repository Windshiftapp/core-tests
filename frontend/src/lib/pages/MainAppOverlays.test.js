import { render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

vi.mock('../stores/aiStore.svelte.js', () => ({ aiStore: { chatAvailable: false } }));

vi.mock('../desktop/bridge.svelte.js', () => ({
  desktopBridge: { modal: null, close: vi.fn() },
}));

vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  return { currentRoute: writable({ path: '/', view: 'homepage', params: {}, query: {} }) };
});

// The host reads `$workspacesStore.personalWorkspace` and asks the store to
// load it on demand, so the mock needs both subscribe and the method.
vi.mock('../stores/workspaces.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  const store = writable({ personalWorkspace: null });
  store.loadPersonalWorkspace = vi.fn();
  return { workspacesStore: store };
});

// Replace the chrome around the modal so the assertions see only the host's
// surface choice.
vi.mock('../components/Button.svelte', async () => ({
  default: (await import('./__test-fixtures__/EmptyStub.svelte')).default,
}));
vi.mock('../components/ModalBackdrop.svelte', async () => ({
  default: (await import('./__test-fixtures__/ModalBackdropStub.svelte')).default,
}));
vi.mock('../components/Spinner.svelte', async () => ({
  default: (await import('./__test-fixtures__/EmptyStub.svelte')).default,
}));
vi.mock('../dialogs/GlobalConfirmDialog.svelte', async () => ({
  default: (await import('./__test-fixtures__/EmptyStub.svelte')).default,
}));
vi.mock('../features/notifications/ToastContainer.svelte', async () => ({
  default: (await import('./__test-fixtures__/EmptyStub.svelte')).default,
}));
vi.mock('../features/time/FloatingTimer.svelte', async () => ({
  default: (await import('./__test-fixtures__/EmptyStub.svelte')).default,
}));
vi.mock('../features/time/TimeLogHost.svelte', async () => ({
  default: (await import('./__test-fixtures__/EmptyStub.svelte')).default,
}));

vi.mock('../features/items/ItemDetail.svelte', async () => ({
  default: (await import('./__test-fixtures__/ItemDetailStub.svelte')).default,
}));
vi.mock('../features/personal/PersonalTaskDetail.svelte', async () => ({
  default: (await import('./__test-fixtures__/PersonalTaskDetailStub.svelte')).default,
}));

import { itemModalStore } from '../stores/itemModalStore.svelte.js';
import { workspacesStore } from '../stores/workspaces.svelte.js';
import MainAppOverlays from './MainAppOverlays.svelte';

const lazyComponents = {
  getComponent: () => null,
  isLoading: () => false,
  getError: () => null,
  load: vi.fn(),
  retry: vi.fn(),
};

function renderHost() {
  return render(MainAppOverlays, { props: { lazyComponents } });
}

beforeEach(() => {
  vi.clearAllMocks();
  itemModalStore.close();
  workspacesStore.set({ personalWorkspace: { id: 7 } });
  workspacesStore.loadPersonalWorkspace.mockImplementation(async () => {
    workspacesStore.set({ personalWorkspace: { id: 7 } });
    return { id: 7 };
  });
});

afterEach(() => {
  itemModalStore.close();
});

describe('MainAppOverlays item modal surface', () => {
  it('opens a personal-workspace item in the task modal', async () => {
    itemModalStore.open(42, 7);
    renderHost();

    await waitFor(() => expect(screen.getByTestId('personal-task-detail')).toBeInTheDocument());
    expect(screen.queryByTestId('item-detail')).not.toBeInTheDocument();
    expect(screen.getByTestId('personal-task-detail')).toHaveAttribute('data-item-id', '42');
  });

  it('opens a regular workspace item in the work-item modal', async () => {
    itemModalStore.open(42, 3);
    renderHost();

    await waitFor(() => expect(screen.getByTestId('item-detail')).toBeInTheDocument());
    expect(screen.queryByTestId('personal-task-detail')).not.toBeInTheDocument();
  });

  it('waits for the personal workspace before choosing a surface', async () => {
    workspacesStore.set({ personalWorkspace: null });
    let finishLoad;
    workspacesStore.loadPersonalWorkspace.mockReturnValue(
      new Promise((resolve) => {
        finishLoad = () => {
          workspacesStore.set({ personalWorkspace: { id: 7 } });
          resolve({ id: 7 });
        };
      })
    );

    itemModalStore.open(42, 7);
    renderHost();

    // An unclassified workspace must not render either detail surface.
    expect(screen.getByTestId('modal-backdrop')).toBeInTheDocument();
    expect(screen.queryByTestId('item-detail')).not.toBeInTheDocument();
    expect(screen.queryByTestId('personal-task-detail')).not.toBeInTheDocument();

    finishLoad();
    await waitFor(() => expect(screen.getByTestId('personal-task-detail')).toBeInTheDocument());
    expect(screen.queryByTestId('item-detail')).not.toBeInTheDocument();
  });

  it('falls back to the work-item modal when the personal workspace cannot load', async () => {
    workspacesStore.set({ personalWorkspace: null });
    workspacesStore.loadPersonalWorkspace.mockResolvedValue(null);

    itemModalStore.open(42, 3);
    renderHost();

    await waitFor(() => expect(screen.getByTestId('item-detail')).toBeInTheDocument());
    expect(screen.queryByTestId('personal-task-detail')).not.toBeInTheDocument();
  });
});
