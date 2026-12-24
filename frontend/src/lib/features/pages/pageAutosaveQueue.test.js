import { describe, expect, it, vi } from 'vitest';
import { createPageAutosaveQueue } from './pageAutosaveQueue.js';

function deferred() {
  let resolve;
  const promise = new Promise((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

describe('createPageAutosaveQueue', () => {
  it('waits for the in-flight save before writing the next edit', async () => {
    const firstSave = deferred();
    const saved = [];
    const save = vi.fn(async (snapshot) => {
      saved.push(snapshot);
      if (snapshot.content === 'first') await firstSave.promise;
    });
    const enqueue = createPageAutosaveQueue(save);

    enqueue({ title: 'Page', content: 'first' });
    const latest = enqueue({ title: 'Page', content: 'latest' });

    await Promise.resolve();
    expect(saved).toEqual([{ title: 'Page', content: 'first' }]);
    firstSave.resolve();
    await latest;

    expect(saved).toEqual([
      { title: 'Page', content: 'first' },
      { title: 'Page', content: 'latest' },
    ]);
  });

  it('retains saves for different pages during rapid navigation', async () => {
    const firstSave = deferred();
    const saved = [];
    const enqueue = createPageAutosaveQueue(async (snapshot) => {
      saved.push(snapshot);
      if (snapshot.pageId === 1) await firstSave.promise;
    });

    enqueue({ pageId: 1, content: 'one' });
    enqueue({ pageId: 2, content: 'two' });
    const last = enqueue({ pageId: 3, content: 'three' });
    firstSave.resolve();
    await last;

    expect(saved.map((snapshot) => snapshot.pageId)).toEqual([1, 2, 3]);
  });

  it('persists an undo even when its content matches the in-flight save', async () => {
    const firstSave = deferred();
    const save = vi.fn().mockReturnValueOnce(firstSave.promise);
    const enqueue = createPageAutosaveQueue(save);
    const original = { title: 'Page', content: 'original' };

    enqueue(original);
    await Promise.resolve();
    enqueue({ ...original, content: 'edited' });
    const undone = enqueue({ ...original });
    firstSave.resolve();
    await undone;

    expect(save).toHaveBeenLastCalledWith(original);
  });
});
