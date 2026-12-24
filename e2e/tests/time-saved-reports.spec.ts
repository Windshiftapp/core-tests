import { createCustomerOrgViaAPI, createTimeProjectViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { createWorkspaceUser, openSession, type SessionUser } from '../fixtures/role-sessions';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

test.beforeAll(async ({ request }, workerInfo) => {
  const suffix = `${workerInfo.workerIndex}-${Date.now()}`;
  const customer = await createCustomerOrgViaAPI(request, {
    name: `Saved report customer ${suffix}`,
    active: true,
  });
  const customerData = customer.data || customer;
  await createTimeProjectViaAPI(request, {
    name: `Saved report project ${suffix}`,
    customer_id: customerData.id,
  });
});

function savedReportPayload(name: string, descriptionFilter = '') {
  return {
    name,
    mode: 'personal',
    customer_id: null,
    customer_name: '',
    project_id: null,
    project_name: '',
    date_from: '2026-01-01',
    date_to: '2026-01-31',
    description_filter: descriptionFilter,
  };
}

test('saves the current report and re-runs it from the Time navigation', async ({
  page,
  request,
}) => {
  const marker = `saved-report-${Date.now()}`;
  const name = `Saved report ${marker}`;
  let reportId: number | null = null;

  try {
    await page.goto('/time/worklogs');
    await expect(page.getByTestId('time-report-save')).toBeDisabled();
    await page.getByTestId('time-report-apply-filters').click();
    await expect(page.getByTestId('time-report-save')).toBeEnabled({ timeout: 15_000 });

    await page.locator('#report-description-filter').fill(marker);
    await page.getByTestId('time-report-save').click();
    await page.getByTestId('time-report-name').fill(name);
    await page.mouse.click(20, 200);
    await expect(page.getByTestId('time-report-name')).toBeVisible();
    await expect(page.getByTestId('time-report-name')).toHaveValue(name);
    await page.getByTestId('time-report-save-confirm').click();

    const reportsResponse = await request.get('/api/v2/time/reports', { headers });
    expect(reportsResponse.ok()).toBeTruthy();
    const documents = await reportsResponse.json();
    const saved = (documents.data || documents).find(
      (report: { name: string }) => report.name === name
    );
    expect(saved).toBeTruthy();
    reportId = saved.id;

    await expect(page.getByTestId(`time-saved-report-${reportId}`)).toBeVisible();

    await page.goto('/time');
    await page.getByTestId(`time-saved-report-${reportId}`).click();
    await expect(page).toHaveURL(/\/time\/worklogs\?report=\d+/);
    await expect(page.locator('#report-description-filter')).toHaveValue(marker);
    await expect(page.getByTestId('time-report-save')).toBeDisabled();
  } finally {
    if (reportId !== null) {
      const deletion = await request.delete(`/api/v2/time/reports/${reportId}`, { headers });
      expect(deletion.ok()).toBeTruthy();
    }
  }
});

test('shows every saved report with its creation date and filter summary', async ({
  browser,
  request: admin,
}) => {
  const suffix = Date.now();
  const user = await createWorkspaceUser(admin, `reports-${suffix}`);
  let session: SessionUser | undefined;
  const createdIds: number[] = [];

  try {
    session = await openSession(browser, user);
    const { page, request } = session;
    for (let index = 1; index <= 11; index += 1) {
      const response = await request.post('/api/v2/time/reports', {
        headers,
        data: savedReportPayload(`Bulk saved report ${suffix}-${index}`, `filter-${index}`),
      });
      expect(response.ok()).toBeTruthy();
      const document = await response.json();
      createdIds.push((document.data || document).id);
    }

    await page.goto('/time/worklogs');
    await expect(page.getByTestId('time-saved-reports-show-more')).toBeVisible();
    await page.getByTestId('time-saved-reports-show-more').click();

    await expect(page).toHaveURL(/\/time\/worklogs\?reports=all/);
    const rows = page.getByTestId('saved-time-report-row');
    await expect(rows).toHaveCount(11);
    await expect(rows.first()).toContainText(`Bulk saved report ${suffix}-11`);
    await expect(rows.first()).toContainText('Created');
    await expect(rows.first()).toContainText('filter-11');
    await expect(rows.first()).toContainText('Jan 1, 2026');
    await expect(rows.first()).toContainText('Jan 31, 2026');

    await rows.first().getByTestId('saved-time-report-run').click();
    await expect(page).toHaveURL(new RegExp(`/time/worklogs\\?report=${createdIds.at(-1)}$`));
  } finally {
    if (session) {
      for (const id of createdIds) {
        const deletion = await session.request.delete(`/api/v2/time/reports/${id}`, { headers });
        expect.soft(deletion.ok()).toBeTruthy();
      }
      await session.context.close();
    }
    const deletion = await admin.delete(`/api/users/${user.id}`, { headers });
    expect(deletion.ok()).toBeTruthy();
  }
});
