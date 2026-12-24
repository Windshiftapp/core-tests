import { expect, test } from '../fixtures/context-path';

test('a failed terminal import leaves the shell usable and recovers by reloading', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('windshift-terminal-visible', 'true');
  });
  const terminalChunk = /\/TerminalPanel-[^/]+\.js$/;
  await page.route(terminalChunk, (route) => route.abort('failed'));

  await page.goto('/admin/security', { waitUntil: 'commit' });

  const errorState = page.getByTestId('root-view-error');
  await expect(errorState).toBeVisible();
  await expect(errorState).toContainText('Failed to load');

  // One failed panel must not take the rest of the shell with it.
  await page.locator('#admin-navigation-item-users').click();
  await expect(page).toHaveURL(/\/admin\/users$/);
  await expect(errorState).toBeVisible();

  // A browser keeps the failed module fetch, so retrying the import in place
  // cannot recover; the reload has to carry the user's route with it.
  await page.unroute(terminalChunk);
  let documents = 0;
  page.on('request', (request) => {
    if (request.resourceType() === 'document') documents += 1;
  });
  const beforeReload = documents;

  await page.getByTestId('root-view-reload').click();

  await expect.poll(() => documents).toBeGreaterThan(beforeReload);
  await expect(page).toHaveURL(/\/admin\/users$/);
  await expect(errorState).toBeHidden();
});
