import { type BrowserContext, expect, type Page, test } from '../fixtures/context-path';
import { acquireGlobalLock } from '../fixtures/global-lock';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

async function installUSBAuthenticator(context: BrowserContext, page: Page) {
  const cdp = await context.newCDPSession(page);
  await cdp.send('WebAuthn.enable', { enableUI: false });
  await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'usb',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
}

async function passwordLogin(page: Page, username: string, password: string, enrollment: boolean) {
  await page.goto('/security');
  await expect(page.getByTestId('login-password-form')).toBeVisible();
  if (enrollment) {
    await expect(page.locator('#password')).toHaveCount(0);
    await page.getByTestId('login-enrollment').click();
  }
  await page.locator('#emailOrUsername').fill(username);
  await page.locator('#password').fill(password);
  await page.getByTestId('login-remember-me').click();
  await page.getByTestId('login-submit').click();
}

test.describe('mandatory passkey rollout', () => {
  // Both cases temporarily change the instance-wide authentication policy.
  test.describe.configure({ mode: 'default' });

  for (const policy of ['password_passkey_2fa', 'passkey_only']) {
    test(`${policy}: enroll a USB key, survive reload, and sign in again`, async ({
      browser,
      page,
      context,
      request,
    }, testInfo) => {
      const suffix = `rollout-${testInfo.workerIndex}-${Date.now()}`;
      const username = suffix;
      const password = 'Rollout-password-123!';
      const name = `USB ${suffix}`;
      const adminName = `Admin ${suffix}`;
      const priorPolicyResponse = await request.get('/api/admin/auth-policy');
      expect(priorPolicyResponse.status()).toBe(200);
      const priorPolicy = await priorPolicyResponse.json();
      const meResponse = await request.get('/api/auth/me');
      expect(meResponse.status()).toBe(200);
      const adminID = (await meResponse.json()).user.id;
      let userID: number | undefined;
      const userContext = await browser.newContext({ storageState: { cookies: [], origins: [] } });
      const abandonedContext = await browser.newContext({
        storageState: { cookies: [], origins: [] },
      });

      // The instance-wide auth policy is a global singleton. Hold the lock for
      // the whole test so a concurrent member-session test is not forced into
      // passkey enrollment while this policy is active.
      const release = await acquireGlobalLock('auth-policy');

      try {
        // Passkey-only policy requires administrators to have a usable key too.
        await installUSBAuthenticator(context, page);
        await page.goto('/security');
        await page.getByTestId('security-add-credential').click();
        await page.locator('#credential-name').fill(adminName);
        await page.getByTestId('security-register-credential').click();
        await expect(page.getByTestId('security-credential-name')).toContainText([adminName]);

        const invitationResponse = await request.post('/api/users/invite', {
          headers,
          data: {
            username,
            email: `${suffix}@example.test`,
            first_name: 'Passkey',
            last_name: 'User',
          },
        });
        expect(invitationResponse.status()).toBe(201);
        const invitation = await invitationResponse.json();
        userID = invitation.user.id;
        const accepted = await request.post('/api/auth/invitations/accept', {
          headers,
          data: { token: invitation.token, password },
        });
        expect(accepted.status()).toBe(200);
        const activated = await request.put('/api/admin/auth-policy', {
          headers,
          data: { policy, preview_mode: false },
        });
        expect(activated.status()).toBe(200);

        const abandonedPage = await abandonedContext.newPage();
        await passwordLogin(abandonedPage, username, password, policy === 'passkey_only');
        await expect(abandonedPage.getByTestId('passkey-enrollment')).toBeVisible();

        const userPage = await userContext.newPage();
        await installUSBAuthenticator(userContext, userPage);
        await passwordLogin(userPage, username, password, policy === 'passkey_only');
        await expect(userPage.getByTestId('passkey-enrollment')).toBeVisible();
        await userPage.reload();
        await expect(userPage.getByTestId('security-credential-modal')).toBeVisible();
        await expect(userPage.getByTestId('shell-bootstrap-error')).toHaveCount(0);
        await userPage.locator('#credential-name').fill(name);
        await userPage.getByTestId('security-register-credential').click();
        await expect(userPage.getByTestId('passkey-enrollment')).toHaveCount(0);
        await expect(userPage.getByTestId('security-credential-name')).toHaveText([name]);

        await abandonedPage.reload();
        await expect(abandonedPage.getByTestId('login-dialog')).toBeVisible();

        await userContext.clearCookies();
        await userPage.goto('/security');
        if (policy === 'password_passkey_2fa') {
          await expect(userPage.getByTestId('login-passkey')).toHaveCount(0);
          await userPage.evaluate(() => {
            const credentials = navigator.credentials;
            const get = credentials.get.bind(credentials);
            credentials.get = async () => {
              credentials.get = get;
              throw new DOMException('Prompt dismissed', 'NotAllowedError');
            };
          });
          let passwordRequests = 0;
          userPage.on('request', (req) => {
            if (req.url().endsWith('/api/auth/login')) passwordRequests++;
          });
          await userPage.locator('#emailOrUsername').fill(username);
          await userPage.locator('#password').fill(password);
          await userPage.getByTestId('login-submit').click();
          await expect(userPage.getByTestId('login-retry-passkey')).toBeEnabled();
          await expect(userPage.getByTestId('login-password-form')).toHaveCount(0);
          await userPage.getByTestId('login-retry-passkey').click();
          await expect(userPage.getByTestId('login-dialog')).toHaveCount(0);
          expect(passwordRequests).toBe(1);
        } else {
          // A resident credential identifies its owner without a username.
          await expect(userPage.locator('#emailOrUsername')).toHaveValue('');
          await expect(userPage.getByTestId('login-passkey')).toHaveText('Sign in with a passkey');
          await userPage.getByTestId('login-passkey').focus();
          await userPage.getByTestId('login-passkey').press('Enter');
        }
        await expect(userPage.getByTestId('login-dialog')).toHaveCount(0);
        await expect(userPage.getByTestId('security-credential-name')).toHaveText([name]);
        await userPage.reload();
        await expect(userPage.getByTestId('security-credential-name')).toHaveText([name]);
      } finally {
        await userContext.close();
        await abandonedContext.close();
        const restored = await request.put('/api/admin/auth-policy', {
          headers,
          data: { policy: priorPolicy.policy, preview_mode: priorPolicy.preview_mode },
        });
        expect(restored.status()).toBe(200);
        const credentialsResponse = await request.get(`/api/users/${adminID}/credentials`);
        expect(credentialsResponse.status()).toBe(200);
        for (const credential of await credentialsResponse.json()) {
          if (credential.credential_name === adminName) {
            const removed = await request.delete(
              `/api/users/${adminID}/credentials/${credential.id}`,
              { headers }
            );
            expect(removed.status()).toBe(204);
          }
        }
        if (userID !== undefined) {
          const removed = await request.delete(`/api/users/${userID}`, { headers });
          expect(removed.status()).toBe(204);
        }
        await release();
      }
    });
  }
});
