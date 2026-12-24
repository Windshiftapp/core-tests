import { test, expect } from '../fixtures/errors';
import { createWorkspaceViaAPI, createItemViaAPI, updateItemViaAPI } from '../fixtures/api-helpers';

test('hidden item views defer SSE reads and show the latest value once visible (WI-2126)', async ({
  page,
  request,
  allowConsoleError,
}, testInfo) => {
  allowConsoleError(/\/api\/items\/\d+\/recurrence/);
  const stamp = `${Date.now()}${testInfo.workerIndex}${testInfo.repeatEachIndex}`;
  const workspace = await createWorkspaceViaAPI(request, {
    name: `background-sync-${stamp}`,
    key: `BGS${stamp.slice(-6)}`,
    description: 'Hidden-view SSE recovery regression',
  });
  try {
    const item = await createItemViaAPI(request, workspace.id, { title: `Original ${stamp}` });
    await page.addInitScript(() => {
      const OriginalEventSource = window.EventSource;
      const state = window as typeof window & { backgroundChangeFrames: number };
      state.backgroundChangeFrames = 0;
      window.EventSource = class extends OriginalEventSource {
        constructor(url: string | URL, options?: EventSourceInit) {
          super(url, options);
          this.addEventListener('changed', () => {
            state.backgroundChangeFrames++;
          });
        }
      };
    });
    await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
    const detail = page.getByTestId('item-detail');
    const title = page.getByTestId('item-title-edit');
    await expect(detail).toHaveAttribute('data-live-updates', 'connected');
    await expect(title).toHaveText(`Original ${stamp}`);
    await page.clock.install();

    let summaryReads = 0;
    page.on('request', (read) => {
      if (new URL(read.url()).pathname === `/api/v2/items/${item.id}/detail-summary`)
        summaryReads++;
    });
    // Simulate visibility deterministically without depending on headed-window focus.
    await page.evaluate(() => {
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
      Object.defineProperty(document, 'visibilityState', {
        configurable: true,
        get: () => 'hidden',
      });
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await updateItemViaAPI(request, item.id, { title: `Latest ${stamp}` });
    await expect
      .poll(() =>
        page.evaluate(
          () =>
            (window as typeof window & { backgroundChangeFrames: number }).backgroundChangeFrames
        )
      )
      .toBeGreaterThan(0);
    await page.clock.runFor(1000);
    await expect(title).toHaveText(`Original ${stamp}`);
    expect(summaryReads).toBe(0);
    await expect(detail).toHaveAttribute('data-live-updates', 'connected');

    await page.evaluate(() => {
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => false });
      Object.defineProperty(document, 'visibilityState', {
        configurable: true,
        get: () => 'visible',
      });
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await page.clock.runFor(1000);
    await expect(title).toHaveText(`Latest ${stamp}`);
    expect(summaryReads).toBe(1);
  } finally {
    await page.goto('about:blank');
    await request.delete(`/api/v2/workspaces/${workspace.id}`);
  }
});
