import { expect, test } from '../fixtures/mail';
import {
  createPortalChannel,
  createSimpleRequestType,
  createTwoStepRequestType,
} from '../helpers/portal-setup';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

async function compact(request, channelId: number, landing: string) {
  const current = await request.get(`/api/v2/channels/${channelId}/experience`);
  expect(current.ok()).toBeTruthy();
  const response = await request.put(`/api/v2/channels/${channelId}/experience`, {
    headers,
    data: {
      ...(await current.json()).data,
      presentation: 'compact',
      navigation: [],
      default_module: landing,
    },
  });
  expect(response.ok(), await response.text()).toBeTruthy();
}

async function signIn(page, mail, slug: string, email: string, next?: string) {
  await page.context().clearCookies();
  const since = new Date();
  const requested = await page.request.post(`/api/portal/${slug}/auth/request`, {
    headers,
    data: { email, next },
  });
  expect(requested.ok()).toBeTruthy();
  const message = await mail.waitForLast({
    to: email,
    subject: 'Sign in to your portal',
    since,
    timeoutMs: 5000,
  });
  const token = message.Text.match(/[?#&]token=([A-Za-z0-9_=-]+)/)?.[1];
  expect(token).toBeTruthy();
  const response = await page.request.get(
    `/api/portal/${slug}/auth/verify?token=${encodeURIComponent(token!)}`
  );
  expect(response.ok()).toBeTruthy();
}

test('Compact request landing creates a request and preserves detail on reload without unrelated modules', async ({
  page,
  request,
  mail,
}) => {
  mail.skipIfMissing();
  const stamp = Date.now();
  const slug = `kb-support-${stamp}`;
  const channel = await createPortalChannel(request, { slug, name: 'Compact support' });
  const form = await createSimpleRequestType(request, channel, { name: 'Support request' });
  await compact(request, channel.channelId, 'requests');
  await signIn(page, mail, slug, `compact-requests-${stamp}@windshift.test`);
  const unexpected: string[] = [];
  page.on('request', (req) => {
    if (
      /\/(approvals|knowledge-base|asset-reports)(?:[/?]|$)/.test(
        new URL(req.url()).pathname
      )
    )
      unexpected.push(req.url());
  });
  await page.goto(`/portal/${slug}`);
  await expect(page.getByTestId('compact-module-requests')).toBeVisible();
  await page.getByTestId('compact-new-request').click();
  await expect(page.locator('#request-title')).toBeVisible();
  await page.locator('#request-title').fill(`Compact persisted ${stamp}`);
  await page.locator('#request-description').fill('Created from the content-first request form.');
  const submitted = page.waitForResponse(
    (response) =>
      response.url().endsWith(`/portal/${slug}/submit`) && response.request().method() === 'POST'
  );
  await page.getByTestId('request-form-submit').click();
  expect((await submitted).ok()).toBeTruthy();
  await expect(page.getByTestId('portal-request-detail-title')).toHaveText(
    `Compact persisted ${stamp}`
  );
  await expect(page.getByTestId('portal-request-details')).toContainText(form.name);
  await page.reload();
  await expect(page.getByTestId('portal-request-detail-title')).toHaveText(
    `Compact persisted ${stamp}`
  );
  expect(unexpected).toEqual([]);
  await page.getByTestId('compact-sign-out').click();
  await expect(page.getByTestId('compact-sign-in')).toBeVisible();
  await expect(page.getByTestId('portal-request-detail-title')).toHaveCount(0);
});

test('Compact drafts resume the stored step and profile loads without request catalog', async ({
  page,
  request,
  mail,
}) => {
  mail.skipIfMissing();
  const stamp = Date.now();
  const slug = `compact-drafts-${stamp}`;
  const channel = await createPortalChannel(request, { slug, name: 'Compact drafts' });
  const form = await createTwoStepRequestType(request, channel, { name: 'Two-step request' });
  await compact(request, channel.channelId, `form:${form.id}`);
  await signIn(page, mail, slug, `compact-drafts-${stamp}@windshift.test`);
  await page.goto(`/portal/${slug}`);
  await page.locator('#request-title').fill(`Resumable ${stamp}`);
  const saved = page.waitForResponse(
    (response) =>
      response.url().endsWith(`/portal/${slug}/drafts`) &&
      response.request().method() === 'POST' &&
      response.ok()
  );
  await page.getByTestId('request-form-next-step').click();
  await saved;
  await page.keyboard.press('Escape');
  await page.getByTestId('customer-module-drafts').click();
  await page.getByTestId('portal-draft-row').click();
  await expect(page.getByTestId('request-form-draft-resume-banner')).toBeVisible();
  await expect(page.locator('#request-description')).toBeVisible();
  await page.getByTestId('request-form-back-step').click();
  await expect(page.locator('#request-title')).toHaveValue(`Resumable ${stamp}`);
  await page.keyboard.press('Escape');
  await expect(page.locator('#request-title')).toHaveCount(0);
  await expect(page.getByTestId(`compact-request-type-${form.id}`)).toBeVisible();
  const catalogs: string[] = [];
  page.on('request', (req) => {
    if (req.url().includes('/request-types')) catalogs.push(req.url());
  });
  await page.getByTestId('customer-module-profile').click();
  await expect(page.getByTestId('compact-module-profile')).toContainText('Passkeys');
  expect(catalogs).toEqual([]);
});

test('Compact article landing uses the existing KB scope and supports browse navigation', async ({
  page,
  request,
  mail,
}) => {
  mail.skipIfMissing();
  const stamp = Date.now();
  const slug = `compact-kb-${stamp}`;
  const channel = await createPortalChannel(request, { slug, name: 'Compact help' });
  const created = await request.post(`/api/v2/workspaces/${channel.workspaceId}/pages`, {
    headers,
    data: {
      title: 'Compact guide',
      content: 'Compact guide: the content-first knowledge article.',
    },
  });
  expect(created.ok()).toBeTruthy();
  const id = (await created.json()).data.id;
  const wired = await request.put(`/api/channels/${channel.channelId}/config`, {
    headers,
    data: { config: { knowledge_base_page_sources: [{ workspace_id: channel.workspaceId }] } },
  });
  expect(wired.ok()).toBeTruthy();
  await compact(request, channel.channelId, `article:${id}`);
  await signIn(page, mail, slug, `compact-kb-${stamp}@windshift.test`);
  await page.goto(`/portal/${slug}`);
  await expect(page.getByTestId('portal-kb-article')).toContainText('Compact guide');
  await expect(page.getByTestId('customer-module-knowledge-base')).toBeVisible();
  await page.goto(`/portal/${slug}/kb`);
  await expect(page.getByTestId('compact-module-knowledge-base')).toContainText('Compact guide');
  await page.reload();
  await expect(page.getByTestId('compact-module-knowledge-base')).toContainText('Compact guide');
  await page.getByTestId('compact-kb-search').fill('Compact guide');
  await expect(page.getByTestId('compact-kb-result')).toContainText('Compact guide');
});

test('Compact form deep link survives the emailed sign-in return without a second login', async ({
  page,
  request,
  mail,
}) => {
  mail.skipIfMissing();
  const stamp = Date.now();
  const slug = `kb-return-${stamp}`;
  const channel = await createPortalChannel(request, { slug, name: 'Compact sign-in return' });
  const form = await createSimpleRequestType(request, channel, { name: 'Direct form' });
  await compact(request, channel.channelId, 'requests');
  await page.context().clearCookies();
  await page.goto(`/portal/${slug}/request/${form.id}`);
  await expect(page.getByTestId('customer-sign-in-card')).toBeVisible();
  await page.locator('#portal-sign-in').click();
  await expect(page.locator('#email')).toBeVisible();
  const since = new Date();
  const email = `compact-return-${stamp}@windshift.test`;
  await page.locator('#email').fill(email);
  await page.getByTestId('portal-login-request-magic-link').click();
  const message = await mail.waitForLast({
    to: email,
    subject: 'Sign in to your portal',
    since,
    timeoutMs: 5000,
  });
  const link = message.Text.match(/(https?:\/\/\S+\/portal\/\S+\/verify#token=[^\s>]+)/)?.[1];
  expect(link).toBeTruthy();
  await page.goto(
    link!.replace(
      /^https?:\/\/[^/]+/,
      process.env.BASE_ORIGIN || new URL(process.env.BASE_URL || 'http://localhost:8080').origin
    )
  );
  await expect(page).toHaveURL(new RegExp(`/portal/${slug}/request/${form.id}$`));
  await expect(page.locator('#request-title')).toBeVisible();
  await expect(page.getByTestId('compact-sign-out')).toBeVisible();
  await expect(page.locator('#email')).toHaveCount(0);
});

test('Compact reports use existing configured report forms and approvals stay independently lazy', async ({
  page,
  request,
  mail,
}) => {
  mail.skipIfMissing();
  const stamp = Date.now();
  const slug = `compact-reports-${stamp}`;
  const channel = await createPortalChannel(request, { slug, name: 'Compact reports' });
  const assetSetResponse = await request.post('/api/v2/asset-sets', {
    headers,
    data: { name: `Compact assets ${stamp}` },
  });
  expect(assetSetResponse.ok()).toBeTruthy();
  const assetSet = (await assetSetResponse.json()).data;
  const access = await request.put(`/api/v2/asset-sets/${assetSet.id}/portal-access`, {
    headers,
    data: { enabled: true },
  });
  expect(access.ok()).toBeTruthy();
  const itemTypes = (await (await request.get('/api/v2/item-types')).json()).data;
  const reportResponse = await request.post(`/api/channels/${channel.channelId}/asset-reports`, {
    headers,
    data: {
      name: 'Configured report',
      description: 'Compact report adapter',
      asset_set_id: assetSet.id,
      cql_query: 'title ~ "compact"',
      icon: 'Table2',
      column_config: ['title'],
      run_mode: 'form',
      item_type_id: itemTypes[0].id,
      workspace_id: channel.workspaceId,
      config: JSON.stringify({
        submit_button_text: 'Run compact report',
        success_message: 'Report complete',
      }),
    },
  });
  expect(reportResponse.ok(), await reportResponse.text()).toBeTruthy();
  const report = await reportResponse.json();
  const config = await request.put(`/api/channels/${channel.channelId}/config`, {
    headers,
    data: {
      config: {
        portal_sections: [
          {
            id: 'reports',
            title: 'Reports',
            display_order: 0,
            request_type_ids: [],
            asset_report_ids: [report.id],
          },
        ],
      },
    },
  });
  expect(config.ok()).toBeTruthy();
  await compact(request, channel.channelId, 'asset-reports');
  await signIn(page, mail, slug, `compact-reports-${stamp}@windshift.test`);
  const approvals: string[] = [];
  page.on('request', (req) => {
    if (req.url().includes('/approvals/')) approvals.push(req.url());
  });
  await page.goto(`/portal/${slug}`);
  await page.locator(`#portal-asset-form-${report.id}`).click();
  await expect(page.locator('#portal-asset-report-form')).toBeVisible();
  await expect(page.getByTestId('portal-asset-report-form-submit')).toContainText(
    'Run compact report'
  );
  expect(approvals).toEqual([]);
  await page.keyboard.press('Escape');
  await page.getByTestId('customer-module-approvals').click();
  await expect(page.getByTestId('compact-module-approvals')).toContainText('Nothing to approve');
  expect(approvals.some((url) => url.includes('/approvals/mine'))).toBe(true);
});

for (const mode of ['manual', 'domain']) {
  test(`Compact ${mode}-restricted portal signs in and restores the form deep link`, async ({ page, request, mail }) => {
    mail.skipIfMissing();
    const stamp = Date.now();
    const slug = `compact-admission-${mode}-${stamp}`;
    const email = `admitted-${stamp}@windshift.test`;
    const channel = await createPortalChannel(request, { slug, name: 'Restricted Compact portal' });
    const form = await createSimpleRequestType(request, channel, { name: 'Restricted form' });
    await signIn(page, mail, slug, email);
    const configured = await request.put(`/api/channels/${channel.channelId}/config`, {
      headers,
      data: { config: { portal_registration_mode: mode === 'manual' ? 'manual' : 'open', portal_allowed_domains: mode === 'domain' ? ['windshift.test'] : [] } },
    });
    expect(configured.ok(), await configured.text()).toBeTruthy();
    await compact(request, channel.channelId, 'requests');
    await page.context().clearCookies();
    await page.goto(`/portal/${slug}/request/${form.id}`);
    // The compact shell keeps the deep link and shows the shared sign-in card.
    await expect(page.getByTestId('customer-sign-in-card')).toBeVisible();
    await expect(page.locator('#request-title')).toHaveCount(0);
    await page.locator('#portal-sign-in').click();
    await expect(page.getByTestId('portal-login-request-magic-link')).toBeVisible();
    await page.locator('#email').fill(email);
    const since = new Date();
    await page.getByTestId('portal-login-request-magic-link').click();
    await expect(page.getByTestId('portal-login-email-sent')).toBeVisible();
    const message = await mail.waitForLast({ to: email, subject: 'Sign in to your portal', since, timeoutMs: 5000 });
    const link = message.Text.match(/(https?:\/\/\S+\/portal\/\S+\/verify#token=[^\s>]+)/)?.[1];
    expect(link).toBeTruthy();
    await page.goto(link!.replace(/^https?:\/\/[^/]+/, process.env.BASE_ORIGIN || new URL(process.env.BASE_URL || 'http://localhost:8080').origin));
    await expect(page).toHaveURL(new RegExp(`/portal/${slug}/request/${form.id}$`));
    await expect(page.locator('#request-title')).toBeVisible();
    await expect(page.getByTestId('compact-sign-out')).toBeVisible();
    await page.reload();
    await expect(page.locator('#request-title')).toBeVisible();
  });
}
