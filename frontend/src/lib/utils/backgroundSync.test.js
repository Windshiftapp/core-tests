import { describe, expect, it, vi } from 'vitest';
import { canRunBackgroundSync, isExpectedBackgroundSyncError, onBackgroundSyncAvailable } from './backgroundSync.js';

describe('background sync availability', () => {
  it('recovers once from offline without requiring a visibility change', () => {
    const windowRef = new EventTarget();
    const documentRef = new EventTarget();
    Object.assign(documentRef, { hidden: false, visibilityState: 'visible' });
    const navigatorRef = { onLine: true };
    const callback = vi.fn();
    const stop = onBackgroundSyncAvailable(callback, {
      document: documentRef, navigator: navigatorRef, window: windowRef,
    });
    try {
      navigatorRef.onLine = false;
      windowRef.dispatchEvent(new Event('offline'));
      navigatorRef.onLine = true;
      windowRef.dispatchEvent(new Event('online'));
      windowRef.dispatchEvent(new Event('online'));
      expect(callback).toHaveBeenCalledTimes(1);
    } finally {
      stop();
    }
  });
  it('pauses while hidden or offline', () => {
    expect(canRunBackgroundSync({ document: { hidden: true }, navigator: { onLine: true } })).toBe(
      false
    );
    expect(
      canRunBackgroundSync({ document: { hidden: false }, navigator: { onLine: false } })
    ).toBe(false);
    expect(canRunBackgroundSync({ document: { hidden: false }, navigator: { onLine: true } })).toBe(
      true
    );
  });

  it('recognizes expected connectivity and teardown failures', () => {
    expect(isExpectedBackgroundSyncError({ name: 'AbortError' })).toBe(true);
    expect(isExpectedBackgroundSyncError({ code: 'NETWORK_ERROR' })).toBe(true);
    expect(isExpectedBackgroundSyncError({ code: 'REQUEST_TIMEOUT' })).toBe(true);
    expect(isExpectedBackgroundSyncError(new TypeError('Failed to fetch'))).toBe(true);
    expect(isExpectedBackgroundSyncError(new TypeError('Cannot read properties of undefined'))).toBe(
      false
    );
    expect(isExpectedBackgroundSyncError(new Error('server bug'))).toBe(false);
  });

  it('refreshes on foreground/online transitions and removes its listeners', () => {
    const windowRef = new EventTarget();
    const documentRef = new EventTarget();
    const navigatorRef = { onLine: false };
    Object.assign(documentRef, { hidden: true, visibilityState: 'hidden' });
    const callback = vi.fn();

    const stop = onBackgroundSyncAvailable(callback, {
      document: documentRef,
      navigator: navigatorRef,
      window: windowRef,
    });

    windowRef.dispatchEvent(new Event('online'));
    expect(callback).not.toHaveBeenCalled();

    navigatorRef.onLine = true;
    Object.assign(documentRef, { hidden: false, visibilityState: 'visible' });
    documentRef.dispatchEvent(new Event('visibilitychange'));
    expect(callback).toHaveBeenCalledTimes(1);

    stop();
    windowRef.dispatchEvent(new Event('online'));
    expect(callback).toHaveBeenCalledTimes(1);
  });

  it('ignores spurious online/visibility events when never suspended', () => {
    const windowRef = new EventTarget();
    const documentRef = new EventTarget();
    const navigatorRef = { onLine: true };
    Object.assign(documentRef, { hidden: false, visibilityState: 'visible' });
    const callback = vi.fn();

    const stop = onBackgroundSyncAvailable(callback, {
      document: documentRef,
      navigator: navigatorRef,
      window: windowRef,
    });

    // Browsers deliver online/visibility blips for pages that were never
    // hidden or offline — those must not trigger a full data refresh.
    windowRef.dispatchEvent(new Event('online'));
    documentRef.dispatchEvent(new Event('visibilitychange'));
    windowRef.dispatchEvent(new Event('online'));
    expect(callback).not.toHaveBeenCalled();

    // An actual suspension still recovers exactly once.
    navigatorRef.onLine = false;
    windowRef.dispatchEvent(new Event('offline'));
    navigatorRef.onLine = true;
    Object.assign(documentRef, { hidden: true, visibilityState: 'hidden' });
    windowRef.dispatchEvent(new Event('online'));
    expect(callback).not.toHaveBeenCalled();

    Object.assign(documentRef, { hidden: false, visibilityState: 'visible' });
    documentRef.dispatchEvent(new Event('visibilitychange'));
    expect(callback).toHaveBeenCalledTimes(1);

    stop();
  });
});
