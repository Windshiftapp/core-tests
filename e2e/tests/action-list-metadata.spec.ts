import {
	createActionViaAPI,
	openActionEditor,
	saveAction,
	selectNodeByType,
} from "../fixtures/action-editor-helpers";
import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import {
	createGatedWorkspaceWithSessions,
	disposeGatedWorkspace,
} from "../fixtures/role-sessions";
import { generateWorkspace } from "../fixtures/test-data";

const headers = { "Sec-Fetch-Site": "same-origin" };

test("renames action details from More and persists them without changing the flow", async ({
	page,
	request,
}, testInfo) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`action-rename-${testInfo.testId}`),
	);
	try {
		const action = await createActionViaAPI(request, workspace.id, {
			name: "Original action",
			description: "Original description",
			trigger_type: "manual",
			nodes: [
				{
					id: -1,
					node_type: "trigger",
					node_config: "{}",
					position_x: 0,
					position_y: 0,
				},
				{
					id: -2,
					node_type: "add_comment",
					node_config: '{"content":"Unchanged step","is_private":false}',
					position_x: 250,
					position_y: 0,
				},
			],
			edges: [{ source_node_id: -1, target_node_id: -2, edge_type: "default" }],
		});
		await page.goto(`/workspaces/${workspace.id}/actions`);
		await page.getByTestId(`action-more-${action.id}`).click();
		await page.getByTestId(`action-rename-${action.id}`).click();
		await expect(page.getByTestId("action-details-name")).toHaveValue(
			"Original action",
		);
		await page.getByTestId("action-details-name").fill("   ");
		await expect(page.getByTestId("action-details-submit")).toBeDisabled();
		await page.getByTestId("action-details-cancel").click();
		await expect(page.getByTestId(`action-card-${action.id}`)).toContainText(
			"Original action",
		);

		await page.getByTestId(`action-more-${action.id}`).click();
		await page.getByTestId(`action-rename-${action.id}`).click();
		await page.getByTestId("action-details-name").fill("  Renamed action  ");
		await page
			.getByTestId("action-details-description")
			.fill("Updated description");
		await page.getByTestId("action-details-submit").click();
		await expect(page.getByTestId("action-details-modal")).toHaveCount(0);
		await page.reload();
		const card = page.getByTestId(`action-card-${action.id}`);
		await expect(card).toContainText("Renamed action");
		await expect(card).toContainText("Updated description");
		await expect(card).toContainText("Enabled");
		await openActionEditor(page, workspace.id, action.id);
		await selectNodeByType(page, "add_comment");
		await expect(page.locator("#config-comment-content")).toHaveValue(
			"Unchanged step",
		);
	} finally {
		expect(
			(
				await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })
			).status(),
		).toBe(204);
	}
});

test("duplicates a disabled independent copy and opens its preserved flow in the editor", async ({
	page,
	request,
}, testInfo) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`action-copy-${testInfo.testId}`),
	);
	try {
		const action = await createActionViaAPI(request, workspace.id, {
			name: "Source action",
			description: "Source description",
			trigger_type: "manual",
			nodes: [
				{
					id: -1,
					node_type: "trigger",
					node_config: "{}",
					position_x: 0,
					position_y: 0,
				},
				{
					id: -2,
					node_type: "add_comment",
					node_config: '{"content":"Source comment","is_private":false}',
					position_x: 250,
					position_y: 0,
				},
			],
			edges: [{ source_node_id: -1, target_node_id: -2, edge_type: "default" }],
		});
		await page.goto(`/workspaces/${workspace.id}/actions`);
		await page.getByTestId(`action-more-${action.id}`).click();
		await page.getByTestId(`action-duplicate-${action.id}`).click();
		await expect(page.getByTestId("action-details-name")).toHaveValue(
			"Copy of Source action",
		);
		await expect(page.getByTestId("action-details-description")).toHaveValue(
			"Source description",
		);
		await page.getByTestId("action-details-name").fill("Independent copy");
		await page.getByTestId("action-details-submit").click();
		await expect(page).toHaveURL(
			new RegExp(`/workspaces/${workspace.id}/actions/\\d+$`),
		);
		const copyId = Number(new URL(page.url()).pathname.split("/").pop());
		expect(copyId).not.toBe(action.id);
		await expect(page.getByTestId("action-editor-canvas")).toBeVisible();
		await selectNodeByType(page, "add_comment");
		await expect(page.locator("#config-comment-content")).toHaveValue(
			"Source comment",
		);
		await page.locator("#config-comment-content").fill("Copy-only comment");
		await saveAction(page, workspace.id, copyId);
		await expect(page.getByTestId(`action-card-${copyId}`)).toContainText(
			"Disabled",
		);
		await expect(page.getByTestId(`action-card-${copyId}`)).toContainText(
			"Independent copy",
		);
		await expect(page.getByTestId(`action-card-${action.id}`)).toContainText(
			"Enabled",
		);
		await expect(page.getByTestId(`action-card-${action.id}`)).toContainText(
			"Source action",
		);
		await openActionEditor(page, workspace.id, copyId);
		await selectNodeByType(page, "add_comment");
		await expect(page.locator("#config-comment-content")).toHaveValue(
			"Copy-only comment",
		);
		await openActionEditor(page, workspace.id, action.id);
		await selectNodeByType(page, "add_comment");
		await expect(page.locator("#config-comment-content")).toHaveValue(
			"Source comment",
		);
	} finally {
		expect(
			(
				await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })
			).status(),
		).toBe(204);
	}
});

test("direct navigation cannot expose rename or duplicate to workspace editors", async ({
	browser,
	request,
}, testInfo) => {
	const fixture = await createGatedWorkspaceWithSessions(
		request,
		browser,
		`am-${testInfo.testId.slice(-12)}`,
		[{ label: "editor", role: "Editor" }],
	);
	try {
		const page = fixture.sessionsByLabel.editor.page;
		await page.goto(`/workspaces/${fixture.workspaceId}/actions`);
		await expect(page.getByTestId("unauthorized-access")).toBeVisible();
		await expect(page.getByTestId("unauthorized-access")).toContainText(
			"action.manage",
		);
		await expect(page.getByTestId("action-details-modal")).toHaveCount(0);
	} finally {
		await disposeGatedWorkspace(request, fixture);
	}
});
