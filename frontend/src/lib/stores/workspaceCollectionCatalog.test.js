import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/core.js', () => ({
  fetchAllV2Pages: vi.fn(),
  fetchAPIV2: vi.fn(),
  fetchV2Data: vi.fn(),
}));
const { fetchAllV2Pages, fetchV2Data } = await import('../api/core.js');
const { collections } = await import('../api/collections.js');
const { workspaceCollectionCatalog: catalog } = await import(
  './workspaceCollectionCatalog.svelte.js'
);

describe('workspace navigation catalog', () => {
  beforeEach(() => {
    catalog.reset();
    vi.resetAllMocks();
  });
  afterEach(() => catalog.reset());

  it('shares a complete workspace-filtered read without changing the global directory API', async () => {
    const rows = Array.from({ length: 205 }, (_, id) => ({ id, workspace_id: 4 }));
    fetchAllV2Pages.mockResolvedValue(rows);
    const [first, second] = await Promise.all([catalog.load(4), catalog.load('4')]);
    expect(first).toEqual(rows);
    expect(second).toBe(first);
    expect(await catalog.load(4)).toBe(first);
    expect(fetchAllV2Pages).toHaveBeenCalledExactlyOnceWith('/collections?workspace_id=4', {
      signal: expect.any(AbortSignal),
    });
    await collections.getAll();
    expect(fetchAllV2Pages.mock.lastCall).toEqual(['/collections', {}]);
  });

  it.each(['create', 'update', 'delete', 'updatePublicSharing'])(
    'invalidates settled reads after successful %s',
    async (operation) => {
      fetchAllV2Pages.mockResolvedValueOnce([{ id: 9 }]).mockResolvedValueOnce([{ id: 10 }]);
      await catalog.load(4);
      fetchV2Data.mockResolvedValue({ id: 10 });
      await collections[operation](9, { name: 'Changed' });
      expect(await catalog.load(4)).toEqual([{ id: 10 }]);
      expect(fetchAllV2Pages).toHaveBeenCalledTimes(2);
    }
  );

  it('invalidates a pending read after a write but preserves a catalog after a failed write', async () => {
    let finish;
    fetchAllV2Pages.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const pending = catalog.load(4);
    fetchV2Data.mockResolvedValue({ id: 9 });
    await collections.update(9, { name: 'Renamed' });
    fetchAllV2Pages.mockResolvedValueOnce([{ id: 9, name: 'Renamed' }]);
    const fresh = await catalog.load(4);
    finish([{ id: 9, name: 'Old' }]);
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
    fetchV2Data.mockRejectedValueOnce(Object.assign(new Error('denied'), { status: 403 }));
    await expect(collections.delete(9)).rejects.toMatchObject({ status: 403 });
    expect(await catalog.load(4)).toBe(fresh);
    expect(fetchAllV2Pages).toHaveBeenCalledTimes(2);
  });

  it('does not cache denied reads or allow an old A response to repopulate new A', async () => {
    let finish;
    fetchAllV2Pages.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const old = catalog.load(4);
    const signal = fetchAllV2Pages.mock.calls[0][1].signal;
    catalog.reset();
    fetchAllV2Pages.mockResolvedValueOnce([{ id: 20 }]);
    await catalog.load(5);
    catalog.reset();
    fetchAllV2Pages.mockRejectedValueOnce(Object.assign(new Error('denied'), { status: 404 }));
    await expect(catalog.load(4)).rejects.toMatchObject({ status: 404 });
    finish([{ id: 9 }]);
    await expect(old).rejects.toMatchObject({ name: 'AbortError' });
    expect(signal.aborted).toBe(true);
    fetchAllV2Pages.mockResolvedValueOnce([{ id: 30 }]);
    expect(await catalog.load(4)).toEqual([{ id: 30 }]);
  });
});
