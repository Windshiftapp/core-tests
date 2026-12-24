import { afterEach, expect, it, vi } from 'vitest';
import { authStore } from '../stores/auth.svelte.js';
import { i18n, t } from '../stores/i18n.svelte.js';
import { supportChartData, supportDateRange } from '../widgets/supportMetricsShared.js';
import { formatAuthenticatedDateTime } from './authenticatedDateFormatter.js';
import {
  formatDate,
  formatDateOnly,
  formatDateShort,
  formatDateSimple,
  formatDateTimeLocale,
  formatDateWithOptions,
  formatDueDate,
  formatHistoryTimestamp,
} from './dateFormatter.js';

afterEach(async () => {
  vi.useRealTimers();
  authStore.clearAuth();
  await i18n.setLocale('en');
  localStorage.clear();
  document.documentElement.lang = '';
  document.documentElement.dir = '';
});

it('restores Australian English with the English catalog and padded dates', async () => {
  localStorage.setItem('windshift-locale', 'en-AU');
  await i18n.init();
  expect(i18n.locale).toBe('en-AU');
  expect(document.documentElement.lang).toBe('en-AU');
  expect(t('common.save')).toBe('Save');
  expect(formatDateSimple('2026-09-05')).toBe('05/09/2026');
  expect(formatDateOnly('2026-09-05T00:00:00Z')).toBe('05/09/2026');
});

it('uses Sydney daylight and standard time for the same UTC clock in different seasons', async () => {
  await i18n.setLocale('en-AU');
  authStore.setAuthData({ id: 1, timezone: 'Australia/Sydney' }, {});
  const summer = '2026-01-05T13:30:00Z';
  const winter = '2026-07-05T13:30:00Z';
  expect(formatDateSimple(summer)).toBe('06/01/2026');
  expect(formatDateShort(winter)).toBe('05/07/2026');
  expect(formatDateTimeLocale(summer)).toMatch(/^06\/01\/2026, 12:30\s*am$/i);
  expect(formatAuthenticatedDateTime(winter)).toMatch(/^05\/07\/2026, 11:30\s*pm$/i);
  expect(formatHistoryTimestamp(summer)).toMatch(/^06\/01\/2026 at 12:30\s*am AEDT$/i);
  expect(formatDateWithOptions(winter, { weekday: 'long' })).toBe('Sunday');
  expect(formatDateWithOptions(summer, { weekday: 'long', timeZone: 'UTC' })).toBe('Monday');
});

it('includes the current Sydney day in the support report across the October DST change', async () => {
  await i18n.setLocale('en-AU');
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-10-04T13:30:00Z'));
  authStore.setAuthData({ id: 1, timezone: 'Australia/Sydney' }, {});
  expect(supportDateRange(7)).toEqual({ from: '2026-09-29', to: '2026-10-05' });
  const doc = { buckets: [{ bucket_start: '2026-10-05', created: 1, resolved: 0 }] };
  expect(supportChartData(doc, t).categories).toEqual(['05/10/2026']);
});

it('changes the profile day on save and clears it on logout without shifting due dates', async () => {
  await i18n.setLocale('en');
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-01-05T13:30:00Z'));
  authStore.setAuthData({ id: 1, timezone: 'Australia/Sydney' }, {});
  expect(formatDate(new Date())).toBe('2026-01-06');
  expect(formatDueDate('2026-01-06')).toBe(t('dueDate.dueToday'));
  authStore.patchCurrentUser({ timezone: 'America/Los_Angeles' });
  expect(formatDueDate('2026-01-06')).toBe(t('dueDate.dueTomorrow'));
  expect(formatDateSimple('2026-01-06')).toBe('1/6/2026');
  expect(formatDateOnly('2026-01-06T00:00:00Z')).toBe('Jan 6, 2026');
  expect(formatDateSimple('2026-01-06T00:00:00Z')).toBe('1/5/2026');
  authStore.clearAuth();
  expect(formatDateSimple('2026-01-06T00:00:00Z')).toBe('1/6/2026');
});
