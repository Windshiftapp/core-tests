import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures/context-path';

async function selectLocale(page: Page, locale: string) {
  await page.addInitScript((code) => {
    localStorage.setItem('windshift-locale', code);
    performance.setResourceTimingBufferSize(3000);
  }, locale);
  await page.route('**/api/auth/me', async (route) => {
    const response = await route.fetch();
    const session = await response.json();
    await route.fulfill({
      response,
      json: { ...session, user: { ...session.user, language: locale } },
    });
  });
}

test.use({ trace: 'on' });

for (const locale of ['en', 'de']) {
  test(`cold ${locale} desktop startup keeps optional editors lazy`, async ({ page }, testInfo) => {
    await selectLocale(page, locale);
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.goto('/');
    await expect(page.getByTestId('homepage')).toBeVisible();
    await expect.poll(() => page.evaluate(() => document.documentElement.lang)).toBe(locale);
    const resources = await page.evaluate(() =>
      performance.getEntriesByType('resource').map((entry) => {
        const resource = entry as PerformanceResourceTiming;
        return {
          path: new URL(resource.name).pathname,
          start: resource.startTime,
          end: resource.responseEnd,
          raw: resource.decodedBodySize,
          encoded: resource.encodedBodySize,
          transfer: resource.transferSize,
        };
      })
    );
    const unique = [...new Map(resources.map((entry) => [entry.path, entry])).values()];
    await testInfo.attach(`startup-${locale}.json`, {
      body: JSON.stringify(
        {
          locale,
          uniqueRaw: unique.reduce((total, entry) => total + entry.raw, 0),
          uniqueEncoded: unique.reduce((total, entry) => total + entry.encoded, 0),
          resources,
        },
        null,
        2
      ),
      contentType: 'application/json',
    });
    expect(errors).toEqual([]);
    expect(resources.filter((entry) => /\/milkdown-[^/]+\.(js|css)$/.test(entry.path))).toEqual([]);
  });
}

test('German catalog and setup begin while the English fallback is pending', async ({ page }) => {
  await selectLocale(page, 'de');
  let releaseFallback!: () => void;
  const gate = new Promise<void>((resolve) => {
    releaseFallback = resolve;
  });
  const english = /\/_app\/en-[^/]+\.js$/;
  const german = /\/_app\/de-[^/]+\.js$/;
  await page.route(english, async (route) => {
    await gate;
    await route.continue();
  });
  const fallbackRequested = page.waitForRequest(english);
  const selectedRequested = page.waitForRequest(german);
  const setupRequested = page.waitForRequest('**/api/setup/status');
  await page.goto('/', { waitUntil: 'commit' });
  try {
    await fallbackRequested;
    await Promise.all([selectedRequested, setupRequested]);
  } finally {
    releaseFallback();
  }
  await expect(page.getByTestId('homepage')).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.lang)).toBe('de');
});
