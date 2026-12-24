import {
	authenticateAdminRequest,
	createItemsViaAPI,
	createItemViaAPI,
	createMilestoneViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, type Locator, test } from "../fixtures/context-path";
import { generateItem, generateWorkspace } from "../fixtures/test-data";

/**
 * Board viewport scrolling contract.
 *
 * The board owns both scroll axes inside a viewport-height container, so its
 * horizontal scrollbar sits at the bottom of the viewport — always reachable —
 * and the page-level scroller never moves for the board view. Regression
 * guard: the container used to grow to the full board height, which pushed
 * the horizontal scrollbar to the very bottom of the document, thousands of
 * pixels below the fold.
 */

test.describe.configure({ retries: 0 });

async function expectPinnedHeader(header: Locator, top: number) {
	await expect(header).toBeInViewport({ ratio: 1 });
	await expect
		.poll(() => header.evaluate((el) => el.getBoundingClientRect().top))
		.toBeCloseTo(top, 0);
}

test.describe("Board viewport scrolling", () => {
	for (const grouped of [false, true]) {
		test(`can expand a collapsed column after scrolling ${grouped ? "inside a swimlane" : "an ungrouped board"}`, async ({
			page,
			request,
		}) => {
			await page.setViewportSize({ width: 1280, height: 720 });
			await authenticateAdminRequest(request);
			const ws = await createWorkspaceViaAPI(request, generateWorkspace());
			try {
				await createItemsViaAPI(
					request,
					ws.id,
					Array.from({ length: 20 }, (_, i) => ({ title: `Card ${i}` })),
				);
				await page.goto(`/workspaces/${ws.id}/board`);
				const board = page.getByTestId("board-scroll-container");
				if (grouped) {
					await page.getByTestId("board-group-by-menu").click();
					await page.getByTestId("board-group-by-milestone").click();
				}
				const lane = grouped
					? board.getByTestId("board-lane-unassigned")
					: board;
				const column = lane.getByTestId("board-column").nth(1);
				await column.getByTestId("board-column-collapse").click();
				const expand = column.getByTestId("board-column-expand");
				await expect(expand).toBeInViewport({ ratio: 1 });

				const scrollTop = await board.evaluate((el) => {
					el.scrollTop = el.scrollHeight / 2;
					return el.scrollTop;
				});
				expect(scrollTop).toBeGreaterThan(0);
				await expect(expand).toBeInViewport({ ratio: 1 });
				await expand.click();
				const top = grouped
					? await lane
							.getByTestId("board-swimlane-header")
							.evaluate((el) => el.getBoundingClientRect().bottom)
					: await board.evaluate((el) => el.getBoundingClientRect().top);
				await expectPinnedHeader(
					column.getByTestId("board-column-header"),
					top,
				);
				expect(await board.evaluate((el) => el.scrollTop)).toBe(scrollTop);
			} finally {
				expect(
					(await request.delete(`/api/v2/workspaces/${ws.id}`)).status(),
				).toBe(204);
			}
		});
	}

	test("loads dependencies as mounted cards scroll into view", async ({
		page,
		request,
	}) => {
		await page.setViewportSize({ width: 800, height: 600 });
		await authenticateAdminRequest(request);
		const ws = await createWorkspaceViaAPI(request, generateWorkspace());
		try {
			await createItemsViaAPI(
				request,
				ws.id,
				Array.from({ length: 40 }, (_, i) => ({ title: `Card ${i}` })),
			);
			const requested = new Set<string>();
			page.on("request", (req) => {
				const url = new URL(req.url());
				if (!url.pathname.endsWith("/api/v2/links/batch")) return;
				for (const id of url.searchParams.get("ids")?.split(",") ?? []) {
					requested.add(id);
				}
			});
			await page.goto(`/workspaces/${ws.id}/board`);
			const cards = page.getByTestId(/^board-item-\d+$/);
			await expect(cards).toHaveCount(40);
			const first = await cards.first().getAttribute("data-item-id");
			const last = await cards.last().getAttribute("data-item-id");
			await expect.poll(() => [...requested]).toContain(first);
			expect([...requested]).not.toContain(last);

			await cards.last().scrollIntoViewIfNeeded();
			await expect.poll(() => [...requested]).toContain(last);
			await expect(cards).toHaveCount(40);
			await expect(cards.last()).toHaveAttribute("draggable", "true");
		} finally {
			expect(
				(await request.delete(`/api/v2/workspaces/${ws.id}`)).status(),
			).toBe(204);
		}
	});

	test("keeps the current swimlane title visible at the bottom of each stack", async ({
		page,
		request,
	}) => {
		await page.setViewportSize({ width: 800, height: 600 });
		await authenticateAdminRequest(request);
		const suffix = `lane${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		try {
			const milestone = await createMilestoneViaAPI(request, {
				workspace_id: ws.id,
				name: `${suffix} release`,
				target_date: "2027-01-01",
			});
			await createItemsViaAPI(
				request,
				ws.id,
				Array.from({ length: 20 }, (_, index) => ({
					title: `${suffix} card ${index}`,
					milestone_ids: index < 10 ? [milestone.id] : [],
				})),
			);

			await page.goto(`/workspaces/${ws.id}/board`);
			await page.getByTestId("board-group-by-menu").click();
			await page.getByTestId("board-group-by-milestone").click();
			const assigned = page.getByTestId(`board-lane-milestone-${milestone.id}`);
			const unassigned = page.getByTestId("board-lane-unassigned");
			const title = assigned.getByTestId("board-swimlane-title");
			await expect(title).toHaveText(milestone.name);

			await assigned.evaluate((lane) => lane.scrollIntoView({ block: "end" }));
			await expect(title).toBeInViewport({ ratio: 1 });
			const laneBottom = await assigned
				.getByTestId("board-swimlane-header")
				.evaluate((el) => el.getBoundingClientRect().bottom);
			await expectPinnedHeader(
				assigned.getByTestId("board-column-header").first(),
				laneBottom,
			);
			const board = page.getByTestId("board-scroll-container");
			await board.evaluate((el) => el.scrollTo({ left: el.scrollWidth }));
			await expect(
				board.getByTestId("board-column").first(),
			).not.toBeInViewport();
			await expect(title).toBeInViewport({ ratio: 1 });

			await unassigned.evaluate((lane) =>
				lane.scrollIntoView({ block: "end" }),
			);
			await expect(title).not.toBeInViewport();
			const nextTitle = unassigned.getByTestId("board-swimlane-title");
			await expect(nextTitle).toBeInViewport({ ratio: 1 });
		} finally {
			expect(
				(await request.delete(`/api/v2/workspaces/${ws.id}`)).status(),
			).toBe(204);
		}
	});

	test("wide tall board keeps its horizontal scrollbar inside the viewport", async ({
		page,
		request,
	}) => {
		test.setTimeout(60_000);
		await page.setViewportSize({ width: 800, height: 600 });
		await authenticateAdminRequest(request);

		const suffix = `bsc${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		// Enough cards that the board is far taller than the viewport; the old
		// full-height container then pushed its scrollbar below the fold.
		for (let index = 0; index < 20; index++) {
			const itemData = generateItem(ws.id, `${suffix}-${index}`);
			await createItemViaAPI(request, ws.id, { title: itemData.title });
		}

		try {
			await page.goto(`/workspaces/${ws.id}/board`);
			await expect(page.getByTestId("board-view")).toBeVisible({
				timeout: 15_000,
			});
			const scrollContainer = page.getByTestId("board-scroll-container");

			// The container must be the scroller for both axes: content wider
			// than itself (horizontal overflow), content taller than itself
			// (vertical overflow), and a box — therefore scrollbars — that stays
			// inside the viewport.
			const metrics = await scrollContainer.evaluate((element) => ({
				scrollWidth: element.scrollWidth,
				clientWidth: element.clientWidth,
				scrollHeight: element.scrollHeight,
				clientHeight: element.clientHeight,
				top: element.getBoundingClientRect().top,
				bottom: element.getBoundingClientRect().bottom,
				innerHeight: window.innerHeight,
			}));
			expect(metrics.scrollWidth).toBeGreaterThan(metrics.clientWidth);
			expect(metrics.scrollHeight).toBeGreaterThan(metrics.clientHeight);
			expect(metrics.bottom).toBeLessThanOrEqual(metrics.innerHeight);

			// The page-level scroller must not scroll for the board view.
			const main = page.getByTestId("main-content-scroll");
			await expect
				.poll(() =>
					main.evaluate(
						(element) =>
							element.scrollHeight <= element.clientHeight + 1 &&
							element.scrollTop === 0,
					),
				)
				.toBe(true);

			// Wheeling over the board scrolls the container itself — first
			// vertically to the summary footer, then horizontally to the
			// rightmost column — while main stays put throughout.
			await scrollContainer.hover();
			await page.mouse.wheel(0, 8000);
			await expect
				.poll(() => scrollContainer.evaluate((el) => el.scrollTop))
				.toBeGreaterThan(0);
			await expect(page.getByTestId("board-summary")).toBeInViewport();
			const headers = scrollContainer.getByTestId("board-column-header");
			await expectPinnedHeader(headers.first(), metrics.top);
			await expect
				.poll(() => main.evaluate((element) => element.scrollTop))
				.toBe(0);

			await page.mouse.wheel(1200, 0);
			await expect
				.poll(() => scrollContainer.evaluate((el) => el.scrollLeft))
				.toBeGreaterThan(0);
			await expect(page.getByTestId("board-column").last()).toBeInViewport();
			await expectPinnedHeader(headers.last(), metrics.top);
			await expect
				.poll(() => main.evaluate((element) => element.scrollTop))
				.toBe(0);
		} finally {
			expect(
				(await request.delete(`/api/v2/workspaces/${ws.id}`)).status(),
			).toBe(204);
		}
	});
});
