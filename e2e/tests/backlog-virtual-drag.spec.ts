import {
	createItemViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/errors";

test("native backlog drag retains an offscreen source and persists the new neighbor order", async ({
	page,
	request,
}) => {
	const stamp = `${Date.now()}-${test.info().workerIndex}`;
	const workspace = await createWorkspaceViaAPI(request, {
		name: `Virtual backlog ${stamp}`,
		key: `VD${stamp.replace(/\D/g, "").slice(-7)}`,
		description: "WI-2147 native drag across a virtual window",
	});
	try {
		const records = [];
		for (let index = 0; index < 140; index++) {
			records.push(
				await createItemViaAPI(request, workspace.id, {
					title: `Rank ${String(index).padStart(3, "0")} ${stamp}`,
				}),
			);
		}
		await page.setViewportSize({ width: 1280, height: 800 });
		await page.goto(`/workspaces/${workspace.id}/backlog`);
		const root = page.getByTestId("main-content-scroll");
		await page.getByTestId("backlog-load-more").click();
		await expect(page.getByTestId("backlog-load-more")).toHaveCount(0);
		await root.evaluate((element) => {
			element.scrollTop = 0;
		});
		const source = page.getByTestId(`backlog-row-${records[0].id}`);
		const targetId = records[records.length - 2].id;
		const target = page.getByTestId(`backlog-row-${targetId}`);
		await expect(source).toBeVisible();
		await expect(target).toHaveCount(0);
		const handle = await page
			.getByTestId(`backlog-drag-${records[0].id}`)
			.boundingBox();
		if (!handle) throw new Error("Drag handle has no layout box");
		await page.mouse.move(
			handle.x + handle.width / 2,
			handle.y + handle.height / 2,
		);
		await page.mouse.down();
		await page.mouse.move(handle.x + 40, handle.y + handle.height + 20, {
			steps: 8,
		});
		const viewport = await root.boundingBox();
		if (!viewport) throw new Error("Backlog scroll root has no layout box");
		await page.mouse.move(
			viewport.x + viewport.width / 2,
			viewport.y + viewport.height - 6,
			{ steps: 12 },
		);
		// Let native auto-scroll reach the end instead of trying to catch a
		// particular row as it moves past the viewport.
		await expect
			.poll(() =>
				root.evaluate(
					(element) => element.scrollHeight - element.clientHeight - element.scrollTop,
				),
			)
			.toBeLessThanOrEqual(1);
		await page.mouse.move(
			viewport.x + viewport.width / 2,
			viewport.y + viewport.height / 2,
		);
		await expect(target).toBeInViewport({ ratio: 1 });
		await expect(source).toBeAttached();
		await expect(source).not.toBeInViewport();
		const targetBox = await target.boundingBox();
		if (!targetBox) throw new Error("Drop target has no layout box");
		await page.mouse.move(
			targetBox.x + targetBox.width / 2,
			targetBox.y + targetBox.height - 4,
			{ steps: 8 },
		);
		await page.mouse.up();
		const ids = () =>
			page
				.getByTestId("backlog-item")
				.evaluateAll((elements) =>
					elements.map((element) =>
						Number((element as HTMLElement).dataset.itemId),
					),
				);
		await expect
			.poll(async () => {
				const mounted = await ids();
				return mounted[mounted.indexOf(targetId) + 1];
			})
			.toBe(records[0].id);
		const offset = await root.evaluate((element) => element.scrollTop);
		await page.reload();
		await page.getByTestId("backlog-load-more").click();
		await expect(page.getByTestId("backlog-load-more")).toHaveCount(0);
		await root.evaluate((element, top) => {
			element.scrollTop = top;
		}, offset);
		await expect(target).toBeVisible();
		await expect
			.poll(async () => {
				const mounted = await ids();
				return mounted[mounted.indexOf(targetId) + 1];
			})
			.toBe(records[0].id);
	} finally {
		await page.goto("about:blank");
		const response = await request.delete(
			`/api/v2/workspaces/${workspace.id}`,
			{ headers: { "Sec-Fetch-Site": "same-origin" } },
		);
		expect(response.ok()).toBeTruthy();
	}
});
