import { createCustomerOrgViaAPI, createTimeProjectViaAPI } from '../fixtures/api-helpers';
import { expect, test, type Page } from '../fixtures/context-path';
import { chooseCalendarDate } from '../helpers/calendar';
import { TimeTrackingPage } from '../pages/time-tracking.page';

/**
 * Log-time duration derivation (WI-2579, GH #624). The reported form showed a
 * start and end clock with an empty duration, so Save never submitted. The
 * duration must be derived from the clocks whichever field is entered first,
 * and a clock pair must survive the round trip without a manually entered
 * duration.
 */
test.describe('Time log duration', () => {
  let timeTrackingPage: TimeTrackingPage;
  let projectName: string;

  test.beforeAll(async ({ request }, workerInfo) => {
    const fixtureSuffix = `${workerInfo.workerIndex}-${Date.now()}`;
    const customer = await createCustomerOrgViaAPI(request, {
      name: `E2E Duration Customer ${fixtureSuffix}`,
      active: true,
    });
    const customerData = customer.data || customer;

    const project = await createTimeProjectViaAPI(request, {
      name: `E2E Duration Project ${fixtureSuffix}`,
      customer_id: customerData.id,
    });
    projectName = (project.data || project).name;
  });

  test.beforeEach(async ({ page }) => {
    timeTrackingPage = new TimeTrackingPage(page);
  });

  const todayKey = () => new Date().toISOString().slice(0, 10);

  async function openLogTime(page: Page) {
    await page.getByTestId('time-log-open').click();
    const dialog = page.getByTestId('time-log-modal');
    await expect(dialog).toBeVisible({ timeout: 5000 });

    const projectCombobox = dialog.locator('#time-log-project');
    await projectCombobox.click();
    await projectCombobox.fill(projectName);
    const projectOption = page.getByTestId(/^time-log-project-option-/);
    await expect(projectOption).toHaveCount(1);
    await projectOption.click();
    await expect(projectCombobox).toHaveValue(projectName, { timeout: 10_000 });

    await dialog.locator('#time-log-date').click();
    await chooseCalendarDate(page, 'time-log-date', todayKey());

    return dialog;
  }

  test('derives the duration when the end clock is entered first', async ({ page }) => {
    const description = `E2E End-first ${Date.now()}`;
    await timeTrackingPage.goto();
    const dialog = await openLogTime(page);

    await dialog.locator('#time-log-description').fill(description);
    // The reported order: end before start. The duration field starts empty
    // and must be filled from the clocks, not left on its placeholder.
    await dialog.locator('#time-log-end-time').fill('10:54');
    await dialog.locator('#time-log-start-time').fill('07:54');
    await expect(dialog.locator('#time-log-duration')).toHaveValue('3h');

    const confirmButton = dialog.getByTestId('dialog-confirm');
    await expect(confirmButton).toBeEnabled();
    await confirmButton.click();
    await dialog.waitFor({ state: 'detached', timeout: 10_000 });

    const row = timeTrackingPage.findWorklogByDescription(description);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await expect(row).toContainText('07:54');
    await expect(row).toContainText('10:54');
    await expect(row).toContainText('3h');
  });

  test('keeps the clock pair in charge when the duration is cleared', async ({ page }) => {
    const description = `E2E Cleared duration ${Date.now()}`;
    await timeTrackingPage.goto();
    const dialog = await openLogTime(page);

    await dialog.locator('#time-log-description').fill(description);
    await dialog.locator('#time-log-start-time').fill('07:54');
    await dialog.locator('#time-log-end-time').fill('10:54');

    const duration = dialog.locator('#time-log-duration');
    await expect(duration).toHaveValue('3h');
    await duration.fill('');
    // The pair is authoritative, so clearing the derived value re-derives it
    // instead of leaving the save without a duration.
    await expect(duration).toHaveValue('3h');

    const confirmButton = dialog.getByTestId('dialog-confirm');
    await expect(confirmButton).toBeEnabled();
    await confirmButton.click();
    await dialog.waitFor({ state: 'detached', timeout: 10_000 });

    const row = timeTrackingPage.findWorklogByDescription(description);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await expect(row).toContainText('07:54');
    await expect(row).toContainText('10:54');
    await expect(row).toContainText('3h');
  });

  test('changing the duration of a saved entry persists the adjusted clocks', async ({ page }) => {
    const description = `E2E Duration edit ${Date.now()}`;
    await timeTrackingPage.goto();
    const dialog = await openLogTime(page);

    await dialog.locator('#time-log-description').fill(description);
    await dialog.locator('#time-log-start-time').fill('09:00');
    await dialog.locator('#time-log-end-time').fill('10:00');
    await expect(dialog.locator('#time-log-duration')).toHaveValue('1h');
    await dialog.getByTestId('dialog-confirm').click();
    await dialog.waitFor({ state: 'detached', timeout: 10_000 });

    const row = timeTrackingPage.findWorklogByDescription(description);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await row.getByTestId(/^worklog-actions-/).click();
    await page.getByTestId('worklog-edit').click();

    const editDialog = page.getByTestId('time-log-modal');
    await expect(editDialog).toBeVisible();
    await expect(editDialog.locator('#time-log-start-time')).toHaveValue('09:00');
    await expect(editDialog.locator('#time-log-end-time')).toHaveValue('10:00');

    await editDialog.locator('#time-log-duration').fill('2h');
    await expect(editDialog.locator('#time-log-end-time')).toHaveValue('11:00');
    await editDialog.getByTestId('dialog-confirm').click();
    await editDialog.waitFor({ state: 'detached', timeout: 10_000 });

    await expect(row).toContainText('09:00');
    await expect(row).toContainText('11:00');
    await expect(row).toContainText('2h');

    // Reopen to prove the persisted interval, not just the outgoing payload.
    await row.getByTestId(/^worklog-actions-/).click();
    await page.getByTestId('worklog-edit').click();
    await expect(editDialog).toBeVisible();
    await expect(editDialog.locator('#time-log-start-time')).toHaveValue('09:00');
    await expect(editDialog.locator('#time-log-end-time')).toHaveValue('11:00');
    await expect(editDialog.locator('#time-log-duration')).toHaveValue('2h');
  });

  test('clearing the start clock clears the end it derived', async ({ page }) => {
    const description = `E2E Cleared start ${Date.now()}`;
    await timeTrackingPage.goto();
    const dialog = await openLogTime(page);

    await dialog.locator('#time-log-description').fill(description);
    await dialog.locator('#time-log-start-time').fill('09:00');
    await dialog.locator('#time-log-duration').fill('2h');
    await expect(dialog.locator('#time-log-end-time')).toHaveValue('11:00');

    await dialog.locator('#time-log-start-time').fill('');
    // The entry is duration-only now, so no clock may stay on screen.
    await expect(dialog.locator('#time-log-end-time')).toHaveValue('');
    await expect(dialog.locator('#time-log-duration')).toHaveValue('2h');

    const confirmButton = dialog.getByTestId('dialog-confirm');
    await expect(confirmButton).toBeEnabled();
    await confirmButton.click();
    await dialog.waitFor({ state: 'detached', timeout: 10_000 });

    const row = timeTrackingPage.findWorklogByDescription(description);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await expect(row).toContainText('2h');
  });

  test('keeps an explicit duration when no clocks are given', async ({ page }) => {
    const description = `E2E Duration only ${Date.now()}`;
    await timeTrackingPage.goto();
    const dialog = await openLogTime(page);

    await dialog.locator('#time-log-description').fill(description);
    const duration = dialog.locator('#time-log-duration');
    await duration.fill('1h 30m');
    await expect(duration).toHaveValue('1h 30m');

    const confirmButton = dialog.getByTestId('dialog-confirm');
    await expect(confirmButton).toBeEnabled();
    await confirmButton.click();
    await dialog.waitFor({ state: 'detached', timeout: 10_000 });

    const row = timeTrackingPage.findWorklogByDescription(description);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await expect(row).toContainText('1h 30m');
  });
});
