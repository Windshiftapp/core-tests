import {
	authenticateAdminRequest,
	createCollectionViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

test.describe("Navigation view visibility", () => {
	test("workspace toggle hides nav views, redirects disabled URLs, and restores", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const stamp = Date.now();
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`view-settings-${stamp}`),
		);
		const collection = await createCollectionViaAPI(request, {
			name: `Views inherited ${stamp}`,
			workspace_id: workspace.id,
			ql_query: "",
		});

		await page.goto(`/workspaces/${workspace.id}/nav-config`);
		await expect(page.getByTestId("nav-config-row-map")).not.toHaveClass(/opacity-40/);
		await page.getByTestId("nav-config-toggle-map").click();
		await expect(page.getByTestId("nav-config-row-map")).toHaveClass(/opacity-40/);
		await page.getByTestId("nav-config-toggle-tree").click();
		await expect(page.getByTestId("nav-config-row-tree")).toHaveClass(/opacity-40/);

		await expect(page.getByTestId("workspace-nav-map")).toHaveCount(0);
		await expect(page.getByTestId("workspace-nav-tree")).toHaveCount(0);
		await expect(page.getByTestId("workspace-nav-board")).toBeVisible();

		// Direct navigation to a disabled view falls back to the default view.
		await page.goto(`/workspaces/${workspace.id}/map`);
		await expect(page).toHaveURL(
			new RegExp(`/workspaces/${workspace.id}/board$`),
		);

		// The inheriting collection hides the same views and redirects too.
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/list`,
		);
		await expect(page.getByTestId("workspace-nav-map")).toHaveCount(0);
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/tree`,
		);
		await expect(page).toHaveURL(
			new RegExp(
				`/workspaces/${workspace.id}/collections/${collection.id}/board$`,
			),
		);

		// Re-enabling restores the navigation entries.
		await page.goto(`/workspaces/${workspace.id}/nav-config`);
		await page.getByTestId("nav-config-toggle-map").click();
		await page.getByTestId("nav-config-toggle-tree").click();
		await expect(page.getByTestId("workspace-nav-map")).toBeVisible();
		await expect(page.getByTestId("workspace-nav-tree")).toBeVisible();
	});

	test("saving the board configuration preserves the collection view override", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const stamp = Date.now();
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`view-board-save-${stamp}`),
		);
		const collection = await createCollectionViaAPI(request, {
			name: `Views board save ${stamp}`,
			workspace_id: workspace.id,
			ql_query: "",
		});

		// Override tree at collection scope from the navigation config.
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/nav-config`,
		);
		await page.getByTestId("nav-config-toggle-tree").click();
		await expect(page.getByTestId("nav-config-row-tree")).toHaveClass(/opacity-40/);
		await expect(page.getByTestId("nav-config-inherited-badge")).toHaveCount(0);

		// The board configuration editor shares the same view_settings payload;
		// it owns only the completed-work preset now, so the duplicate Views
		// tab is gone and saving must not clobber the navigation override.
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/board/configure`,
		);
		await expect(page.getByTestId("board-config-views-tab")).toHaveCount(0);
		await page.getByTestId("board-completed-visibility").selectOption("none");
		await page.getByTestId("board-config-save").click();

		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/nav-config`,
		);
		await expect(page.getByTestId("nav-config-row-tree")).toHaveClass(/opacity-40/);
		await expect(page.getByTestId("nav-config-inherited-badge")).toHaveCount(0);
		await page.goto(
			`/workspaces/${workspace.id}/collections/${collection.id}/board`,
		);
		await expect(page.getByTestId("workspace-nav-tree")).toHaveCount(0);
	});
});
