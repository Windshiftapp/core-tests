import { createUserViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateUser } from '../fixtures/test-data';
import { preferenceSave } from '../helpers/preferences';

test('saved Australian locale and week start apply to the picker and personal calendar', async ({
  browser,
  request,
}) => {
  const data = generateUser('week-start');
  const user = await createUserViaAPI(request, data);
  const context = await browser.newContext({
    baseURL: process.env.BASE_URL,
    storageState: { cookies: [], origins: [] },
    locale: 'en-US',
    timezoneId: 'America/Los_Angeles',
  });
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  try {
    const login = await context.request.post('/api/auth/login', {
      headers,
      data: { email_or_username: data.username, password: data.password_hash, remember_me: false },
    });
    expect(login.ok()).toBe(true);
    const page = await context.newPage();
    await page.goto('/profile');
    await page.getByTestId('profile-tab-regional-settings').click();
    const preference = page.getByTestId('regional-week-start');
    await expect(preference).toBeEnabled();
    const language = page.getByTestId('regional-language');
    const timezone = page.getByTestId('regional-timezone');
    await language.click();
    await page.getByTestId('regional-language-en-AU').click();
    await timezone.click();
    await timezone.fill('Sydney');
    await page.getByTestId('regional-timezone-Australia/Sydney').click();
    await preference.click();
    await page.getByTestId('regional-week-start-saturday').click();
    const saved = preferenceSave(page);
    await page.getByTestId('regional-settings-save').click();
    await saved;

    await page.reload();
    await page.getByTestId('profile-tab-regional-settings').click();
    await expect(preference).toHaveValue('Saturday');
    await expect(language).toHaveValue('English (Australia)');
    await expect(timezone).toHaveValue(/Australia\/Sydney/);
    await expect.poll(() => page.evaluate(() => document.documentElement.lang)).toBe('en-AU');

    await page.goto('/personal/reviews');
    const dateTrigger = page.getByTestId('personal-review-date');
    await expect(dateTrigger).toHaveJSProperty('tagName', 'BUTTON');
    await dateTrigger.click();
    const firstCell = page.getByTestId(/^personal-review-date-calendar-day-/).first();
    await expect(firstCell).toBeVisible();
    const firstCellId = await firstCell.getAttribute('data-testid');
    if (!firstCellId) throw new Error('Calendar cell is missing its stable test ID');
    const firstISOInGrid = firstCellId.slice(-10);
    const selection = new Date(`${firstISOInGrid}T12:00:00Z`);
    expect(selection.getUTCDay()).toBe(6);
    selection.setUTCDate(selection.getUTCDate() + 7);
    const selectedISO = selection.toISOString().slice(0, 10);
    await page.getByTestId(`personal-review-date-calendar-day-${selectedISO}`).click();
    await expect(dateTrigger).toContainText(selectedISO.split('-').reverse().join('/'));
    await expect(page.getByTestId('personal-review-date-popover')).not.toBeVisible();

    await page.goto('/personal/calendar');
    const firstHeader = page.getByTestId('calendar-day-header').first();
    await expect(firstHeader).toBeVisible();
    const firstISO = await firstHeader.getAttribute('data-date');
    expect(new Date(`${firstISO}T12:00:00Z`).getUTCDay()).toBe(6);
    const nextWeek = new Date(`${firstISO}T12:00:00Z`);
    nextWeek.setUTCDate(nextWeek.getUTCDate() + 7);
    await page.getByTestId('next-week').click();
    await expect(firstHeader).toHaveAttribute('data-date', nextWeek.toISOString().slice(0, 10));
  } finally {
    await context.close();
    const deleted = await request.delete(`/api/users/${user.id}`, { headers });
    expect(deleted.ok()).toBe(true);
  }
});
