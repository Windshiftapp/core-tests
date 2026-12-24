import { randomUUID } from 'node:crypto';
import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('anonymous board displays settings-only columns and usable cards across themes and mobile', async ({
  request,
  browser,
}, testInfo) => {
  const slug = `public-display-${randomUUID()}`;
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace(slug));
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  const context = await browser.newContext({
    baseURL: process.env.BASE_URL || 'http://localhost:8080',
    storageState: { cookies: [], origins: [] },
    colorScheme: 'light',
    viewport: { width: 1280, height: 900 },
  });
  let collectionID: number | undefined;
  try {
    const title = 'Honor configured user timezone in temporal presentation and date bucketing';
    await createItemViaAPI(request, workspace.id, { title });
    await createItemViaAPI(request, workspace.id, { title: 'GitLab Integration' });
    const created = await request.post('/api/v2/collections', {
      headers,
      data: {
        name: 'Public display board',
        workspace_id: workspace.id,
        ql_query: `workspace_id = ${workspace.id}`,
        is_public: true,
        public_slug: slug,
      },
    });
    expect(created.status()).toBe(201);
    collectionID = (await created.json()).data.id;
    const saved = await request.put(`/api/v2/collections/${collectionID}/board-configuration`, {
      headers,
      data: {
        columns: [],
        card_fields: ['title', 'priority', 'status'].map((field_identifier, display_order) => ({
          field_identifier,
          field_type: 'system',
          display_order,
        })),
      },
    });
    expect(saved.status()).toBe(200);

    const page = await context.newPage();
    await page.goto(`/board/${slug}`);
    const board = page.getByTestId('public-board-page');
    const cards = page.getByTestId('public-board-card');
    await expect(board).toHaveAttribute('data-ready', 'true');
    await expect(page.getByTestId('public-board-card-title')).toHaveText([
      'GitLab Integration',
      title,
    ]);
    await expect(cards).toHaveCount(2);

    for (const mode of ['light', 'dark', 'mobile']) {
      if (mode === 'dark') await page.getByTestId('public-board-theme-toggle').click();
      if (mode === 'mobile') await page.setViewportSize({ width: 390, height: 844 });
      await expect
        .poll(() => page.evaluate(() => document.documentElement.dataset.colorMode))
        .toBe(mode === 'light' ? 'light' : 'dark');
      await expect(cards.first()).toBeVisible();
      await cards.first().hover();
      for (const column of await page.getByTestId('public-board-column').all()) {
        const bounds = await column.boundingBox();
        expect(bounds).not.toBeNull();
        if (!bounds) throw new Error('Column is not visible');
        // The column card carries the internal board's colored top rule and
        // raised surface, so the top of the column is never a bare edge.
        const columnStyle = await column.evaluate((el) => {
          const card = el.firstElementChild;
          if (!card) return null;
          const styles = getComputedStyle(card);
          return { borderTopWidth: styles.borderTopWidth, boxShadow: styles.boxShadow };
        });
        expect(columnStyle?.borderTopWidth).toBe('4px');
        expect(columnStyle?.boxShadow).not.toBe('none');
        for (const card of await column.getByTestId('public-board-card').all()) {
          const cardBounds = await card.boundingBox();
          expect(cardBounds).not.toBeNull();
          if (!cardBounds) throw new Error('Card is not visible');
          expect(cardBounds.x).toBeGreaterThan(bounds.x);
          expect(cardBounds.x + cardBounds.width).toBeLessThan(bounds.x + bounds.width);
          expect(cardBounds.y + cardBounds.height).toBeLessThan(bounds.y + bounds.height);
        }
      }
      if (mode === 'mobile') {
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
          390
        );
      }
      await testInfo.attach(`public-board-${mode}`, {
        body: await page.screenshot({ fullPage: true, animations: 'disabled' }),
        contentType: 'image/png',
      });
    }

    await cards.first().focus();
    await page.keyboard.press('Enter');
    await expect(page.getByTestId('public-board-item-detail')).toContainText('GitLab Integration');
  } finally {
    await context.close();
    if (collectionID) await request.delete(`/api/v2/collections/${collectionID}`, { headers });
    await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
  }
});
