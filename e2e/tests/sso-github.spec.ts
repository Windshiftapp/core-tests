import { randomUUID } from 'node:crypto';
import { expect, externalPath, test } from '../fixtures/context-path';

const SEC_FETCH = { 'Sec-Fetch-Site': 'same-origin' };

test('GitHub provider settings persist and the branded login button starts a bound OAuth flow', async ({
  page,
  request,
  browser,
}) => {
  const slug = `github-${randomUUID().slice(0, 8)}`;
  const name = `GitHub ${slug}`;
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  let providerID: number | undefined;

  try {
    await page.goto('/admin/sso');
    await expect
      .poll(() =>
        page
          .getByTestId('sso-add-provider')
          .evaluate((el) => el.querySelector('kbd')?.textContent?.trim())
      )
      .toBe('A');
    await page.getByTestId('sso-add-provider').click();
    await expect(page.getByTestId('sso-provider-form')).toBeVisible();
    await page.locator('#sso-provider-type').click();
    await page.locator('#sso-provider-type-option-github').click();
    await expect(page.locator('#issuer_url')).toHaveCount(0);
    await expect(page.locator('#scopes')).toHaveCount(0);
    await page.locator('#name').fill(name);
    await page.locator('#slug').fill(slug);
    await page.locator('#client_id').fill('github-browser-client');
    await page.locator('#client_secret').fill('github-browser-secret');
    await page.locator('#github_organization').fill(' Windshiftapp ');
    await page.getByTestId('sso-provider-signup').click();
    await expect(page.getByTestId('sso-callback-url')).toContainText(`/api/sso/callback/${slug}`);
    await page.getByTestId('sso-provider-save').click();
    await expect(page.getByTestId(`sso-provider-${slug}`)).toContainText(name);
    await expect(page.getByTestId('sso-github-organization-summary')).toContainText('Windshiftapp');

    await page.reload();
    await page.getByTestId(`sso-edit-${slug}`).click();
    await expect(page.locator('#github_organization')).toHaveValue('Windshiftapp');
    await expect(page.locator('#client_id')).toHaveValue('github-browser-client');
    await expect(page.locator('#client_secret')).toHaveValue('');
    await expect(page.getByTestId('sso-provider-signup-input')).toBeChecked();
    await page.locator('#github_organization').fill('');
    await page.getByTestId('sso-provider-signup').click();
    await page.getByTestId('sso-provider-save').click();
    await expect(page.getByTestId('sso-provider-form')).toHaveCount(0);
    await page.reload();
    await page.getByTestId(`sso-edit-${slug}`).click();
    await expect(page.locator('#github_organization')).toHaveValue('');
    await expect(page.getByTestId('sso-provider-signup-input')).not.toBeChecked();

    const login = await context.newPage();
    await login.goto(externalPath('/admin/sso'));
    await expect(login.getByTestId('login-dialog')).toBeVisible();
    await expect(login.getByTestId('sso-add-provider')).toHaveCount(0);
    const button = login.getByTestId('login-sso');
    await expect(button).toContainText(name);
    await expect(login.getByTestId('login-github-icon')).toBeVisible();

    let authorizationURL: URL | undefined;
    await context.route('https://github.com/login/oauth/authorize**', async (route) => {
      authorizationURL = new URL(route.request().url());
      const redirectURI = authorizationURL.searchParams.get('redirect_uri');
      const state = authorizationURL.searchParams.get('state');
      if (!redirectURI || !state)
        throw new Error('GitHub authorization URL is missing callback or state');
      const callback = new URL(redirectURI);
      callback.searchParams.set('state', state);
      callback.searchParams.set('error', 'access_denied');
      await route.fulfill({ status: 302, headers: { location: callback.toString() } });
    });
    await button.click();
    await expect(login.getByTestId('login-sso-error')).toContainText(
      'GitHub sign-in was denied. Please try again.'
    );
    expect(authorizationURL?.searchParams.get('scope')).toBe('read:user user:email');
    expect(authorizationURL?.searchParams.get('code_challenge_method')).toBe('S256');
    expect(authorizationURL?.searchParams.get('code_challenge')).toHaveLength(43);

    await login.goto(
      externalPath(
        `/api/sso/callback/${slug}?state=${authorizationURL?.searchParams.get('state')}&code=replayed`
      )
    );
    await expect(login.getByTestId('login-sso-error')).toContainText(
      'Login session expired. Please try signing in again.'
    );
  } finally {
    await context.close();
    // Discover the ID only for cleanup; persistence is asserted through the UI above.
    const response = await request.get('/api/sso/providers', { headers: SEC_FETCH });
    expect(response.status(), 'provider cleanup lookup').toBe(200);
    const providers = (await response.json()) as Array<{ id: number; slug: string }>;
    providerID = providers.find((provider) => provider.slug === slug)?.id;
    if (providerID !== undefined) {
      const removed = await request.delete(`/api/sso/providers/${providerID}`, {
        headers: SEC_FETCH,
      });
      expect(removed.status(), 'provider cleanup').toBe(204);
    }
  }
});
