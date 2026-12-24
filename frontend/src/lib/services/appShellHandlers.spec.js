import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/core.js', () => ({ configureAPIEventHandlers: vi.fn() }));
vi.mock('../mobile/serviceWorkerClient.js', () => ({
  configureServiceWorkerNotifications: vi.fn(),
}));
vi.mock('../router.js', () => ({ navigate: vi.fn() }));
vi.mock('../stores/auth.svelte.js', () => ({
  authStore: { subscribe: vi.fn(), clearAuth: vi.fn() },
}));
vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => `t:${key}`,
  translateError: (error) => `translated:${error?.message ?? error}`,
}));
vi.mock('../utils/crossTabSync.js', () => ({ initCrossTabSync: vi.fn() }));

import { installGlobalErrorHandlers } from './appShellHandlers.js';
import { removeToast, toasts } from '../stores/toasts.svelte.js';

afterEach(() => {
  for (const toast of [...toasts.value]) removeToast(toast.id);
  vi.restoreAllMocks();
});

function rejectionEvent(reason) {
  // Browser unhandledrejection events are cancelable; the handler calls
  // preventDefault() to suppress the default console logging.
  const event = new Event('unhandledrejection', { cancelable: true });
  event.reason = reason;
  return event;
}

function errorEvent(error) {
  const event = new Event('error');
  event.error = error;
  return event;
}

describe('installGlobalErrorHandlers', () => {
  it.each([
    [
      'window.onerror',
      errorEvent,
      new TypeError("Cannot read properties of undefined (reading 'toLowerCase')"),
    ],
    ['unhandledrejection', rejectionEvent, new ReferenceError('missingVariable is not defined')],
  ])('keeps runtime diagnostics in the console for %s', (context, makeEvent, error) => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    const target = new EventTarget();
    installGlobalErrorHandlers(target);
    target.dispatchEvent(makeEvent(error));
    expect(logged).toHaveBeenCalledWith(`[${context}]`, error);
    expect(toasts.value).toHaveLength(1);
    expect(toasts.value[0]).toMatchObject({ variant: 'error', message: 't:errors.INTERNAL_ERROR' });
  });

  it('surfaces an unhandled rejection as an error toast', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const target = new EventTarget();
    installGlobalErrorHandlers(target);

    const event = rejectionEvent(new Error('boom'));
    target.dispatchEvent(event);

    expect(toasts.value).toHaveLength(1);
    expect(toasts.value[0]).toMatchObject({ variant: 'error', message: 'translated:boom' });
    expect(event.defaultPrevented).toBe(false);
  });

  it('ignores aborted rejections without logging them', () => {
    const target = new EventTarget();
    installGlobalErrorHandlers(target);

    const abort = new Error('aborted');
    abort.name = 'AbortError';
    const event = rejectionEvent(abort);
    target.dispatchEvent(event);

    expect(toasts.value).toHaveLength(0);
    expect(event.defaultPrevented).toBe(true);
  });

  it('ignores the runed debounce cancel sentinel leaked by onClickOutside', () => {
    // runed's onClickOutside schedules an internal useDebounce and discards its
    // promise; cancelling it on cleanup rejects with the bare string sentinel.
    const target = new EventTarget();
    installGlobalErrorHandlers(target);

    const event = rejectionEvent('Cancelled');
    target.dispatchEvent(event);

    expect(toasts.value).toHaveLength(0);
    expect(event.defaultPrevented).toBe(true);
  });

  it('surfaces a window error event', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const target = new EventTarget();
    installGlobalErrorHandlers(target);

    target.dispatchEvent(errorEvent(new Error('sync failure')));

    expect(toasts.value).toHaveLength(1);
    expect(toasts.value[0]).toMatchObject({ message: 'translated:sync failure' });
  });

  it('ignores resource load errors that carry no error object', () => {
    const target = new EventTarget();
    installGlobalErrorHandlers(target);

    target.dispatchEvent(errorEvent(undefined));

    expect(toasts.value).toHaveLength(0);
  });

  it('installs only once per target', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const target = new EventTarget();
    installGlobalErrorHandlers(target);
    installGlobalErrorHandlers(target);

    target.dispatchEvent(rejectionEvent(new Error('boom')));

    expect(toasts.value).toHaveLength(1);
  });
});
