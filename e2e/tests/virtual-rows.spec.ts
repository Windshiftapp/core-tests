import {
	createCollectionViaAPI,
	createItemsViaAPI,
	createItemViaAPI,
	createWorkspaceViaAPI,
	listItemTypesViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/errors";

test("large tree virtualizes automatically without a toggle; paired roadmap stays aligned when either pane scrolls", async ({
	page,
	request,
}) => {
	const stamp = `${Date.now()}-${test.info().workerIndex}`;
	const workspace = await createWorkspaceViaAPI(request, {
		name: `Virtual rows ${stamp}`,
		key: `VR${stamp.replace(/\D/g, "").slice(-7)}`,
		description: "WI-2147 deterministic 1000-row hierarchy",
	});
	let collectionId: number | undefined;
	try {
		const types = await listItemTypesViaAPI(request);
		const epic = types.find(
			(type: { builtin_key?: string }) => type.builtin_key === "epic",
		);
		const story = types.find(
			(type: { builtin_key?: string }) => type.builtin_key === "story",
		);
		const records = [];
		for (let group = 0; group < 20; group++) {
			const parent = await createItemViaAPI(request, workspace.id, {
				title: `Virtual ${stamp} root ${String(group).padStart(2, "0")}`,
				item_type_id: epic.id,
			});
			records.push(parent);
			const children = await createItemsViaAPI(
				request,
				workspace.id,
				Array.from({ length: 49 }, (_, child) => ({
					title: `Virtual ${stamp} child ${group}-${child}`,
					parent_id: parent.id,
					item_type_id: story.id,
				})),
			);
			records.push(...children);
		}
		const collection = await createCollectionViaAPI(request, {
			name: `Virtual ${stamp}`,
			workspace_id: workspace.id,
			ql_query: `workspace = "${workspace.key}"`,
		});
		collectionId = collection.id;
		const configuration = await request.put(
			`/api/v2/collections/${collection.id}/board-configuration`,
			{
				headers: { "Sec-Fetch-Site": "same-origin" },
				data: {
					columns: [],
					backlog_status_ids: [],
					list_columns: [],
					card_fields: [],
					roadmap_config: {
						start_field_id: "due_date",
						end_field_id: "",
						dependency_link_type_id: null,
					},
					show_rightmost_column_last_50: false,
				},
			},
		);
		expect(configuration.ok()).toBeTruthy();
		await page.setViewportSize({ width: 1280, height: 800 });
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/tree`,
		);
		const first = page.getByTestId(`tree-row-${records[0].id}`);
		const last = page.getByTestId(`tree-row-${records.at(-1).id}`);
		const root = page.getByTestId("main-content-scroll");
		const mounted = page.getByTestId(/^tree-row-/);
		await expect(first).toBeVisible();
		const treeRowsContainer = page.getByTestId("tree-rows");
		const loadMore = page.getByTestId("tree-load-more-button");
		for (let count = 100; count < records.length; count += 100) {
			await expect(treeRowsContainer).toHaveAttribute(
				"data-row-count",
				String(count),
			);
			await loadMore.click();
		}
		await expect(treeRowsContainer).toHaveAttribute("data-row-count", "1000");
		await expect(loadMore).toHaveCount(0);
		await root.evaluate((element) => {
			element.scrollTop = 0;
		});
		await expect(first).toBeVisible();
		await expect.poll(() => mounted.count()).toBeLessThan(50);
		await root.evaluate((element) => {
			element.scrollTop = element.scrollHeight;
		});
		await expect(last).toBeVisible();
		await expect(first).toHaveCount(0);
		await expect.poll(() => mounted.count()).toBeLessThan(50);
		await root.evaluate((element) => {
			element.scrollTop = 0;
		});
		await expect(first).toBeVisible();
		await expect(last).toHaveCount(0);
		await expect(page.getByTestId("virtualize-rows")).toHaveCount(0);
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/roadmap`,
		);
		const timeline = page.getByTestId("roadmap-timeline-scroll");
		const tree = page.getByTestId("roadmap-tree-scroll");
		await expect(tree).toHaveAttribute("data-row-count", "1000");
		const treeRows = page.getByTestId(/^roadmap-item-\d+$/);
		const timelineRows = page.getByTestId(/^roadmap-timeline-row-\d+$/);
		await expect(
			page.getByTestId(`roadmap-item-${records[0].id}`),
		).toBeVisible();
		await timeline.evaluate((element) => {
			element.scrollTop = 4000;
		});
		await expect(
			page.getByTestId(`roadmap-item-${records[100].id}`),
		).toBeInViewport();
		await expect.poll(() => treeRows.count()).toBeLessThan(50);
		await expect
			.poll(async () => {
				const left = await treeRows.evaluateAll((elements) =>
					elements.map((element) =>
						element.getAttribute("data-testid")?.replace("roadmap-item-", ""),
					),
				);
				const right = await timelineRows.evaluateAll((elements) =>
					elements.map((element) =>
						element
							.getAttribute("data-testid")
							?.replace("roadmap-timeline-row-", ""),
					),
				);
				return JSON.stringify(left) === JSON.stringify(right);
			})
			.toBe(true);
		await expect
			.poll(async () => {
				const left = await page
					.getByTestId(`roadmap-item-${records[100].id}`)
					.boundingBox();
				const right = await page
					.getByTestId(`roadmap-timeline-row-${records[100].id}`)
					.boundingBox();
				return left && right ? Math.abs(left.y - right.y) : Infinity;
			})
			.toBeLessThanOrEqual(1);
		await tree.evaluate((element) => {
			element.scrollTop = 0;
		});
		await expect(
			page.getByTestId(`roadmap-item-${records[0].id}`),
		).toBeInViewport();
		await expect
			.poll(() => timeline.evaluate((element) => element.scrollTop))
			.toBe(0);
	} finally {
		await page.goto("about:blank");
		if (collectionId) {
			const response = await request.delete(
				`/api/v2/collections/${collectionId}`,
				{ headers: { "Sec-Fetch-Site": "same-origin" } },
			);
			expect(response.ok()).toBeTruthy();
		}
		const response = await request.delete(
			`/api/v2/workspaces/${workspace.id}`,
			{ headers: { "Sec-Fetch-Site": "same-origin" } },
		);
		expect(response.ok()).toBeTruthy();
	}
});
