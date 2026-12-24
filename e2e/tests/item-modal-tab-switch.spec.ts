import { createItemViaAPI, createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { BoardPage } from "../pages/board.page";

/**
 * Regression: clicking a tab inside the item-detail modal called navigate() to
 * the standalone item route, which unmounted the board and swapped the modal
 * for the full-page view. The modal now keeps the active tab as local state.
 */
test.describe("item-detail modal — tab switching", () => {
	test("scrolling the agent transcript keeps the surrounding viewport still", async ({ page, request }, testInfo) => {
		const stamp = `${Date.now()}${testInfo.workerIndex}`;
		const workspace = await createWorkspaceViaAPI(request, {
			name: `log-scroll-${stamp}`, key: `LS${stamp.slice(-6)}`.toUpperCase(),
		});
		const item = await createItemViaAPI(request, workspace.id, { title: `Log scroll ${stamp}` });
		const run = { id: 42, status: "running", queued_at: new Date().toISOString() };
		const events = Array.from({ length: 100 }, (_, i) => ({
			id: i + 1, type: "stdout", payload_json: JSON.stringify({ type: "message", text: `Line ${i}` }),
		}));
		await page.route(`**/api/v2/items/${item.id}/agent-runs?*`, route =>
			route.fulfill({ json: { data: { runs: [run] } } }));
		await page.route("**/api/v2/agent-runs/42", route => route.fulfill({ json: { data: run } }));
		await page.route("**/api/v2/agent-runs/42/usage", route => route.fulfill({ json: { data: {} } }));
		await page.route("**/api/v2/agent-runs/42/events?*", route =>
			route.fulfill({ json: { data: { events: route.request().url().includes("cursor=") ? [] : events, next_cursor: "next" } } }));

		const board = new BoardPage(page);
		await board.goto(String(workspace.id));
		await board.clickCard(item.title);
		const dialog = page.getByTestId("item-detail-modal");
		await dialog.getByTestId("item-detail-agent-log-tab").click();
		const log = dialog.getByTestId("agent-log-transcript");
		await expect(log).toContainText("Line 99");
		await log.hover();
		await page.mouse.wheel(0, 220);
		await expect.poll(() => log.evaluate(el => el.scrollTop)).toBeGreaterThan(0);
		await log.evaluate(el => { el.scrollTop = 0; });
		const top = () => log.evaluate(el => el.getBoundingClientRect().top);
		const before = await top();
		await page.mouse.wheel(0, -600);
		await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
		expect(await top()).toBe(before);
		await expect(dialog).toHaveCSS("backdrop-filter", "none");
	});

	test("keeps the modal open on the board route when switching tabs", async ({
		page,
		request,
	}, testInfo) => {
		const stamp = `${Date.now()}${testInfo.workerIndex}${testInfo.repeatEachIndex}`;
		const workspace = await createWorkspaceViaAPI(request, {
			name: `modal-tabs-${stamp}`,
			key: `MT${stamp.slice(-6)}`.toUpperCase(),
			description: "item modal tab switching regression",
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: `Modal tab item ${stamp}`,
		});

		const boardPage = new BoardPage(page);
		await boardPage.goto(String(workspace.id));
		await boardPage.verifyCardExists(item.title);
		await boardPage.clickCard(item.title);

		const dialog = page.getByTestId("item-detail-modal");
		await expect(dialog).toBeVisible({ timeout: 10_000 });
		await expect(dialog).toContainText(item.title);

		await dialog.getByTestId("item-detail-details-tab").click();
		await expect(dialog.getByTestId("item-details-overview")).toBeVisible({
			timeout: 10_000,
		});

		// The modal stayed mounted on the board instead of navigating to the
		// standalone item route.
		await expect(dialog).toBeVisible();
		expect(new URL(page.url()).pathname).toBe(
			`/workspaces/${workspace.id}/board`,
		);
	});
});
