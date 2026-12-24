import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/time.js', () => ({
  timer: {
        getActive: vi.fn(),
        start: vi.fn(),
        stop: vi.fn(),
      },
}));

import { timer } from '../api/time.js';
import { timerStore } from './timerStore.svelte.js';

describe('timerStore initialization', () => {
  beforeEach(() => {
    timerStore.reset();
    vi.clearAllMocks();
  });

  it('single-flights concurrent active-timer requests', async () => {
    let resolveTimer;
    timer.getActive.mockReturnValue(
      new Promise((resolve) => {
        resolveTimer = resolve;
      })
    );

    const first = timerStore.initialize();
    const second = timerStore.initialize();

    expect(timer.getActive).toHaveBeenCalledTimes(1);
    resolveTimer(null);
    await Promise.all([first, second]);
  });

  it('skips the periodic sync while the page is hidden', async () => {
    vi.useFakeTimers();
    try {
      timer.getActive.mockResolvedValue({ id: 1, start_time_utc: Math.floor(Date.now() / 1000) });
      await timerStore.initialize();
      expect(timer.getActive).toHaveBeenCalledTimes(1);

      Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
      Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
      await vi.advanceTimersByTimeAsync(30000);
      expect(timer.getActive).toHaveBeenCalledTimes(1);

      Object.defineProperty(document, 'hidden', { configurable: true, get: () => false });
      Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
      await vi.advanceTimersByTimeAsync(30000);
      expect(timer.getActive).toHaveBeenCalledTimes(2);
    } finally {
      delete document.hidden;
      delete document.visibilityState;
      vi.useRealTimers();
    }
  });
});
