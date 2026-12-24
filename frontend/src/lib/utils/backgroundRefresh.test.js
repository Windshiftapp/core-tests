import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createBackgroundRefresh } from './backgroundRefresh.js';
import { installBackgroundSyncEnvironment } from './backgroundSyncTestEnvironment.js';

describe('background refresh failures', () => {
  let refresh;
  beforeEach(() => {
    vi.useFakeTimers();
    installBackgroundSyncEnvironment();
  });
  afterEach(() => {
    refresh?.dispose();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it('reports an unexpected failure and allows a later refresh', async () => {
    const error = new Error('unexpected');
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    const read = vi.fn().mockRejectedValueOnce(error).mockResolvedValue(undefined);
    refresh = createBackgroundRefresh(read);
    refresh.schedule();
    await vi.advanceTimersByTimeAsync(250);
    expect(log).toHaveBeenCalledExactlyOnceWith('[backgroundRefresh]', error);
    refresh.schedule();
    await vi.advanceTimersByTimeAsync(250);
    expect(read).toHaveBeenCalledTimes(2);
  });

  it('does not log expected cancellation or network failures', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    const read = vi
      .fn()
      .mockRejectedValueOnce(new DOMException('Canceled', 'AbortError'))
      .mockRejectedValueOnce(new TypeError('Failed to fetch'));
    refresh = createBackgroundRefresh(read);
    refresh.schedule();
    await vi.advanceTimersByTimeAsync(250);
    refresh.schedule();
    await vi.advanceTimersByTimeAsync(250);
    expect(read).toHaveBeenCalledTimes(2);
    expect(log).not.toHaveBeenCalled();
  });

  it('does not log or launch trailing work after disposal during a read', async () => {
    let fail;
    const read = vi.fn(
      () =>
        new Promise((_resolve, reject) => {
          fail = reject;
        })
    );
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    refresh = createBackgroundRefresh(read);
    refresh.schedule();
    await vi.advanceTimersByTimeAsync(250);
    refresh.schedule();
    refresh.dispose();
    fail(new Error('obsolete scope'));
    await vi.advanceTimersByTimeAsync(1000);
    expect(read).toHaveBeenCalledTimes(1);
    expect(log).not.toHaveBeenCalled();
  });
});
