import { randomUUID } from "node:crypto";
import type { APIRequestContext } from "@playwright/test";
import {
	createCollectionViaAPI,
	createItemViaAPI,
	createWorkspaceViaAPI,
	listItemTypesViaAPI,
	listWorkspaceItemTypesViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";
import { BoardPage } from "../pages/board.page";

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

type ItemType = {
	id: number;
	name: string;
	hierarchy_level?: number;
};

async function createRestrictedWorkspace(request: APIRequestContext) {
	const suffix = `${Date.now().toString(36)}-${randomUUID().slice(0, 8)}`;
	const workspace = await createWorkspaceViaAPI(request, {
		name: `Board type scope ${suffix}`,
		key: `BT${randomUUID().replaceAll("-", "").slice(0, 8).toUpperCase()}`,
		description: "Board quick-add item-type scoping E2E",
	});
	const regularTypes = (await listItemTypesViaAPI(request)).filter(
		(type: ItemType) => (type.hierarchy_level ?? 0) !== -1,
	);
	expect(
		regularTypes.length,
		"at least two regular item types",
	).toBeGreaterThan(1);
	const allowedType = regularTypes[0];
	const excludedType = regularTypes[1];

	const configResponse = await request.post("/api/configuration-sets", {
		headers: SEC_FETCH,
		data: {
			name: `Board type scope ${suffix}`,
			description: "Allow one item type in the board quick-add workspace",
			workspace_ids: [workspace.id],
			item_type_configs: [{ item_type_id: allowedType.id }],
			default_item_type_id: allowedType.id,
		},
	});
	expect(
		configResponse.ok(),
		`create configuration set: ${configResponse.status()} ${await configResponse.text()}`,
	).toBeTruthy();

	return { workspace, allowedType, excludedType, suffix };
}

async function openFirstQuickAdd(page: import("@playwright/test").Page) {
	await page.getByTestId("board-view").waitFor();
	await page
		.getByTestId(/^board-column-add-/)
		.first()
		.click();
}

async function expectOnlyAllowedType(
	page: import("@playwright/test").Page,
	allowedType: ItemType,
	excludedType: ItemType,
) {
	await page.getByTestId("create-item-type-chip").click();
	const options = page.getByTestId("create-item-type-chip-option");
	await expect(options).toHaveCount(1);
	await expect(
		page.getByTestId(`create-item-type-name-${allowedType.id}`),
	).toBeVisible();
	await expect(
		page.getByTestId(`create-item-type-name-${excludedType.id}`),
	).toHaveCount(0);
}

test.describe("Board quick-add workspace item types", () => {
	test("blocks a column when the workspace and collection have no item type in common", async ({
		page,
		request,
	}) => {
		const { workspace, allowedType, excludedType, suffix } =
			await createRestrictedWorkspace(request);
		const collection = await createCollectionViaAPI(request, {
			name: `Unmatched types ${suffix}`,
			workspace_id: workspace.id,
			ql_query: `workspace_id = ${workspace.id} AND item_type_id = ${excludedType.id}`,
		});
		await page.goto(`/collections/${collection.id}/board`);
		await openFirstQuickAdd(page);
		await page.locator("#work-item-title").fill("Outside the collection");
		await expect(page.locator("#board-create-warning")).toContainText("No matching item type");
		await expect(page.getByTestId("modal-spotlight")).toHaveCount(0);
		await expect(page.getByTestId("create-item-type-chip")).toHaveCount(0);
		await expect(page.locator("#create-modal-submit")).toBeDisabled();
		await page.getByTestId("create-modal-close").click();

		await page.locator("#global-create-button").click();
		await expect(page.locator("#board-create-warning")).toHaveCount(0);
		await expectOnlyAllowedType(page, allowedType, excludedType);
	});

	test("keeps workspace and type paired by the collection when switching workspaces", async ({
		page,
		request,
	}) => {
		const first = await createWorkspaceViaAPI(request, generateWorkspace());
		const second = await createWorkspaceViaAPI(request, generateWorkspace());
		const [a, b] = (await listWorkspaceItemTypesViaAPI(request, first.id))
			.filter((type: ItemType) => type.hierarchy_level !== -1);
		const seed = await createItemViaAPI(request, first.id, {
			title: "First scope", item_type_id: a.id,
		});
		await createItemViaAPI(request, second.id, {
			title: "Second scope", item_type_id: b.id,
		});
		const collection = await createCollectionViaAPI(request, {
			name: `Paired types ${randomUUID()}`,
			workspace_id: null,
			ql_query: `(workspace_id = ${first.id} AND item_type_id = ${a.id}) OR (workspaceKey = "${second.key}" AND type = "${b.name}")`,
		});
		await page.goto(`/collections/${collection.id}/board`);
		await page.getByTestId(`board-column-add-${seed.status_id}`).click();
		const title = `Paired card ${randomUUID()}`;
		await page.locator("#work-item-title").fill(title);
		for (const [workspace, allowed, excluded] of [[first, a, b], [second, b, a]]) {
			await page.getByTestId("create-workspace-chip").click();
			await page.getByTestId(`create-workspace-name-${workspace.id}`).click();
			await expectOnlyAllowedType(page, allowed, excluded);
			await page.getByTestId(`create-item-type-name-${allowed.id}`).click();
			await expect(page.getByTestId("modal-spotlight")).toBeVisible();
			await expect(page.locator("#board-create-warning")).toHaveCount(0);
		}
		await page.locator("#create-modal-submit").click();
		await expect(page.getByTestId("board-view")).toContainText(title);
		await page.reload();
		await expect(page.getByTestId("board-view")).toContainText(title);
	});

	test("limits an unassigned workspace to the default configuration set", async ({
		page,
		request,
	}) => {
		const suffix = `${Date.now().toString(36)}-${randomUUID().slice(0, 8)}`;
		const workspace = await createWorkspaceViaAPI(request, {
			name: `Board default scope ${suffix}`,
			key: `BD${randomUUID().replaceAll("-", "").slice(0, 8).toUpperCase()}`,
			description: "Board quick-add default item-type scoping E2E",
		});
		const itemTypes = (await listItemTypesViaAPI(request)) as ItemType[];
		const initiative = itemTypes.find((type) => type.name === "Initiative");
		const task = itemTypes.find((type) => type.name === "Task");
		expect(initiative, "Initiative item type is seeded").toBeTruthy();
		expect(task, "Task item type is seeded").toBeTruthy();

		const board = new BoardPage(page);
		await board.goto(String(workspace.id));
		await board.verifyBoardVisible();

		await openFirstQuickAdd(page);
		await expect(page.getByTestId("create-workspace-chip")).toContainText(workspace.key);

		await page.getByTestId("create-item-type-chip").click();
		// The seeded default set excludes Initiative, so the quick-add must not
		// offer it even though the workspace has no explicit assignment.
		await expect(
			page.getByTestId(`create-item-type-name-${initiative?.id}`),
		).toHaveCount(0);
		await expect(
			page.getByTestId(`create-item-type-name-${task?.id}`),
		).toBeVisible();
	});

	test("limits the default collection to its workspace configuration", async ({
		page,
		request,
	}) => {
		const { workspace, allowedType, excludedType } =
			await createRestrictedWorkspace(request);
		const board = new BoardPage(page);
		await board.goto(String(workspace.id));
		await board.verifyBoardVisible();

		await openFirstQuickAdd(page);
		await page.getByTestId("create-workspace-chip").click();
		await expect(page.getByTestId("create-workspace-chip-option")).toHaveCount(
			1,
		);
		await expect(
			page.getByTestId(`create-workspace-name-${workspace.id}`),
		).toBeVisible();
		await page
			.getByTestId(`create-workspace-name-${workspace.id}`)
			.click();
		await expectOnlyAllowedType(page, allowedType, excludedType);
	});

	test("limits a global collection to its referenced workspaces and re-scopes item types", async ({
		page,
		request,
	}) => {
		const { workspace, allowedType, excludedType, suffix } =
			await createRestrictedWorkspace(request);
		const secondWorkspace = await createWorkspaceViaAPI(request, {
			name: `Second board scope ${suffix}`,
			key: `BS${randomUUID().replaceAll("-", "").slice(0, 8).toUpperCase()}`,
			description: "Second referenced workspace for board quick add",
		});
		const marker = `board-scope-${randomUUID()}`;
		const restrictedSeedResponse = await request.post("/api/v2/items", {
			headers: SEC_FETCH,
			data: {
				workspace_id: workspace.id,
				item_type_id: allowedType.id,
				title: `${marker} restricted`,
			},
		});
		expect(restrictedSeedResponse.ok()).toBeTruthy();
		await createItemViaAPI(request, secondWorkspace.id, {
			title: `${marker} second`,
		});
		const collection = await createCollectionViaAPI(request, {
			name: `Cross-workspace board ${suffix}`,
			description: "Global collection for board quick-add item-type scoping",
			workspace_id: null,
			ql_query: `title ~ "${marker}"`,
		});

		await page.goto(`/collections/${collection.id}/board`);
		await openFirstQuickAdd(page);
		await page.getByTestId("create-workspace-chip").click();
		const workspaceOptions = page.getByTestId("create-workspace-chip-option");
		await expect(workspaceOptions).toHaveCount(2);
		await expect(
			page.getByTestId(`create-workspace-name-${secondWorkspace.id}`),
		).toBeVisible();
		await page
			.getByTestId(`create-workspace-name-${workspace.id}`)
			.click();

		await expectOnlyAllowedType(page, allowedType, excludedType);
	});
});
