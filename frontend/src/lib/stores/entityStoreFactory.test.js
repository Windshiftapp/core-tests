import { get } from 'svelte/store';
import { describe, expect, it, vi } from 'vitest';
import { createEntityStore } from './entityStoreFactory.js';

describe('entity store navigation reset', () => {
  it.each(['success', 'failure'])('ignores a stale list %s after reset', async (outcome) => {
    let finish;
    let fail;
    const getAll = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise((resolve, reject) => {
            finish = resolve;
            fail = reject;
          })
      )
      .mockResolvedValueOnce([{ id: 2, name: 'Destination' }]);
    const store = createEntityStore({ getAll }, 'milestone');
    const old = store.init();
    store.reset();
    await store.init();
    if (outcome === 'success') finish([{ id: 1, name: 'Outgoing' }]);
    else fail(new Error('Outgoing failed'));
    await old;
    expect(get(store)).toEqual([{ id: 2, name: 'Destination' }]);
  });

  it('finishes a captured write without adding its result to the destination list', async () => {
    let finish;
    const create = vi.fn(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const store = createEntityStore({ create }, 'milestone', { exposeSet: true });
    const pending = store.add({ name: 'Outgoing', workspace_id: 1 });
    store.reset();
    store.set([{ id: 2, name: 'Destination' }]);
    finish({ id: 1, name: 'Outgoing' });
    expect(await pending).toEqual({ id: 1, name: 'Outgoing' });
    expect(create).toHaveBeenCalledWith({ name: 'Outgoing', workspace_id: 1 });
    expect(get(store)).toEqual([{ id: 2, name: 'Destination' }]);
  });
});
