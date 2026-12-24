import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  workspacesGetPage: vi.fn(),
  workspacesGet: vi.fn(),
  projectsGetAll: vi.fn(),
  customersGetAll: vi.fn(),
  itemsGetAll: vi.fn(),
}));

vi.mock('../api/workspaces.js', () => ({
  workspaces: {
    getPage: mocks.workspacesGetPage,
    get: mocks.workspacesGet,
  },
}));

vi.mock('../api/time.js', () => ({
  time: {
    projects: { getAll: mocks.projectsGetAll },
    worklogs: { create: vi.fn(), update: vi.fn() },
    worklogDrafts: { get: vi.fn(), getAll: vi.fn(), delete: vi.fn() },
  },
}));

vi.mock('../api/items.js', () => ({
  items: { getAll: mocks.itemsGetAll },
}));

vi.mock('../api/portal.js', () => ({
  customerOrganisations: { getAll: mocks.customersGetAll },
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

import { timeLogStore } from './timeLogStore.svelte.js';
import { workspacesStore } from './workspaces.svelte.js';

// The picker loader delegates the workspace directory to the real
// workspacesStore, so a failed directory must be retryable where the cache is
// owned, not only where the picker wraps it.
describe('timeLogStore workspace directory integration', () => {
  beforeEach(() => {
    timeLogStore.reset();
    workspacesStore.clear();
    vi.clearAllMocks();
    mocks.projectsGetAll.mockResolvedValue([]);
    mocks.customersGetAll.mockResolvedValue([]);
    mocks.itemsGetAll.mockResolvedValue({ data: [] });
  });

  it('retries the workspace directory on the next open after a failed load', async () => {
    mocks.workspacesGetPage.mockRejectedValueOnce(new Error('500'));
    mocks.workspacesGetPage.mockResolvedValueOnce({
      data: [{ id: 3, name: 'Recovered' }],
      pagination: { total: 1 },
    });

    await timeLogStore.open();
    expect(timeLogStore.workspaces).toEqual([]);

    timeLogStore.close();
    await timeLogStore.open();

    expect(mocks.workspacesGetPage).toHaveBeenCalledTimes(2);
    expect(timeLogStore.workspaces).toEqual([{ id: 3, name: 'Recovered' }]);
  });
});
