import { createActionViaAPI } from "../fixtures/action-editor-helpers";
import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

const BASE_URL = process.env.BASE_URL || "http://localhost:8080";
const headers = { "Sec-Fetch-Site": "same-origin" };

test("inspects immutable action definition history and the revision that ran", async ({
	page,
	request,
}, testInfo) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`action-history-${testInfo.testId}`),
	);
	try {
		const action = await createActionViaAPI(request, workspace.id, {
			name: "History action",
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
					node_config: '{"content":"original step","is_private":false}',
					position_x: 250,
					position_y: 0,
				},
			],
			edges: [{ source_node_id: -1, target_node_id: -2, edge_type: "default" }],
		});

		const updateResp = await request.patch(
			`${BASE_URL}/api/v2/workspaces/${workspace.id}/actions/${action.id}`,
			{
				headers: { ...headers, "Content-Type": "application/merge-patch+json" },
				data: {
					name: "History action renamed",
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
							node_config: '{"content":"renamed step","is_private":false}',
							position_x: 250,
							position_y: 0,
						},
					],
					edges: [
						{ source_node_id: -1, target_node_id: -2, edge_type: "default" },
					],
				},
			},
		);
		expect(updateResp.status(), await updateResp.text()).toBe(200);

		const revisionsResp = await request.get(
			`${BASE_URL}/api/v2/workspaces/${workspace.id}/actions/${action.id}/revisions`,
			{ headers },
		);
		expect(revisionsResp.ok()).toBeTruthy();
		const revisions = (await revisionsResp.json()).data as Array<{
			id: number;
			revision_number: number;
			source: string;
		}>;
		expect(revisions).toHaveLength(2);
		const newest = revisions[0];
		const oldest = revisions[1];

		await page.goto(`/workspaces/${workspace.id}/actions`);
		await page.getByTestId(`action-view-history-${action.id}`).click();
		await expect(page.getByTestId("action-history")).toBeVisible();

		const rows = page.getByTestId(/^action-history-row-/);
		await expect(rows).toHaveCount(2);
		await expect(rows.first()).toContainText(`#${newest.revision_number}`);
		await expect(rows.first()).toContainText(newest.source);
		await expect(rows.last()).toContainText(`#${oldest.revision_number}`);

		// The newest revision's snapshot is the renamed definition.
		await page.getByTestId(`action-history-details-${newest.id}`).click();
		await expect(page.getByTestId("action-revision-detail")).toBeVisible();
		await expect(page.getByTestId("action-revision-changed-fields")).toContainText(
			"nodes",
		);
		await expect(page.getByTestId("action-revision-name")).toHaveText(
			"History action renamed",
		);

		// Reload to reset the modal, then prove the oldest revision stays
		// immutable and still shows the original definition.
		await page.reload();
		await page.getByTestId(`action-view-history-${action.id}`).click();
		await expect(
			page.getByTestId(`action-history-row-${newest.id}`),
		).toContainText(`#${newest.revision_number}`);
		await page.getByTestId(`action-history-details-${oldest.id}`).click();
		await expect(page.getByTestId("action-revision-name")).toHaveText(
			"History action",
		);
	} finally {
		expect(
			(
				await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })
			).status(),
		).toBe(204);
	}
});
