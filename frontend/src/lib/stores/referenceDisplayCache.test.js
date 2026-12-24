import { beforeEach, describe, expect, test, vi } from 'vitest';
import { derived, get } from 'svelte/internal/client';

vi.mock('../api/users.js', () => ({
  getUsers: vi.fn(),
}))

vi.mock('../api/assets.js', () => ({
  assets: { getSummaries: vi.fn() },
}));

vi.mock('../api/configuration.js', () => ({
  itemTypes: { getAll: vi.fn() },
  priorities: { getAll: vi.fn() },
  screens: { getAll: vi.fn() },
}));

import { getUsers } from '../api/users.js';
import { assets } from '../api/assets.js';
import { itemTypes } from '../api/configuration.js';
import { referenceDisplayCache } from './referenceDisplayCache.svelte.js';

beforeEach(() => {
  referenceDisplayCache.reset();
  vi.clearAllMocks();
});

describe('reference display cache', () => {
  test('expired group labels can be read in a derived and rehydrated without mutating during render', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    try {
      assets.getSummaries.mockResolvedValueOnce([{ id: 8, title: 'Bearing' }])
        .mockResolvedValueOnce([{ id: 8, title: 'New bearing' }]);
      await referenceDisplayCache.loadAssets([8]);
      vi.advanceTimersByTime(300001);
      const title = derived(() => referenceDisplayCache.getAsset(8)?.title);
      expect(get(title)).toBeUndefined();
      await referenceDisplayCache.loadAssets([8]);
      expect(get(title)).toBe('New bearing');
    } finally {
      vi.useRealTimers();
    }
  });

  test('single-flights the full user list across renderers', async () => {
    getUsers.mockResolvedValue([{ id: 1, first_name: 'Ada' }]);

    await Promise.all([
      referenceDisplayCache.loadUsers(),
      referenceDisplayCache.loadUsers(),
      referenceDisplayCache.loadUsers(),
    ]);

    expect(getUsers).toHaveBeenCalledTimes(1);
    expect(referenceDisplayCache.users).toHaveLength(1);
  });

  test('coalesces cell lookups into one unique-ID batch and caches misses', async () => {
    assets.getSummaries.mockResolvedValue([
      { id: 1, set_id: 4, title: 'Laptop' },
      { id: 2, set_id: 4, title: 'Monitor' },
    ]);

    await Promise.all([
      referenceDisplayCache.loadAssets([1, 2]),
      referenceDisplayCache.loadAssets([2, 3]),
      referenceDisplayCache.loadAssets([1]),
    ]);

    expect(assets.getSummaries).toHaveBeenCalledTimes(1);
    expect(assets.getSummaries).toHaveBeenCalledWith([1, 2, 3], expect.anything());
    expect(referenceDisplayCache.getAsset(1)?.title).toBe('Laptop');
    expect(referenceDisplayCache.getAsset(3)).toBeNull();

    await referenceDisplayCache.loadAssets([1, 2, 3]);
    expect(assets.getSummaries).toHaveBeenCalledTimes(1);
  });

  test('drops work cancelled before the coalesced request starts', async () => {
    const controller = new AbortController();
    const load = referenceDisplayCache.loadAssets([9], { signal: controller.signal });
    controller.abort();
    await load;

    expect(assets.getSummaries).not.toHaveBeenCalled();
  });

  test('does not restore previous account references after reset', async () => {
    let resolveOldUsers;
    getUsers.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveOldUsers = resolve;
      })
    );

    const oldLoad = referenceDisplayCache.loadUsers();
    referenceDisplayCache.reset();
    resolveOldUsers([{ id: 4, first_name: 'Previous account' }]);
    await oldLoad;

    expect(referenceDisplayCache.users).toEqual([]);
  });

  test('drops a catalog prefetch cancelled by the document unloading', async () => {
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {});
    const load = Promise.withResolvers();
    itemTypes.getAll.mockReturnValueOnce(load.promise);
    try {
      referenceDisplayCache.enableCatalogs();
      referenceDisplayCache.getItemType(1);
      await vi.waitFor(() => expect(itemTypes.getAll).toHaveBeenCalledTimes(1));
      const [, { signal }] = itemTypes.getAll.mock.lastCall;
      expect(signal.aborted).toBe(false);
      window.dispatchEvent(new Event('pagehide'));
      expect(signal.aborted).toBe(true);
      load.reject(new TypeError('Failed to fetch'));
      await expect(load.promise).rejects.toThrow('Failed to fetch');
      expect(errors).not.toHaveBeenCalled();
    } finally {
      referenceDisplayCache.disableCatalogs();
      errors.mockRestore();
    }
  });
});
