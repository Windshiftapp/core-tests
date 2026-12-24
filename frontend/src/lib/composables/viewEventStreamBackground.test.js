import { cleanup, render } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installBackgroundSyncEnvironment } from '../utils/backgroundSyncTestEnvironment.js';
import ItemHarness from './useItemEventStreamHarness.svelte';
import CollectionHarness from './useCollectionEventStreamHarness.svelte';

describe.each([
  ['item', ItemHarness, (read) => ({ itemId: 1, onReconcile: read })],
  [
    'collection',
    CollectionHarness,
    (read) => ({ scope: { kind: 'collection', id: 1 }, onInvalidate: read }),
  ],
  [
    'workspace',
    CollectionHarness,
    (read) => ({ scope: { kind: 'workspace', id: 1 }, onInvalidate: read }),
  ],
])('%s SSE background reads', (_name, Harness, props) => {
  let environment;
  let streams;
  beforeEach(() => {
    vi.useFakeTimers();
    environment = installBackgroundSyncEnvironment();
    streams = [];
    vi.stubGlobal(
      'EventSource',
      class extends EventTarget {
        closed = false;
        constructor(url) {
          super();
          this.url = url;
          streams.push(this);
        }
        emit(type) {
          this.dispatchEvent(new Event(type));
          if (type === 'error') this.onerror?.();
        }
        close() {
          this.closed = true;
        }
      }
    );
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('keeps the stream open but coalesces hidden changes and reconnects until visible and online', async () => {
    const read = vi.fn().mockResolvedValue(undefined);
    render(Harness, { props: props(read) });
    streams[0].emit('connected');
    environment.visibility(true);
    environment.connectivity(false);
    streams[0].emit('changed');
    streams[0].emit('changed');
    streams[0].emit('error');
    streams[0].emit('connected');
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).not.toHaveBeenCalled();
    expect(streams[0].closed).toBe(false);
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).not.toHaveBeenCalled();
    environment.connectivity(true);
    await vi.advanceTimersByTimeAsync(250);
    expect(read).toHaveBeenCalledTimes(1);
    window.dispatchEvent(new Event('online'));
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).toHaveBeenCalledTimes(1);
    expect(streams).toHaveLength(1);
  });

  it('rechecks availability when the debounce expires and recovers without a change frame', async () => {
    const read = vi.fn().mockResolvedValue(undefined);
    render(Harness, { props: props(read) });
    streams[0].emit('connected');
    streams[0].emit('changed');
    environment.connectivity(false);
    await vi.advanceTimersByTimeAsync(250);
    expect(read).not.toHaveBeenCalled();
    environment.connectivity(true);
    await vi.advanceTimersByTimeAsync(250);
    expect(read).toHaveBeenCalledTimes(1);
    environment.visibility(true);
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(250);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it('serializes slow reconciliations and retains one trailing refresh', async () => {
    let finish;
    const read = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = resolve;
          })
      )
      .mockResolvedValue(undefined);
    render(Harness, { props: props(read) });
    streams[0].emit('changed');
    await vi.advanceTimersByTimeAsync(250);
    streams[0].emit('changed');
    streams[0].emit('changed');
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).toHaveBeenCalledTimes(1);
    finish();
    await vi.advanceTimersByTimeAsync(250);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it('drops pending reads and recovery listeners on unmount', async () => {
    const read = vi.fn();
    const { unmount } = render(Harness, { props: props(read) });
    streams[0].emit('changed');
    environment.visibility(true);
    unmount();
    environment.visibility(false);
    streams[0].emit('changed');
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).not.toHaveBeenCalled();
    expect(streams[0].closed).toBe(true);
  });

  it("drops the old scope's pending refresh on navigation", async () => {
    const read = vi.fn().mockResolvedValue(undefined);
    const { rerender } = render(Harness, { props: props(read) });
    environment.visibility(true);
    streams[0].emit('changed');
    const next = props(read);
    if ('itemId' in next) next.itemId = 2;
    else next.scope = { ...next.scope, id: 2 };
    await rerender(next);
    expect(streams[0].closed).toBe(true);
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).toHaveBeenCalledTimes(1);
    expect(streams).toHaveLength(2);
  });

  if (_name === 'item') {
    it('handles authoritative deletion immediately while hidden and never refreshes afterward', async () => {
      const read = vi.fn();
      const onDeleted = vi.fn();
      render(Harness, { props: { ...props(read), onDeleted } });
      environment.visibility(true);
      streams[0].emit('changed');
      streams[0].emit('deleted');
      expect(onDeleted).toHaveBeenCalledTimes(1);
      environment.visibility(false);
      await vi.advanceTimersByTimeAsync(1000);
      expect(read).not.toHaveBeenCalled();
    });
  }
});
