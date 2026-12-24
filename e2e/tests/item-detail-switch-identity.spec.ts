import {
	authenticateAdminRequest,
	createItemViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

/**
 * WI-2516: opening another item after closing a detail must not mount the
 * previous item's panels or read its data while the destination summary is
 * still pending.
 *
 * The shared item-detail store outlives the closed detail, so a freshly
 * mounted view used to keep rendering the previous item until the new summary
 * resolved. Comments, approvals and agent runs then issued reads for the
 * outgoing id inside the new open window.
 */

test.describe.configure({ retries: 0 });

test.describe("Item detail switch identity", () => {
	test("does not read the closed item while the next summary is held", async ({
		page,
		request,
	}) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `wi2516${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		const source = await createItemViaAPI(request, ws.id, {
			title: `WI-2516 source ${suffix}`,
		});
		const target = await createItemViaAPI(request, ws.id, {
			title: `WI-2516 target ${suffix}`,
		});

		await page.goto(`/workspaces/${ws.id}/board`);
		await page.getByTestId(`board-item-${source.id}`).click();
		await expect(page.getByTestId("item-title-edit")).toHaveText(source.title);
		await page.keyboard.press("Escape");
		await expect(page.getByTestId("item-title-edit")).toHaveCount(0);

		// Hold the destination summary so the open window stays observable.
		const summaryRequested = Promise.withResolvers<void>();
		const releaseSummary = Promise.withResolvers<void>();
		await page.route(`**/api/v2/items/${target.id}/detail-summary*`, async (route) => {
			summaryRequested.resolve();
			await releaseSummary.promise;
			await route.continue();
		});

		const starts: string[] = [];
		page.on("request", (request_) => {
			const path = new URL(request_.url()).pathname;
			if (path.includes("/items/")) starts.push(path);
		});

		let outgoing: string[] = [];
		try {
			const card = page.getByTestId(`board-item-${target.id}`);
			await card.scrollIntoViewIfNeeded();
			await card.click();
			await summaryRequested.promise;
			// Two frames: one for the switch to commit, one to catch a late mount.
			await page.evaluate(
				() =>
					new Promise<void>((resolve) =>
						requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
					),
			);
			await expect(page.getByTestId("item-title-edit")).toHaveCount(0);
			outgoing = starts.filter((path) =>
				new RegExp(`/items/${source.id}(?:/|$)`).test(path),
			);
		} finally {
			releaseSummary.resolve();
		}

		await expect(page.getByTestId("item-title-edit")).toHaveText(target.title);
		expect(
			outgoing,
			"Requests started for the outgoing item after opening the destination",
		).toEqual([]);
	});
});
