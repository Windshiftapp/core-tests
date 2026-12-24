import { randomUUID } from 'node:crypto';
import { expect, externalPath } from '../fixtures/context-path';
import { test } from '../fixtures/mail';
import { createPortalChannel, createPortalCustomer } from '../helpers/portal-setup';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

test('board customer access persists, gates anonymous, and lets staff read internally', async ({ page, request, browser }) => {
  const suffix = randomUUID().slice(0, 8);
  const workspaceResponse = await request.post('/api/v2/workspaces', { headers, data: { name: `Customers ${suffix}`, key: `C${suffix.slice(0,5).toUpperCase()}` } });
  expect(workspaceResponse.status()).toBe(201);
  const { data: workspace } = await workspaceResponse.json();
  let collectionID: number | undefined;
  const anonymous = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  try {
    const created = await request.post('/api/v2/collections', { headers, data: {
      name: `Customer board ${suffix}`, workspace_id: workspace.id, ql_query: `workspace_id = ${workspace.id}`, is_public: true, public_slug: `customer-${suffix}`,
    } });
    expect(created.status()).toBe(201);
    const { data: collection } = await created.json();
    collectionID = collection.id;
    await page.goto(`/collections/${collection.id}`);
    await page.getByTestId('public-board-button').click();
    await page.locator('#customer-policy-mode').click();
    await page.getByTestId('customer-policy-mode-option').nth(1).click();
    await page.getByTestId('public-board-save').click();
    await expect(page.getByTestId('public-board-save')).toBeHidden();
    await page.reload();
    await page.getByTestId('public-board-button').click();
    await expect(page.locator('#customer-policy-mode')).toContainText('Selected Windshift customer organisations');
    await page.goto(`/board/customer-${suffix}`);
    // Staff read restricted boards through the internal collection/workspace
    // authorization instead of the customer sign-in card.
    await expect(page.getByTestId('customer-sign-in-card')).toHaveCount(0);
    await expect(page.getByTestId('public-board-page')).toBeVisible();
    const visitor = await anonymous.newPage();
    await visitor.goto(externalPath(`/board/customer-${suffix}`));
    await expect(visitor.getByTestId('customer-sign-in-card')).toBeVisible();
    await visitor.locator('#portal-sign-in').click();
    await expect(visitor.locator('#email')).toBeVisible();
    // Dismissing and refreshing must not reopen the modal.
    await visitor.keyboard.press('Escape');
    await expect(visitor.locator('#email')).toHaveCount(0);
    await visitor.reload();
    await expect(visitor.getByTestId('customer-sign-in-card')).toBeVisible();
    await expect(visitor.locator('#email')).toHaveCount(0);
    await visitor.locator('#portal-sign-in').click();
    await visitor.locator('#email').fill(`unknown-${suffix}@example.com`);
    await visitor.getByTestId('portal-login-request-magic-link').click();
    await expect(visitor.getByTestId('portal-login-email-sent')).toBeVisible();
  } finally {
    await anonymous.close();
    if (collectionID) await request.delete(`/api/v2/collections/${collectionID}`, { headers });
    await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
  }
});

