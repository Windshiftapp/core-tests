import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';
import { afterEach, describe, expect, test, vi } from 'vitest';

const reload = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));
const canCreate = vi.hoisted(() => vi.fn(() => false));
const canCreateAnywhere = vi.hoisted(() => vi.fn(() => false));
const createWorkspace = vi.hoisted(() => vi.fn());

vi.mock('../api/workspaces.js', () => ({
  workspaces: {
        create: createWorkspace,
        getTemplates: vi.fn().mockResolvedValue([]),
      },
}))

vi.mock('../api/items.js', () => ({
  items: {},
}))

vi.mock('../api/collections.js', () => ({
  collections: {},
  collectionCategories: { getAll: vi.fn().mockResolvedValue([]) },
}))

vi.mock('../api/planning.js', () => ({
  milestones: {},
  milestoneCategories: { getAll: vi.fn().mockResolvedValue([]) },
}))

vi.mock('../api/packs.js', () => ({
  packs: { list: vi.fn().mockResolvedValue([]) },
}))

vi.mock('../api/misc.js', () => ({
  attachments: {},
}));

vi.mock('../router.js', () => ({
  navigate: vi.fn(),
  currentRoute: writable({ view: 'workspaces', params: {} }),
}));

vi.mock('../stores/workspaces.svelte.js', () => ({
  workspacesStore: Object.assign(writable({ loaded: true, regularWorkspaces: [] }), {
      add: vi.fn(),
      load: vi.fn(),
    }),
}))

vi.mock('../stores/navigationConfig.svelte.js', () => ({
  shouldNavigateAfterCreate: vi.fn(() => false),
}))

vi.mock('../stores/workItemFormStore.svelte.js', async () => {
  // Keep the real store for rendering the form's configured fields, but
  // drive the create flow from the form data this test controls.
  const { workItemFormStore } = await vi.importActual(
    '../stores/workItemFormStore.svelte.js'
  );
  workItemFormStore.formData = { name: '', description: '', workspace_id: null };
  workItemFormStore.init = vi.fn();
  workItemFormStore.resetForm = vi.fn();
  workItemFormStore.validate = vi.fn(() => false);
  return { workItemFormStore };
});

vi.mock('../stores/permissions.svelte.js', () => ({
  permissionStore: writable({ userPermissionKeys: new Set(['workspace.create']) }),
  isSystemAdmin: writable(false),
}))

vi.mock('../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { reload, canCreate, canCreateAnywhere, canEdit: vi.fn(() => false) },
}));

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

vi.mock('../stores/toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  errorToast: vi.fn(),
}));

vi.mock('../utils/createdItemToast.js', () => ({
  showCreatedItemToast: vi.fn(),
}));

import CreateModal from './CreateModal.svelte';
import { workspacesStore } from '../stores/workspaces.svelte.js';
import { tick } from 'svelte';
import { workspaces } from '../api/workspaces.js';
import { items } from '../api/items.js';
import { collections } from '../api/collections.js';
import { milestones } from '../api/planning.js';
import { attachments } from '../api/misc.js';





afterEach(() => {
  document.body.innerHTML = '';
  canCreate.mockReturnValue(false);
  canCreateAnywhere.mockReturnValue(false);
  workspacesStore.set({ loaded: true, regularWorkspaces: [] });
  vi.clearAllMocks();
});

describe('CreateModal workspace creation', () => {
  test('omits the work-item form when no regular workspace grants item.create', async () => {
    canCreate.mockReturnValue(false);
    workspacesStore.set({
      loaded: true,
      regularWorkspaces: [{ id: 1, name: 'Read only', key: 'RO' }],
    });

    render(CreateModal, { props: { isOpen: true } });
    await tick();

    const originalScrollIntoView = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = vi.fn();
    try {
      await fireEvent.click(screen.getByTestId('create-type-chip'));
      expect(screen.queryByTestId('create-workspace-chip')).not.toBeInTheDocument();
      expect(
        screen.getAllByTestId('create-type-chip-option').map((option) => option.textContent)
      ).not.toContain('createModal.workItem');
    } finally {
      Element.prototype.scrollIntoView = originalScrollIntoView;
    }
  });

  test('offers the work-item form when create permission is beyond the cached workspace page', async () => {
    canCreateAnywhere.mockReturnValue(true);
    workspacesStore.set({ loaded: true, regularWorkspaces: [] });

    render(CreateModal, { props: { isOpen: true } });
    await tick();

    expect(screen.getByTestId('create-workspace-chip')).toBeInTheDocument();
  });

  test('does not fall back to another entity when a locked work-item type is not allowed', async () => {
    canCreate.mockReturnValue(false);
    canCreateAnywhere.mockReturnValue(false);
    workspacesStore.set({
      loaded: true,
      regularWorkspaces: [{ id: 1, name: 'Read only', key: 'RO' }],
    });

    render(CreateModal, { props: { isOpen: true, lockedType: 'work-item' } });
    await tick();

    expect(screen.queryByTestId('create-workspace-chip')).not.toBeInTheDocument();
    expect(screen.queryByTestId('collection-create-name')).not.toBeInTheDocument();
    expect(document.querySelector('#workspace-name')).toBeNull();
    expect(document.querySelector('input[placeholder="createModal.milestoneName"]')).toBeNull();
    expect(document.querySelector('#create-modal-submit')).toBeDisabled();
  });

  test('directory errors do not trigger another load while open', async () => {
    workspacesStore.set({ loaded: false, regularWorkspaces: [] });
    try {
      render(CreateModal, { props: { isOpen: true, initialType: 'workspace' } });
      await tick();
      workspacesStore.update(state => ({ ...state, loadError: true }));
      await tick();
      expect(workspacesStore.load).toHaveBeenCalledTimes(1);
    } finally {
      workspacesStore.set({ loaded: true, regularWorkspaces: [] });
    }
  });

  test('refreshes workspace permissions after creating a workspace', async () => {
    createWorkspace.mockResolvedValue({ id: 3, name: 'Platform', key: 'PLAT' });

    render(CreateModal, {
      props: { isOpen: true, initialType: 'workspace', skipNavigate: true },
    });

    fireEvent.input(document.querySelector('#workspace-name'), {
      target: { value: 'Platform' },
    });
    fireEvent.input(document.querySelector('#workspace-key'), {
      target: { value: 'PLAT' },
    });

    fireEvent.click(document.querySelector('#create-modal-submit'));

    await waitFor(() => {
      expect(createWorkspace).toHaveBeenCalledTimes(1);
    });
    await waitFor(() => {
      expect(reload).toHaveBeenCalledTimes(1);
    });
  });

  test('omits icon and color so the server defaults apply, and submits the restrict flag', async () => {
    createWorkspace.mockResolvedValue({ id: 4, name: 'Private', key: 'PRIV' });

    render(CreateModal, {
      props: { isOpen: true, initialType: 'workspace', skipNavigate: true },
    });

    fireEvent.input(document.querySelector('#workspace-name'), {
      target: { value: 'Private' },
    });
    fireEvent.input(document.querySelector('#workspace-key'), {
      target: { value: 'PRIV' },
    });
    await fireEvent.click(
      screen.getByTestId('workspace-restrict-checkbox').querySelector('input')
    );
    fireEvent.click(document.querySelector('#create-modal-submit'));

    await waitFor(() => {
      expect(createWorkspace).toHaveBeenCalledTimes(1);
    });
    const payload = createWorkspace.mock.calls[0][0];
    expect(payload.icon).toBeUndefined();
    expect(payload.color).toBeUndefined();
    expect(payload.restricted_to_creator).toBe(true);
  });
});
