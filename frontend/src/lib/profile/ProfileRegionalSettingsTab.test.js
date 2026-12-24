// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { updateUserRegionalSettings, userPreferences } from '../api/users.js';
import { getCalendarPreference, getWeekStartPreference } from '../stores/calendar.svelte.js';
import { collectionPreferences } from '../stores/collectionPreferences.svelte.js';
import { i18n } from '../stores/i18n.svelte.js';
import ProfileRegionalSettingsTab from './ProfileRegionalSettingsTab.svelte';

vi.mock('../api/users.js', () => ({
  userPreferences: { get: vi.fn(), update: vi.fn() },
  updateUserRegionalSettings: vi.fn(),
}));
vi.mock('../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 7 }, patchCurrentUser: vi.fn() },
}));

beforeEach(async () => {
  await i18n.setLocale('en');
  vi.mocked(userPreferences.get).mockResolvedValue({ calendar: 'auto', week_start: 'monday' });
  vi.mocked(updateUserRegionalSettings).mockResolvedValue({
    id: 7,
    language: 'en',
    timezone: 'UTC',
  });
  await collectionPreferences.ensureLoaded(7);
});
afterEach(() => {
  cleanup();
  collectionPreferences.reset();
  vi.resetAllMocks();
});

async function chooseSaturday() {
  render(ProfileRegionalSettingsTab, {
    props: { user: { id: 7, timezone: 'UTC', language: 'en' }, userId: 7 },
  });
  expect(screen.getByTestId('regional-week-start').value).toBe('Monday');
  await fireEvent.click(screen.getByTestId('regional-week-start'));
  await fireEvent.click(await screen.findByTestId('regional-week-start-saturday'));
}

it('hydrates and saves the week start together with the calendar', async () => {
  vi.mocked(userPreferences.update).mockResolvedValue({ calendar: 'auto', week_start: 'saturday' });
  await chooseSaturday();
  await fireEvent.click(screen.getByTestId('regional-settings-save'));
  await waitFor(() => expect(getWeekStartPreference()).toBe('saturday'));
  expect(userPreferences.update).toHaveBeenCalledExactlyOnceWith({
    calendar: 'auto',
    week_start: 'saturday',
  });
  expect(screen.getByText('Settings saved successfully')).toBeTruthy();
});

it('keeps the active preference unchanged if saving fails', async () => {
  vi.mocked(userPreferences.update).mockRejectedValue(new Error('offline'));
  await chooseSaturday();
  await fireEvent.click(screen.getByTestId('regional-settings-save'));
  await screen.findByText(
    'Language and timezone were saved, but calendar preferences could not be saved.'
  );
  expect(getWeekStartPreference()).toBe('monday');
  expect(getCalendarPreference()).toBe('auto');
});

it('ignores a late response from an account that has logged out', async () => {
  collectionPreferences.reset();
  let resolveOld;
  vi.mocked(userPreferences.get).mockReturnValueOnce(
    new Promise((resolve) => {
      resolveOld = resolve;
    })
  );
  const pending = collectionPreferences.ensureLoaded(7);
  collectionPreferences.reset();
  resolveOld({ calendar: 'persian', week_start: 'saturday' });
  await pending;
  expect(getWeekStartPreference()).toBe('auto');
  expect(getCalendarPreference()).toBe('auto');
});

it('offers South American timezones such as America/Sao_Paulo', async () => {
  render(ProfileRegionalSettingsTab, {
    props: { user: { id: 7, timezone: 'UTC', language: 'en' }, userId: 7 },
  });
  const input = screen.getByPlaceholderText('Timezone');
  await fireEvent.click(input);
  await fireEvent.input(input, { target: { value: 'Sao' } });
  await waitFor(() => {
    expect(document.querySelector('[data-option-value="America/Sao_Paulo"]')).toBeInTheDocument();
  });
});
