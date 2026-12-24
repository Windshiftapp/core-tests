import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/time.js', () => ({
  time: {
    projects: { getAll: vi.fn() },
    worklogs: { create: vi.fn(), update: vi.fn() },
    worklogDrafts: { get: vi.fn(), getAll: vi.fn(), delete: vi.fn() },
  },
}));

vi.mock('../api/items.js', () => ({
  items: { getAll: vi.fn() },
}));

vi.mock('../api/portal.js', () => ({
  customerOrganisations: { getAll: vi.fn() },
}));

vi.mock('./workspaces.svelte.js', () => ({
  workspacesStore: { load: vi.fn() },
}));

vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  return { currentRoute: writable({}), navigate: vi.fn() };
});

vi.mock('./toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  errorToast: vi.fn(),
  successToast: vi.fn(),
  infoToast: vi.fn(),
  warningToast: vi.fn(),
}));

vi.mock('./itemModalStore.svelte.js', () => ({
  itemModalStore: { isOpen: false, itemId: null, workspaceId: null },
}));

import { items } from '../api/items.js';
import { customerOrganisations } from '../api/portal.js';
import { time } from '../api/time.js';
import { currentRoute } from '../router.js';
import { itemModalStore } from './itemModalStore.svelte.js';
import { resolveTimerWorkspaceId, timeLogStore } from './timeLogStore.svelte.js';
import { workspacesStore } from './workspaces.svelte.js';

describe('timeLogStore identity reset', () => {
  beforeEach(() => {
    timeLogStore.reset();
    vi.clearAllMocks();
    time.projects.getAll.mockResolvedValue([]);
    time.worklogDrafts.getAll.mockResolvedValue([]);
    items.getAll.mockResolvedValue({ data: [] });
    customerOrganisations.getAll.mockResolvedValue([]);
    workspacesStore.load.mockResolvedValue([]);
  });

  it('does not reopen a draft when the identity resets during the fetch', async () => {
    let resolveDraft;
    time.worklogDrafts.get.mockReturnValue(
      new Promise((resolve) => {
        resolveDraft = resolve;
      })
    );

    const pending = timeLogStore.openDraft(7);
    // The shell resets (logout/login) while the GET is still in flight.
    timeLogStore.reset();
    resolveDraft({ id: 7, description: 'account A draft', version: 1 });
    await pending;

    expect(timeLogStore.show).toBe(false);
    expect(timeLogStore.editingDraft).toBeNull();
  });

  it('clears cached picker data and drafts on reset', async () => {
    time.projects.getAll.mockResolvedValue([{ id: 1, name: 'Project' }]);
    time.worklogDrafts.getAll.mockResolvedValue([{ id: 2 }]);
    await timeLogStore.ensurePickerData();
    await timeLogStore.refreshDrafts();
    expect(timeLogStore.projects).toHaveLength(1);
    expect(timeLogStore.draftCount).toBe(1);

    timeLogStore.reset();

    expect(timeLogStore.projects).toEqual([]);
    expect(timeLogStore.customers).toEqual([]);
    expect(timeLogStore.workItems).toEqual([]);
    expect(timeLogStore.workspaces).toEqual([]);
    expect(timeLogStore.draftCount).toBe(0);
    expect(timeLogStore.draftsLoaded).toBe(false);
  });

  it('retries a failed picker directory on the next open', async () => {
    time.projects.getAll.mockRejectedValueOnce(new Error('offline'));
    time.projects.getAll.mockResolvedValueOnce([{ id: 1, name: 'Project' }]);

    await timeLogStore.open();
    expect(timeLogStore.projects).toEqual([]);

    timeLogStore.close();
    await timeLogStore.open();

    expect(timeLogStore.projects).toEqual([{ id: 1, name: 'Project' }]);
  });
});

describe('timer workspace context', () => {
  beforeEach(() => {
    itemModalStore.isOpen = false;
    itemModalStore.workspaceId = null;
    itemModalStore.itemId = null;
    currentRoute.set({});
  });

  it.each([
    ['collection-board', '/collections/42/board', { id: '42' }, null],
    ['collection-list', '/collections/42/list', { id: '42' }, null],
    ['milestone-detail', '/milestones/42', { id: '42' }, null],
    ['mobile-item-detail', '/m/items/42', { id: '42' }, null],
    ['time', '/time', {}, null],
    ['404', '/workspaces/42/unknown', { id: '42' }, null],
    ['workspace-board', '/workspaces/42/board', { id: '42' }, 42],
    ['workspace-list', '/workspaces/42/collections/7/list', { id: '42', collectionId: '7' }, 42],
    ['workspace-settings', '/workspaces/42/settings', { id: '42' }, 42],
    ['test-case-detail', '/workspaces/42/tests/cases/7', { id: '42', testId: '7' }, 42],
    ['item-detail', '/workspaces/42/items/7', { id: '42', itemId: '7' }, 42],
    ['workspace-board', '/workspaces/42oops/board', { id: '42oops' }, null],
    ['workspace-board', '/workspaces/0/board', { id: '0' }, null],
  ])('%s route %s resolves only a workspace ID', (view, path, params, expected) => {
    currentRoute.set({ view, path, params });
    expect(resolveTimerWorkspaceId()).toBe(expected);
  });

  it('prefers the open item workspace over coincident route IDs', () => {
    currentRoute.set({
      view: 'collection-board',
      path: '/collections/42/board',
      params: { id: '42' },
    });
    Object.assign(itemModalStore, { isOpen: true, itemId: 7, workspaceId: 9 });
    expect(resolveTimerWorkspaceId()).toBe(9);
  });

  it('does not borrow the parent route workspace for an item with unresolved context', () => {
    currentRoute.set({
      view: 'workspace-board',
      path: '/workspaces/42/board',
      params: { id: '42' },
    });
    Object.assign(itemModalStore, { isOpen: true, itemId: 7, workspaceId: null });
    expect(resolveTimerWorkspaceId()).toBeNull();
  });
});
