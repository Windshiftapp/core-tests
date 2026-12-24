import {
  authenticateAdminRequest,
  createItemViaAPI,
  createWorkspaceViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';
import { preferenceSave } from '../helpers/preferences';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

for (const size of [500, 1000]) {
  test(`large board shares visible ordering across sorting, lanes and keyboard (${size})`, async ({
    page,
    request,
  }, testInfo) => {
    // The API fixture deliberately creates up to 1,000 real items.
    test.setTimeout(180_000);
    await authenticateAdminRequest(request);
    const workspace = await createWorkspaceViaAPI(request, generateWorkspace());
    const samples: Array<Record<string, number | string>> = [];
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('Performance.enable');
    await cdp.send('Profiler.enable');

    try {
      const statusesResponse = await request.get(`/api/v2/workspaces/${workspace.id}/statuses`, {
        headers,
      });
      expect(statusesResponse.status()).toBe(200);
      const statuses = (await statusesResponse.json()).data;
      const open = statuses.find((status: { name: string }) => status.name === 'Open');
      expect(open).toBeDefined();
      const milestones: number[] = [];
      for (let index = 0; index < 4; index++) {
        const response = await request.post(`/api/v2/workspaces/${workspace.id}/milestones`, {
          headers,
          data: { name: `Lane ${index}`, target_date: `2027-0${index + 1}-01` },
        });
        expect(response.status()).toBe(201);
        milestones.push((await response.json()).data.id);
      }

      const items: Array<{
        id: number;
        title: string;
        last_active_at: string;
        created_at: string;
      }> = [];
      for (let offset = 0; offset < size; offset += 10) {
        const create = (index: number) => {
          const position = offset + index;
          return createItemViaAPI(request, workspace.id, {
            title: `${position % 2 === 0 ? 'needle' : 'other'} ${String(position).padStart(4, '0')}`,
            status_id: open.id,
            milestone_ids: [milestones[position % milestones.length]],
          });
        };
        if (offset + 10 === size) {
          for (let index = 0; index < 10; index++) items.push(await create(index));
        } else {
          items.push(
            ...(await Promise.all(Array.from({ length: 10 }, (_, index) => create(index))))
          );
        }
      }

      const cards = page.getByTestId(/^board-item-\d+$/);
      const sort = async (mode: 'rank' | 'bubble') => {
        await page.getByTestId('board-sort-by-menu').click();
        const saved = preferenceSave(page);
        await page.getByTestId(`board-sort-${mode}`).click();
        await saved;
      };
      const measure = async (name: string, action: () => Promise<void>) => {
        const before = await cdp.send('Performance.getMetrics');
        const start = await page.evaluate(() => performance.timeOrigin + performance.now());
        await action();
        const elapsed =
          (await page.evaluate(() => performance.timeOrigin + performance.now())) - start;
        const after = await cdp.send('Performance.getMetrics');
        const values = (metrics: typeof before) =>
          Object.fromEntries(
            metrics.metrics.map(({ name, value }: { name: string; value: number }) => [name, value])
          );
        const a = values(before);
        const b = values(after);
        samples.push({
          name,
          size,
          elapsedMs: elapsed,
          scriptMs: (b.ScriptDuration - a.ScriptDuration) * 1000,
          taskMs: (b.TaskDuration - a.TaskDuration) * 1000,
          heapBytes: b.JSHeapUsedSize,
          nodes: b.Nodes,
        });
      };

      await cdp.send('Profiler.start');
      await measure('initial-rank', async () => {
        await page.goto(`/workspaces/${workspace.id}/board`);
        await expect(cards).toHaveCount(size);
      });
      const rankOrder = await cards.evaluateAll((elements) =>
        elements.map((element) => element.id || element.getAttribute('data-item-id'))
      );
      await measure('bubble', async () => {
        await sort('bubble');
        await expect(cards.first()).toHaveAttribute('data-item-id', String(items.at(-1)?.id));
      });
      const bubbleOrder = await cards.evaluateAll((elements) =>
        elements.map((element) => element.getAttribute('data-item-id'))
      );
      const first = page.getByTestId(`board-item-${bubbleOrder[0]}`);
      const second = page.getByTestId(`board-item-${bubbleOrder[1]}`);
      await measure('keyboard-and-selection', async () => {
        await first.focus();
        await first.press('ArrowDown');
        await expect(second).toBeFocused();
        await second.press('Space');
        await second.press('Shift+ArrowDown');
        const third = page.getByTestId(`board-item-${bubbleOrder[2]}`);
        await expect(third).toBeFocused();
        await third.press('Shift+ArrowDown');
        await expect(page.getByTestId('board-bulk-count')).toContainText('3');
        for (const id of bubbleOrder.slice(1, 4)) {
          await expect(page.getByTestId(`board-item-${id}`)).toHaveAttribute(
            'data-selected',
            'true'
          );
        }
        await page.getByTestId('board-bulk-done').click();
      });

      await measure('milestone-grouping', async () => {
        await page.getByTestId('board-group-by-menu').click();
        const saved = preferenceSave(page);
        await page.getByTestId('board-group-by-milestone').click();
        await saved;
        await expect(page.getByTestId(/^board-lane-milestone-/)).toHaveCount(4);
        for (const milestone of milestones) {
          await expect(
            page.getByTestId(`board-lane-milestone-${milestone}`).getByTestId(/^board-item-\d+$/)
          ).toHaveCount(size / 4);
        }
      });

      await measure('rank-grouped', async () => {
        await sort('rank');
        await expect(cards).toHaveCount(size);
        const ids = await cards.evaluateAll((elements) =>
          elements.map((element) => element.getAttribute('data-item-id'))
        );
        expect(new Set(ids)).toEqual(new Set(rankOrder));
      });

      await measure('server-filter', async () => {
        await page.getByTestId('board-search-input').fill('needle');
        await expect(cards).toHaveCount(100);
        await expect(cards.first()).toContainText('needle');
      });
      await measure('search-page-append', async () => {
        for (let loaded = 100; loaded < size / 2; loaded += 100) {
          await page.getByTestId('board-load-more').click();
          await expect(cards).toHaveCount(Math.min(loaded + 100, size / 2));
        }
        await expect(page.getByTestId('board-load-more')).toHaveCount(0);
      });
      await measure('clear-filter', async () => {
        await page.getByTestId('board-search-input').fill('');
        await expect(cards).toHaveCount(size);
      });
      for (let repeat = 1; repeat <= 3; repeat++) {
        await measure(`warm-bubble-${repeat}`, async () => {
          await sort('bubble');
          for (const milestone of milestones) {
            await expect(
              page.getByTestId(`board-lane-milestone-${milestone}`).getByTestId(/^board-item-\d+$/)
            ).toHaveCount(size / 4);
          }
        });
        await measure(`warm-rank-${repeat}`, async () => {
          await sort('rank');
          await expect(cards).toHaveCount(size);
        });
      }
      const { profile } = await cdp.send('Profiler.stop');
      await testInfo.attach(`board-${size}.cpuprofile`, {
        body: JSON.stringify(profile),
        contentType: 'application/json',
      });
      await testInfo.attach(`board-${size}-metrics.json`, {
        body: JSON.stringify(samples, null, 2),
        contentType: 'application/json',
      });
      console.log(JSON.stringify({ boardComputation: samples }));
    } finally {
      await cdp.detach();
      const deleted = await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers });
      expect(deleted.status()).toBe(204);
    }
  });
}
