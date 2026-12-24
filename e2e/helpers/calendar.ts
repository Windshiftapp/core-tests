import { expect, type Page } from '../fixtures/context-path';

export async function chooseCalendarDate(page: Page, testId: string, date: string) {
  const calendar = page.getByTestId(`${testId}-calendar`);
  await expect(calendar).toBeVisible();
  for (let remaining = 120; remaining > 0; remaining--) {
    const start = await calendar.getAttribute('data-calendar-start');
    if (!start) throw new Error(`Missing calendar month for ${testId}`);
    if (start.slice(0, 7) === date.slice(0, 7)) {
      await page.getByTestId(`${testId}-calendar-day-${date}`).click();
      return;
    }
    await page.getByTestId(`${testId}-calendar-${start < date ? 'next' : 'prev'}`).click();
    await expect(calendar).not.toHaveAttribute('data-calendar-start', start);
  }
  throw new Error(`Calendar ${testId} could not reach ${date}`);
}

export async function expectCalendarDate(page: Page, testId: string, date: string) {
  const label = new Intl.DateTimeFormat('en', {
    day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC',
  }).format(new Date(`${date}T00:00:00Z`));
  await expect(page.getByTestId(testId)).toHaveText(label);
}