test('board email login is customer-only, resource-bound, and rechecks current policy', async ({ request, browser, mail }) => {
  mail.skipIfMissing();
  const suffix = randomUUID().slice(0,8);
  const email = `board-${suffix}@example.com`;
  const orgResponse = await request.post('/api/customer-organisations', { headers, data: { name: `Board customers ${suffix}` } });
  expect(orgResponse.status()).toBe(201);
  const org = await orgResponse.json();
  const customer = await createPortalCustomer(request, { name: 'Board customer', email, organisationId: org.id });
  const workspaceResponse = await request.post('/api/v2/workspaces', { headers, data: { name: `Email board ${suffix}`, key: `E${suffix.slice(0,5).toUpperCase()}` } });
  expect(workspaceResponse.status()).toBe(201);
  const { data: workspace } = await workspaceResponse.json();
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  const collections: number[] = [];
  try {
    for (const slug of [`email-${suffix}`, `other-${suffix}`]) {
      const response = await request.post('/api/v2/collections', { headers, data: { name: `Board ${slug}`, workspace_id: workspace.id, ql_query: `workspace_id = ${workspace.id}`, is_public: true, public_slug: slug } });
      expect(response.status()).toBe(201);
      const { data: collection } = await response.json();
      collections.push(collection.id);
      const policy = await request.put(`/api/v2/customer-access/board/${collection.id}/policy`, { headers, data: { mode: 'organisations', organisation_ids: [org.id] } });
      expect(policy.status()).toBe(200);
    }
    const visitor = await context.newPage();
    await visitor.goto(externalPath(`/board/email-${suffix}`));
    await visitor.locator('#portal-sign-in').click();
    await visitor.locator('#email').fill(email);
    await visitor.getByTestId('portal-login-request-magic-link').click();
    await expect(visitor.getByTestId('portal-login-email-sent')).toBeVisible();
    const message = await mail.waitForLast({ to: email });
    const match = message.Text.match(/https?:\/\/\S+\/board\/[^\s>]+#customer_token=[^\s>]+/);
    expect(match, `missing board sign-in URL in ${message.Text}`).toBeTruthy();
    if (!match) throw new Error('Missing board sign-in URL');
    const link = new URL(match[0]);
    await visitor.goto(externalPath(link.pathname + link.hash));
    await expect(visitor.getByTestId('public-board-page')).toContainText(`Board email-${suffix}`);
    await expect(visitor.getByTestId('customer-board-logout')).toBeVisible();
    await visitor.goto(externalPath(`/board/other-${suffix}`));
    await expect(visitor.getByTestId('customer-sign-in-card')).toBeVisible();
    await visitor.goto(externalPath('/admin/sso'));
    await expect(visitor.getByTestId('login-dialog')).toBeVisible();
    const policy = await request.put(`/api/v2/customer-access/board/${collections[0]}/policy`, { headers, data: { mode: 'organisations', organisation_ids: [] } });
    expect(policy.status()).toBe(200);
    await visitor.goto(externalPath(`/board/email-${suffix}`));
    await expect(visitor.getByTestId('customer-sign-in-card')).toBeVisible();
    await expect(visitor.getByTestId('public-board-card-title')).toHaveCount(0);
  } finally {
    await context.close();
    for (const id of collections) await request.delete(`/api/v2/collections/${id}`, { headers });
    await request.delete(`/api/portal-customers/${customer.id}`, { headers });
    await request.delete(`/api/customer-organisations/${org.id}`, { headers });
    await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
  }
});

test('restricted portal email login works and organisation removal revokes admission', async ({ request, browser, mail }) => {
  mail.skipIfMissing();
  const suffix = randomUUID().slice(0,8);
  const email = `portal-${suffix}@example.com`;
  const orgResponse = await request.post('/api/customer-organisations', { headers, data: { name: `Portal customers ${suffix}` } });
  expect(orgResponse.status()).toBe(201);
  const org = await orgResponse.json();
  const customer = await createPortalCustomer(request, { name: 'Portal customer', email, organisationId: org.id });
  const portal = await createPortalChannel(request, { slug: `restricted-${suffix}`, name: `Restricted portal ${suffix}` });
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  try {
    const policy = await request.put(`/api/v2/customer-access/portal/${portal.channelId}/policy`, { headers, data: { mode: 'organisations', organisation_ids: [org.id] } });
    expect(policy.status()).toBe(200);
    const visitor = await context.newPage();
    await visitor.goto(externalPath(`/portal/${portal.slug}`));
    // Anonymous visitors get the branded portal shell, not a separate
    // customer sign-in page. The shared sign-in card opens the login modal.
    await expect(visitor.getByTestId('customer-login')).toHaveCount(0);
    await visitor.locator('#portal-sign-in').click();
    await visitor.locator('#email').fill(email);
    await visitor.getByTestId('portal-login-request-magic-link').click();
    const message = await mail.waitForLast({ to: email });
    const match = message.Text.match(/https?:\/\/\S+\/portal\/[^\s>]+\/verify#token=[^\s>]+/);
    expect(match).toBeTruthy();
    if (!match) throw new Error('Missing portal sign-in URL');
    const link = new URL(match[0]);
    await visitor.goto(externalPath(link.pathname + link.hash));
    await expect(visitor.getByTestId('portal-user-avatar-fallback')).toBeVisible();
    const remove = await request.put(`/api/portal-customers/${customer.id}/organisation`, { headers, data: { customer_organisation_id: null } });
    expect(remove.status()).toBe(200);
    await visitor.reload();
    await expect(visitor.getByTestId('portal-user-avatar-fallback')).toHaveCount(0);
    await expect(visitor.locator('#portal-sign-in')).toBeVisible();
  } finally {
    await context.close();
    await request.delete(`/api/channels/${portal.channelId}`, { headers });
    await request.delete(`/api/portal-customers/${customer.id}`, { headers });
    await request.delete(`/api/customer-organisations/${org.id}`, { headers });
    await request.delete(`/api/v2/workspaces/${portal.workspaceId}`, { headers });
  }
});

test('customer GitHub settings persist and OAuth denial returns to the board', async ({ page, request, browser }) => {
  const suffix = randomUUID().slice(0,8);
  const slug = `github-customer-${suffix}`;
  const orgResponse = await request.post('/api/customer-organisations', { headers, data: { name: `GitHub customers ${suffix}` } });
  expect(orgResponse.status()).toBe(201);
  const org = await orgResponse.json();
  const workspaceResponse = await request.post('/api/v2/workspaces', { headers, data: { name: `GitHub board ${suffix}`, key: `G${suffix.slice(0,5).toUpperCase()}` } });
  expect(workspaceResponse.status()).toBe(201);
  const { data: workspace } = await workspaceResponse.json();
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  let collectionID: number | undefined;
  let providerID: number | undefined;
  try {
    await page.goto('/admin/sso');
    await page.getByTestId('sso-add-provider').click();
    await page.locator('#sso-provider-type').click();
    await page.locator('#sso-provider-type-option-github').click();
    await page.locator('#slug').fill(slug);
    await page.locator('#name').fill(`GitHub customers ${suffix}`);
    await page.locator('#client_id').fill('customer-client');
    await page.locator('#client_secret').fill('customer-secret');
    await page.locator('#sso-account-type').click();
    await page.getByTestId('sso-account-type-option').nth(1).click();
    await page.locator('#sso-customer-organisation').click();
    await page.getByTestId(`sso-customer-organisation-option-${org.id}`).click();
    await page.getByTestId('sso-provider-signup').click();
    const saved = page.waitForResponse(response => response.request().method() === 'POST' && response.url().endsWith('/api/sso/providers'));
    await page.getByTestId('sso-provider-save').click();
    providerID = (await (await saved).json()).id;
    await expect(page.getByTestId(`sso-provider-${slug}`)).toBeVisible();
    await page.reload();
    await page.getByTestId(`sso-edit-${slug}`).click();
    await expect(page.locator('#sso-account-type')).toBeDisabled();
    await expect(page.locator('#sso-customer-organisation')).toBeDisabled();
    await expect(page.locator('#sso-customer-organisation')).toHaveValue(`GitHub customers ${suffix}`);
    const created = await request.post('/api/v2/collections', { headers, data: { name: `GitHub board ${suffix}`, workspace_id: workspace.id, ql_query: `workspace_id = ${workspace.id}`, is_public: true, public_slug: slug } });
    expect(created.status()).toBe(201);
    const { data: collection } = await created.json();
    collectionID = collection.id;
    const policy = await request.put(`/api/v2/customer-access/board/${collectionID}/policy`, { headers, data: { mode: 'organisations', organisation_ids: [org.id] } });
    expect(policy.status()).toBe(200);
    const visitor = await context.newPage();
    await context.route('https://github.com/login/oauth/authorize**', async route => {
      const authURL = new URL(route.request().url());
      const redirectURI = authURL.searchParams.get('redirect_uri');
      const state = authURL.searchParams.get('state');
      if (!redirectURI || !state) throw new Error('Missing OAuth redirect or state');
      const callback = new URL(redirectURI);
      callback.searchParams.set('state', state);
      callback.searchParams.set('error', 'access_denied');
      await route.fulfill({ status: 302, headers: { location: callback.toString() } });
    });
    await visitor.goto(externalPath(`/board/${slug}`));
    await visitor.locator('#portal-sign-in').click();
    await visitor.getByTestId(`customer-github-${slug}`).click();
    await expect(visitor).toHaveURL(new RegExp(`/board/${slug}\\?customer_login_error=`));
    await expect(visitor.getByTestId('customer-login-error')).toContainText('GitHub sign-in was denied');
    await expect(visitor.getByTestId('login-dialog')).toHaveCount(0);
    await visitor.goto(externalPath('/admin/sso'));
    await expect(visitor.getByTestId('login-dialog')).toBeVisible();
    await expect(visitor.getByTestId('login-sso')).toHaveCount(0);
  } finally {
    await context.close();
    if (providerID) await request.delete(`/api/sso/providers/${providerID}`, { headers });
    if (collectionID) await request.delete(`/api/v2/collections/${collectionID}`, { headers });
    await request.delete(`/api/customer-organisations/${org.id}`, { headers });
    await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
  }
});
