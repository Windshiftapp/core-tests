import { afterEach, describe, expect, it, vi } from 'vitest';

const mockEvents = [];
const mockFallback = { promise: null, resolve: null };
const mockSelected = { promise: null, resolve: null };

function deferred() {
  let resolve;
  const promise = new Promise((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

// The locale catalogs are loaded through a dynamic import. Both must be
// requested before either is awaited; the recorded order proves that.
vi.mock('../locales/en/index.js', () => {
  mockEvents.push('fallback:start');
  return mockFallback.promise.then((value) => ({ default: value }));
});
vi.mock('../locales/de/index.js', () => {
  mockEvents.push('selected:start');
  return mockSelected.promise.then((value) => ({ default: value }));
});

import { i18n } from './i18n.svelte.js';

describe('locale catalog loading', () => {
  afterEach(() => {
    localStorage.clear();
    document.documentElement.dir = '';
    document.documentElement.lang = '';
    mockEvents.length = 0;
  });

  it('requests the English fallback and the selected catalog together', async () => {
    Object.assign(mockFallback, deferred());
    Object.assign(mockSelected, deferred());

    const pending = i18n.setLocale('de');
    await vi.waitFor(() => expect(mockEvents).toEqual(['fallback:start', 'selected:start']));

    mockSelected.resolve({ common: { save: 'Speichern' } });
    await import('../locales/de/index.js');
    expect(i18n.loading).toBe(true);
    expect(i18n.locale).toBe('en');

    mockFallback.resolve({ common: { save: 'Save', cancel: 'Cancel' } });
    await pending;

    expect(i18n.locale).toBe('de');
    expect(i18n.t('common.save')).toBe('Speichern');
    expect(i18n.t('common.cancel')).toBe('Cancel');
    expect(i18n.loading).toBe(false);
    expect(localStorage.getItem('windshift-locale')).toBe('de');
  });
});
