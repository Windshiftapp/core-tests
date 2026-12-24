import {
	createActionViaAPI,
	saveAction,
	selectNodeByType,
} from "../fixtures/action-editor-helpers";
import {
	createItemViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

const headers = { "Sec-Fetch-Site": "same-origin" };

test("creates, saves, reopens and executes a script with visible output and revision history", async ({
	page,
	request,
}, testInfo) => {
	await page.setViewportSize({ width: 1920, height: 1080 });
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`script-${testInfo.testId}`),
	);
	const item = await createItemViaAPI(request, workspace.id, {
		title: "Script browser target",
	});
	const source = `const res = windshift.api.request({ method: 'POST', path: '/items/' + context.item_id + '/comments', body: { content: 'Browser script wrote once', is_private: true } });
console.log('comment status', res.status);
return { status: res.status, marker: 'browser-result' };`;
	try {
		await page.goto(`/workspaces/${workspace.id}/actions`);
		await page.getByTestId("actions-create").click();
		await page.locator("#action-name").fill("Browser script action");
		await page.getByTestId("action-create-submit").click();
		await expect(page).toHaveURL(
			new RegExp(`/workspaces/${workspace.id}/actions/\\d+$`),
		);
		const actionId = Number(new URL(page.url()).pathname.split("/").pop());
		await expect(page.getByTestId("action-editor-canvas")).toBeVisible();
		await selectNodeByType(page, "trigger");
		await page.locator("#config-trigger-type-0").click();
		await page.locator("#config-trigger-type-0-option-manual").click();
		await page.getByTestId("action-palette-execute_script").click();
		await page.locator("#execute-script-source").fill(source);
		await page
			.getByTestId("execute-script-output-variable")
			.fill("browser_output");
		await page.getByTestId("execute-script-max-calls").fill("2");
		await page.getByTestId("action-editor-clear-selection").click();
		await page
			.getByTestId("action-node-trigger")
			.getByTestId("action-node-handle-output")
			.click();
		await page
			.getByTestId("action-node-execute_script")
			.getByTestId("action-node-handle-input")
			.click();
		await expect(page.getByTestId("action-edge")).toHaveCount(1);
		await saveAction(page, workspace.id, actionId);

		await page.goto(`/workspaces/${workspace.id}/actions/${actionId}`);
		await selectNodeByType(page, "execute_script");
		await expect(page.locator("#execute-script-source")).toHaveValue(source);
		await expect(
			page.getByTestId("execute-script-output-variable"),
		).toHaveValue("browser_output");
		await expect(page.getByTestId("execute-script-max-calls")).toHaveValue("2");
		await expect(page.getByTestId("action-edge")).toHaveCount(1);

		await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
		await expect(page.getByTestId("comments-section")).not.toContainText(
			"Browser script wrote once",
		);
		await page.goto(`/workspaces/${workspace.id}/actions`);
		const card = page.getByTestId(`action-card-${actionId}`);
		await card.getByTestId("action-toggle").click();
		await expect(card).toContainText("Enabled");
		await card.getByTestId("action-test").click();
		await page.getByTestId("item-picker-trigger").click();
		await page.getByTestId("action-test-item-search").fill(item.title);
		await page.getByTestId(`action-test-item-${item.id}`).click();
		await page.getByTestId("action-test-execute").click();
		await expect(page.getByTestId("action-test-execute")).toHaveCount(0);
		await card.getByTestId("action-view-logs").click();
		await expect(page.getByTestId("action-logs")).toContainText("Completed");
		await page.getByTestId("action-log-details").click();
		const trace = page.getByTestId("action-execution-trace");
		await expect(trace).toBeVisible();
		await expect(trace.getByTestId("action-script-result")).toContainText(
			"browser-result",
		);
		await expect(trace.getByTestId("action-script-console")).toContainText(
			"comment status 201",
		);
		await expect(trace.getByTestId("action-script-api-calls")).toContainText(
			"1",
		);
		await expect(trace).not.toContainText("crw_");
		await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
		await expect(page.getByTestId("comments-section")).toContainText(
			"Browser script wrote once",
		);
		await page.reload();
		await expect(page.getByTestId("comments-section")).toContainText(
			"Browser script wrote once",
		);

		await page.goto(`/workspaces/${workspace.id}/actions`);
		await page.getByTestId(`action-view-history-${actionId}`).click();
		await expect(page.getByTestId("action-history")).toBeVisible();
		const rows = page.getByTestId(/^action-history-row-/);
		await expect(rows).toHaveCount(3);
		await rows
			.first()
			.getByTestId(/^action-history-details-/)
			.click();
		await expect(page.getByTestId("action-revision-detail")).toContainText(
			"browser-result",
		);
		await page.reload();
		await page.getByTestId(`action-view-history-${actionId}`).click();
		await rows
			.last()
			.getByTestId(/^action-history-details-/)
			.click();
		await expect(page.getByTestId("action-revision-detail")).not.toContainText(
			"browser-result",
		);
	} finally {
		expect(
			(
				await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })
			).status(),
		).toBe(204);
	}
});

test("shows partial script writes as reconciliation-required with console progress", async ({
	page,
	request,
}, testInfo) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`partial-${testInfo.testId}`),
	);
	try {
		const item = await createItemViaAPI(request, workspace.id, {
			title: "Partial script target",
		});
		const action = await createActionViaAPI(request, workspace.id, {
			name: "Partial script",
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
					node_type: "execute_script",
					node_config: JSON.stringify({
						source: `windshift.api.request({method:'POST',path:'/items/' + context.item_id + '/comments',body:{content:'Partial browser write',is_private:true}}); console.log('write committed'); throw new Error('after write');`,
					}),
					position_x: 250,
					position_y: 0,
				},
			],
			edges: [{ source_node_id: -1, target_node_id: -2, edge_type: "default" }],
		});
		await page.goto(`/workspaces/${workspace.id}/actions`);
		const card = page.getByTestId(`action-card-${action.id}`);
		await card.getByTestId("action-test").click();
		await page.getByTestId("item-picker-trigger").click();
		await page.getByTestId("action-test-item-search").fill(item.title);
		await page.getByTestId(`action-test-item-${item.id}`).click();
		await page.getByTestId("action-test-execute").click();
		await expect(page.getByTestId("action-test-execute")).toHaveCount(0);
		await card.getByTestId("action-view-logs").click();
		await expect(page.getByTestId("action-logs")).toContainText(
			"Reconciliation required",
		);
		await page.getByTestId("action-log-details").click();
		const trace = page.getByTestId("action-execution-trace");
		await expect(
			trace.getByTestId("action-script-reconciliation"),
		).toContainText("Reconciliation required");
		await expect(trace).toContainText("after write");
		await expect(trace.getByTestId("action-script-console")).toContainText(
			"write committed",
		);
		await expect(trace.getByTestId("action-script-api-calls")).toContainText(
			"1",
		);
		await expect(trace.getByTestId("action-script-result")).toHaveCount(0);
		await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
		await expect(page.getByTestId("comments-section")).toContainText(
			"Partial browser write",
		);
	} finally {
		expect(
			(
				await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })
			).status(),
		).toBe(204);
	}
});
