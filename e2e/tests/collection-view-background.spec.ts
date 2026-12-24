import {
  authenticateAdminRequest,
  createItemViaAPI,
  createWorkspaceViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

test('list groups use table text colors over a workspace gradient', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace());
  try {
    const layout = await request.put(`/api/workspaces/${workspace.id}/homepage/layout`, {
      headers,
      data: { sections: [], widgets: [], gradient: 3, applyToAllViews: true },
    });
    expect(layout.status()).toBe(200);
    const item = await createItemViaAPI(request, workspace.id, { title: 'Grouped item' });
    await page.goto(`/workspaces/${workspace.id}/list`);
    await expect(page.getByTestId('main-content-background')).toHaveCSS(
      'background-image',
      /linear-gradient/
    );
    await page.getByTestId('list-group-selector').click();
    await page.getByTestId('list-group-by-system-priority').click();
    const toggle = page.getByTestId(/^list-group-system:priority:.*-toggle$/);
    await toggle.hover();
    const headerColor = await page
      .getByTestId('list-sort-title')
      .evaluate((element) => getComputedStyle(element).color);
    const keyColor = await page
      .getByTestId(`list-cell-key-${item.id}`)
      .evaluate((element) => getComputedStyle(element).color);
    await expect(toggle).toHaveCSS('color', headerColor);
    await expect(toggle.getByTestId('list-group-count')).toHaveCSS('color', keyColor);
  } finally {
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })).status()).toBe(
      204
    );
  }
});

for (const appearance of ['gradient', 'image'] as const) {
  test(`keeps the ${appearance} painted while collection views are loading`, async ({
    page,
    request,
  }) => {
    await authenticateAdminRequest(request);
    const workspace = await createWorkspaceViaAPI(request, generateWorkspace());
    try {
      // Homepage appearance is an existing session-only settings surface.
      const layout = await request.put(`/api/workspaces/${workspace.id}/homepage/layout`, {
        headers,
        data: {
          sections: [],
          widgets: [],
          gradient: 3,
          applyToAllViews: true,
          backgroundImageUrl: appearance === 'image' ? '/apple-touch-icon.png' : '',
        },
      });
      expect(layout.status()).toBe(200);
      const item = await createItemViaAPI(request, workspace.id, {
        title: 'Persistent appearance card',
      });
      await page.goto(`/workspaces/${workspace.id}/board`);
      await expect(page.getByTestId(`board-item-${item.id}`)).toBeVisible();
      // Collection views suppress their own paint and share the shell pane's
      // stationary background (WI-2515), so the appearance survives route swaps.
      expect(
        await page
          .getByTestId('collection-board-background')
          .evaluate((element) => getComputedStyle(element).backgroundImage)
      ).toBe('none');
      const paint = page.getByTestId('main-content-background');
      const background = await paint.evaluate(
        (element) => getComputedStyle(element).backgroundImage
      );
      expect(background).toContain(
        appearance === 'image' ? 'apple-touch-icon.png' : 'linear-gradient'
      );
      // The pane never scrolls, so the image must not be viewport-fixed: a fixed
      // attachment on the scroll surface repaints it on every scroll frame.
      expect(
        await paint.evaluate((element) => getComputedStyle(element).backgroundAttachment)
      ).not.toContain('fixed');
      const shell = page.getByTestId('main-content-scroll');
      const originalShell = await shell.elementHandle();
      const originalPaint = await paint.elementHandle();
      const metadataRequests: string[] = [];
      page.on('request', (request) => {
        const path = new URL(request.url()).pathname;
        if (
          path === `/api/workspaces/${workspace.id}/bootstrap` ||
          path === `/api/workspaces/${workspace.id}/homepage/layout`
        )
          metadataRequests.push(path);
      });

      for (const view of ['tree', 'board', 'list', 'board']) {
        let signalStarted!: () => void;
        let release!: () => void;
        const started = new Promise<void>((resolve) => {
          signalStarted = resolve;
        });
        const released = new Promise<void>((resolve) => {
          release = resolve;
        });
        let held = false;
        await page.route('**/api/v2/items?**', async (route) => {
          const url = new URL(route.request().url());
          if (!held && url.searchParams.get('workspace_id') === String(workspace.id)) {
            held = true;
            signalStarted();
            await released;
          }
          await route.continue();
        });
        try {
          await page.getByTestId(`workspace-nav-${view}`).click();
          await started;
          // Prove the appearance survives a paint while the target query is held.
          await page.evaluate(
            () =>
              new Promise<void>((resolve) =>
                requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
              )
          );
          expect(await paint.evaluate((element) => getComputedStyle(element).backgroundImage)).toBe(
            background
          );
          expect(
            await shell.evaluate((element, original) => element === original, originalShell)
          ).toBe(true);
          expect(
            await paint.evaluate((element, original) => element === original, originalPaint)
          ).toBe(true);
        } finally {
          release();
          await page.unrouteAll({ behavior: 'wait' });
        }
        const root = page.getByTestId(view === 'board' ? 'board-view' : `${view}-view`);
        await expect(root).toBeVisible();
        await expect(root).toContainText(item.title);
        expect(await paint.evaluate((element) => getComputedStyle(element).backgroundImage)).toBe(
          background
        );
      }
      // Route identities intentionally refresh workspace projections on entry.
      // Each view must use one aggregate bootstrap, not separate layout reads.
      expect(metadataRequests).toEqual(Array(4).fill(`/api/workspaces/${workspace.id}/bootstrap`));
      await originalShell?.dispose();
      await originalPaint?.dispose();
    } finally {
      expect(
        (await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })).status()
      ).toBe(204);
    }
  });
}
