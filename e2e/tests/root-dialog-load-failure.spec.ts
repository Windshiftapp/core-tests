import { expect, test } from '../fixtures/context-path';

// The sign-in dialog is a lazily imported chunk, so a deploy (or a dropped
// connection) can leave the app unable to render its only recovery path. The
// error card must offer a reload that actually fetches the chunk again.
test.describe('Root dialog chunk load failure', () => {
  test.use({ storageState: { cookies: [], origins: [] } });

  test('offers a page reload that recovers a failed sign-in chunk', async ({ page }) => {
    const dialogChunk = /\/LoginDialog-[^/]+\.js$/;
    await page.route(dialogChunk, (route) => route.abort('failed'));

    let documents = 0;
    page.on('request', (request) => {
      if (request.resourceType() === 'document') documents += 1;
    });

    await page.goto('/');

    const errorCard = page.getByTestId('root-dialog-error');
    await expect(errorCard).toBeVisible();
    await expect(errorCard).toContainText('Failed to load');

    // While the chunk stays blocked, reloading proves the reload happened and
    // still leaves the user with the recovery card instead of a blank page.
    const beforeBlockedReload = documents;
    await page.getByTestId('root-dialog-reload').click();
    await expect.poll(() => documents).toBeGreaterThan(beforeBlockedReload);
    await expect(errorCard).toBeVisible();

    // With the chunk reachable again, the same reload lands on the sign-in form.
    await page.unroute(dialogChunk);
    const beforeRecovery = documents;
    await page.getByTestId('root-dialog-reload').click();

    await expect.poll(() => documents).toBeGreaterThan(beforeRecovery);
    await expect(page.locator('#emailOrUsername')).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId('root-dialog-error')).toBeHidden();
  });
});
