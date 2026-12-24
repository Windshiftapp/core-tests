import {
	createIterationViaAPI,
	createWorkspaceViaAPI,
	listIterationTypesViaAPI,
} from "../fixtures/api-helpers";
import {
	expect,
	test,
	type APIRequestContext,
} from "../fixtures/context-path";
import { generateIteration, generateWorkspace } from "../fixtures/test-data";
import { BoardPage } from "../pages/board.page";

/**
 * The board iteration filter bar is only useful when there is an iteration to
 * filter by or an active filter to clear. A board whose iterations are all
 * completed used to render a lone, already-selected "All Items" tab that did
 * nothing when clicked.
 */
test.describe("Board iteration filter", () => {
	let iterationTypeId: number;

	test.beforeAll(async ({ request }) => {
		const types = await listIterationTypesViaAPI(request);
		if (types.length === 0) {
			throw new Error("No iteration types seeded — backend seed changed?");
		}
		iterationTypeId = types[0].id;
	});

	async function createWorkspaceWithIteration(
		request: APIRequestContext,
		status: "planned" | "completed",
	) {
		const workspace = generateWorkspace();
		const created = await createWorkspaceViaAPI(request, {
			name: workspace.name,
			key: workspace.key,
			description: workspace.description ?? "board iteration filter",
		});
		const iteration = generateIteration(status);
		await createIterationViaAPI(request, {
			...iteration,
			workspace_id: created.id,
			type_id: iterationTypeId,
			status,
		});
		return created.id as number;
	}

	test("shows the filter bar when a non-completed iteration exists", async ({
		page,
		request,
	}) => {
		const workspaceId = await createWorkspaceWithIteration(request, "planned");

		const boardPage = new BoardPage(page);
		await boardPage.goto(String(workspaceId));
		await boardPage.verifyBoardVisible();

		await expect(page.getByTestId("board-iteration-filter")).toBeVisible();
		await expect(
			page.getByTestId("board-iteration-filter-all"),
		).toBeVisible();
	});

	test("a card created in the filtered board inherits the active iteration", async ({
		page,
		request,
	}) => {
		const workspace = await createWorkspaceViaAPI(request, generateWorkspace());
		const iteration = await createIterationViaAPI(request, {
			...generateIteration("active"),
			type_id: iterationTypeId,
			workspace_id: workspace.id,
			status: "active",
		});
		await page.goto(`/workspaces/${workspace.id}/board`);
		await page.getByTestId("board-iteration-filter-active").click();
		const column = page.getByTestId("board-column").first();
		await column.getByTestId("board-empty-add").click();
		await expect(page.getByTestId("create-board-destination")).toContainText(iteration.name);
		const title = `Card for ${iteration.name}`;
		await page.locator("#work-item-title").fill(title);
		await page.locator("#create-modal-submit").click();
		await expect(column).toContainText(title);
		await page.reload();
		await expect(column).toContainText(title);
	});

	test("shortcuts the most recently started local iteration even with several active", async ({ page, request }) => {
		const workspaceId = await createWorkspaceWithIteration(request, "planned");
		const createActive = (start: string) => createIterationViaAPI(request, {
			...generateIteration("active"),
			type_id: iterationTypeId,
			workspace_id: workspaceId,
			start_date: start,
			end_date: "2027-06-30",
			status: "active",
		});
		await createActive("2027-03-01");
		const latest = await createActive("2027-03-01");
		await createActive("2027-01-01");
		const board = new BoardPage(page);
		await board.goto(String(workspaceId));
		await board.verifyBoardVisible();
		await expect(page.getByTestId("board-iteration-filter")).toContainText(latest.name);
	});

	test("hides the filter bar when every iteration is completed", async ({
		page,
		request,
	}) => {
		// The personal workspace excludes global iterations, so its filter bar
		// reflects only its own completed iteration. A fresh workspace would be
		// non-deterministic here: global iterations are shared and other specs
		// create them in parallel.
		const personalResponse = await request.get("/api/workspaces/personal", {
			headers: { "Sec-Fetch-Site": "same-origin" },
		});
		expect(
			personalResponse.ok(),
			`load personal workspace failed (${personalResponse.status()})`,
		).toBeTruthy();
		const personal = await personalResponse.json();
		const iteration = generateIteration("completed");
		await createIterationViaAPI(request, {
			...iteration,
			workspace_id: personal.id,
			type_id: iterationTypeId,
			status: "completed",
		});

		const boardPage = new BoardPage(page);
		await boardPage.goto(String(personal.id));
		await boardPage.verifyBoardVisible();

		await expect(page.getByTestId("board-iteration-filter")).toHaveCount(0);
	});
});
