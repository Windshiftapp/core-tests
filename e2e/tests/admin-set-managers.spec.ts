import {
	createCustomFieldViaAPI,
	createGroupViaAPI,
	createUserViaAPI,
	deleteCustomFieldViaAPI,
} from "../fixtures/api-helpers";
import { type APIRequestContext, expect, test } from "../fixtures/context-path";
import { generateUser } from "../fixtures/test-data";
import { pickUser } from "../pages/teams.page";

/**
 * Admin condition-set and approval-set managers (/admin/condition-sets,
 * /admin/approval-sets). Both list pages were previously only exercised as
 * API setup for other tests. The tests create the backing workflow data via
 * the API, then drive list rendering, search filtering, editor navigation,
 * and deletion through the UI.
 */

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

interface V2Page<T> {
	data: T;
}

interface WorkflowTransition {
	id: number;
	from: { id: number } | null;
	to: { id: number };
}

async function createStatus(
	request: APIRequestContext,
	name: string,
	categoryId: number,
): Promise<number> {
	const response = await request.post("/api/v2/statuses", {
		headers: SEC_FETCH,
		data: { name, category_id: categoryId },
	});
	expect(response.ok(), `create status ${name}`).toBeTruthy();
	return (await response.json()).data.id;
}

async function createWorkflowFixture(request: APIRequestContext, prefix: string) {
	const categoriesResponse = await request.get("/api/v2/status-categories", {
		headers: SEC_FETCH,
	});
	expect(categoriesResponse.ok()).toBeTruthy();
	const categories = (await categoriesResponse.json()).data as Array<{
		id: number;
		is_default: boolean;
	}>;
	const categoryId = categories.find((category) => category.is_default)?.id ?? categories[0].id;

	const reviewStatusId = await createStatus(request, `${prefix}-Review`, categoryId);
	const approvedStatusId = await createStatus(request, `${prefix}-Approved`, categoryId);
	const rejectedStatusId = await createStatus(request, `${prefix}-Rejected`, categoryId);

	const workflowResponse = await request.post("/api/v2/workflows", {
		headers: SEC_FETCH,
		data: { name: `${prefix}-workflow`, description: "admin set managers e2e" },
	});
	expect(workflowResponse.ok(), `create workflow: ${await workflowResponse.text()}`).toBeTruthy();
	const workflowId = (await workflowResponse.json()).data.id;

	const transitionsResponse = await request.put(`/api/v2/workflows/${workflowId}/transitions`, {
		headers: SEC_FETCH,
		data: {
			transitions: [
				{ from_status_id: null, to_status_id: 1 },
				{ from_status_id: 1, to_status_id: reviewStatusId },
				{ from_status_id: reviewStatusId, to_status_id: approvedStatusId },
				{ from_status_id: reviewStatusId, to_status_id: rejectedStatusId },
			],
		},
	});
	expect(transitionsResponse.ok(), "configure workflow").toBeTruthy();
	const transitions = (await transitionsResponse.json()).data as WorkflowTransition[];

	const approveTransitionId = transitions.find(
		(transition) =>
			transition.from?.id === reviewStatusId && transition.to.id === approvedStatusId,
	)!.id;
	const denyTransitionId = transitions.find(
		(transition) =>
			transition.from?.id === reviewStatusId && transition.to.id === rejectedStatusId,
	)!.id;
	const reviewTransitionId = transitions.find(
		(transition) => transition.from?.id === 1 && transition.to.id === reviewStatusId,
	)!.id;

	return {
		workflowId,
		reviewStatusId,
		approvedStatusId,
		rejectedStatusId,
		approveTransitionId,
		denyTransitionId,
		reviewTransitionId,
	};
}

async function createApprovalSet(
	request: APIRequestContext,
	name: string,
	workflowId: number,
	reviewStatusId: number,
	approveTransitionId: number,
	denyTransitionId: number,
	approverUserId: number,
): Promise<number> {
	const response = await request.post("/api/v2/approval-sets", {
		headers: SEC_FETCH,
		data: {
			name,
			workflow_id: workflowId,
			set_statuses: [
				{
					status_id: reviewStatusId,
					approve_transition_id: approveTransitionId,
					deny_transition_id: denyTransitionId,
					step_mode: "sequential",
					steps: [
						{
							display_order: 0,
							name: "Sole approver",
							quorum_mode: "any",
							approver_source: "user",
							approver_user_id: approverUserId,
							allow_self_approval: false,
							on_leave_strategy: "keep",
						},
					],
				},
			],
		},
	});
	expect(response.status(), `create approval set: ${await response.text()}`).toBe(201);
	return (await response.json()).data.id;
}

async function createConditionSet(
	request: APIRequestContext,
	name: string,
	workflowId: number,
	transitionId: number,
): Promise<number> {
	const response = await request.post("/api/v2/condition-sets", {
		headers: SEC_FETCH,
		data: {
			name,
			description: "admin set managers e2e",
			workflow_id: workflowId,
			transition_conditions: [
				{
					transition_id: transitionId,
					logic_mode: "and",
					conditions: ["priority", "legacy_review"].map((field_identifier, display_order) => ({
						condition_type: "field_value",
						mode: "condition",
						display_order,
						config: { field_identifier, pattern: "^High$" },
					})),
				},
			],
		},
	});
	expect(
		response.status(),
		`create condition set: ${await response.text()}`,
	).toBeLessThan(300);
	return (await response.json()).data.id;
}

test.describe("Admin condition and approval set managers", () => {
	test("reselecting the approval workflow preserves draft steps", async ({ page, request }) => {
		const name = `approval-draft-${Date.now()}`;
		const response = await request.post("/api/v2/workflows", {
			headers: SEC_FETCH, data: { name },
		});
		expect(response.ok()).toBeTruthy();
		const id = (await response.json()).data.id;
		try {
			await page.goto("/admin/approval-sets/new");
			const workflow = page.getByTestId("approval-set-workflow");
			const select = async () => {
				await workflow.click();
				await workflow.fill(name);
				await page.getByTestId(`approval-set-workflow-option-${id}`).click();
			};
			await select();
			await page.getByTestId("approval-set-add-status").click();
			await page.getByTestId("approval-step-0-0").click();
			const source = page.getByTestId("approval-approver-source-0-0");
			await source.selectOption("creator");
			await select();
			await expect(source).toHaveValue("creator");
		} finally {
			await request.delete(`/api/v2/workflows/${id}`, { headers: SEC_FETCH });
		}
	});

	test("approval set list filters, edits escalation targets, and deletes", async ({
		page,
		request,
	}) => {
		const stamp = Date.now();
		const prefix = `adm-approval-${stamp}`;
		const approver = await createUserViaAPI(request, generateUser(`apr-${stamp}`));
		const replacement = generateUser("escalation");
		const target = await createUserViaAPI(request, replacement);
		const group = await createGroupViaAPI(request, { name: `${prefix}-group` });
		const field = await createCustomFieldViaAPI(request, { name: `${prefix}-field`, field_type: "user" });
		const fixture = await createWorkflowFixture(request, prefix);
		const setName = `${prefix}-set`;
		const setId = await createApprovalSet(
			request,
			setName,
			fixture.workflowId,
			fixture.reviewStatusId,
			fixture.approveTransitionId,
			fixture.denyTransitionId,
			approver.id,
		);

		try {
			await page.goto("/admin/approval-sets");
		const row = page.getByTestId(`approval-set-row-${setId}`);
		await expect(row).toBeVisible();
		await expect(row).toContainText(setName);

		// Search narrows to matching rows and restores on clear.
		await page.getByTestId("approval-set-search").fill(setName);
		await expect(row).toBeVisible();
		await page.getByTestId("approval-set-search").fill("no-match-at-all");
		await expect(row).toBeHidden();
		await page.getByTestId("approval-set-search").fill(setName);
		await expect(row).toBeVisible();

		// The editor loads the set's own data.
		await page.getByTestId(`approval-set-actions-${setId}`).click();
		await page.getByTestId(`approval-set-edit-${setId}`).click();
		await expect(page).toHaveURL(new RegExp(`/admin/approval-sets/${setId}$`));
		await expect(page.getByTestId("approval-set-name")).toHaveValue(setName);

		const openStep = async () => {
			await page.getByTestId("approval-status-0").click();
			await page.getByTestId("approval-step-0-0").click();
		};
		const save = page.getByTestId("approval-set-save");
		const saveAndReadStep = async () => {
			const responseFor = (method: string) => page.waitForResponse((response) =>
				response.url().endsWith(`/api/v2/approval-sets/${setId}`) &&
				response.request().method() === method,
			);
			const saved = responseFor("PATCH");
			const refreshed = responseFor("GET");
			await save.click();
			const response = await saved;
			expect(response.status(), await response.text()).toBe(200);
			const result = await refreshed;
			await expect(save).toBeDisabled();
			return (await result.json()).data.set_statuses[0].steps[0];
		};
		await openStep();
		await page.getByTestId("approval-escalation-reassign-0-0").click();
		const source = page.getByTestId("approval-escalation-source-0-0");
		await source.selectOption("user");
		const targetPicker = page.getByTestId("approval-escalation-settings-0-0").getByTestId("user-picker-trigger");
		await expect(targetPicker).toBeVisible();
		await save.click();
		await expect(page.getByTestId("toast-message-error")).toContainText("Escalation target: User is required");
		await pickUser(page, targetPicker, target.id, replacement.username);
		expect(await saveAndReadStep()).toMatchObject({
			approver_user_id: approver.id,
			escalation_action: "reassign",
			escalation_target_source: "user",
			escalation_target_user_id: target.id,
			escalation_after_hours: 24,
		});
		await page.reload();
		await openStep();
		await expect(targetPicker).toContainText(replacement.last_name);
		const value = page.getByTestId("approval-escalation-value-0-0");
		for (const [kind, key, option] of [
			["regular_field", "field_identifier", "creator_id"],
			["custom_field", "field_id", String(field.id)],
			["group", "group_id", String(group.id)],
			["role", "role_id", { index: 1 }],
		] as const) {
			await source.selectOption(kind);
			const [selected] = await value.selectOption(option);
			const changed = await saveAndReadStep();
			expect(changed.escalation_target_source).toBe(kind);
			expect(changed[`escalation_target_${key}`]).toBe(kind === "regular_field" ? selected : Number(selected));
			expect(changed.escalation_target_user_id).toBeUndefined();
			expect(changed.approver_user_id).toBe(approver.id);
			await expect(value).toHaveValue(selected);
		}
		await page.getByTestId("approval-escalation-skip_step-0-0").click();
		await expect(source).toBeHidden();
		const skipped = await saveAndReadStep();
		expect(skipped.escalation_action).toBe("skip_step");
		expect(skipped.escalation_target_source).toBeUndefined();
		expect(skipped.escalation_target_role_id).toBeUndefined();

		// Delete from the list after confirming.
		await page.goto("/admin/approval-sets");
		await page.getByTestId(`approval-set-actions-${setId}`).click();
		await page.getByTestId(`approval-set-delete-${setId}`).click();
		await expect(page.getByTestId("dialog-confirm")).toBeVisible();
		await page.getByTestId("dialog-confirm").click();
		await expect(page.getByTestId(`approval-set-row-${setId}`)).toHaveCount(0);

		const listResponse = await request.get("/api/v2/approval-sets", { headers: SEC_FETCH });
		expect(listResponse.ok()).toBeTruthy();
		const remaining = ((await listResponse.json()) as V2Page<Array<{ id: number }>>).data;
		expect(remaining.find((set) => set.id === setId)).toBeUndefined();
		} finally {
			// Remove the catalog fixture; the set itself is already gone via the UI.
			await request.delete(`/api/users/${approver.id}`, { headers: SEC_FETCH });
			await request.delete(`/api/users/${target.id}`, { headers: SEC_FETCH });
			await request.delete(`/api/v2/admin/groups/${group.id}`, { headers: SEC_FETCH });
			await deleteCustomFieldViaAPI(request, field.id);
			await request.delete(`/api/v2/workflows/${fixture.workflowId}`, { headers: SEC_FETCH });
			for (const statusId of [
				fixture.reviewStatusId,
				fixture.approvedStatusId,
				fixture.rejectedStatusId,
			]) {
				await request.delete(`/api/v2/statuses/${statusId}`, { headers: SEC_FETCH });
			}
		}
	});

	test("condition set list renders, filters, opens the editor, and deletes", async ({
		page,
		request,
	}) => {
		const stamp = Date.now();
		const prefix = `adm-condition-${stamp}`;
		const fixture = await createWorkflowFixture(request, prefix);
		const setName = `${prefix}-set`;
		const setId = await createConditionSet(
			request,
			setName,
			fixture.workflowId,
			fixture.reviewTransitionId,
		);

		try {
			await page.goto("/admin/condition-sets");
		const row = page.getByTestId(`condition-set-row-${setId}`);
		await expect(row).toBeVisible();
		await expect(row).toContainText(setName);

		await page.getByTestId("condition-set-search").fill("no-match-at-all");
		await expect(row).toBeHidden();
		await page.getByTestId("condition-set-search").fill(setName);
		await expect(row).toBeVisible();

		// The editor loads the set's own data.
		await page.getByTestId(`condition-set-actions-${setId}`).click();
		await page.getByTestId(`condition-set-edit-${setId}`).click();
		await expect(page).toHaveURL(new RegExp(`/admin/condition-sets/${setId}$`));
		await expect(page.getByTestId("condition-set-name")).toHaveValue(setName);

		const transition = page.getByTestId(`condition-set-transition-${fixture.reviewTransitionId}`);
		const fields = page.getByTestId("field-selector-value");
		const pattern = page.getByTestId(`condition-set-pattern-${fixture.reviewTransitionId}-0`);
		await transition.click();
		await expect(fields).toHaveText(["Priority", "legacy_review"]);
		await page.getByTestId("field-selector-trigger").first().click();
		await page.getByTestId("field-option-priority_id").click();
		await pattern.fill("^2$");
		const save = page.getByTestId("condition-set-save");
		const saved = page.waitForResponse(response =>
			response.url().endsWith(`/api/v2/condition-sets/${setId}`) && response.request().method() !== "GET"
		);
		await save.click();
		expect((await saved).ok()).toBeTruthy();
		await expect(save).toBeDisabled();
		await page.reload();
		await transition.click();
		await expect(fields).toHaveText(["Priority ID", "legacy_review"]);
		await expect(pattern).toHaveValue("^2$");

		// Delete from the list after confirming.
		await page.goto("/admin/condition-sets");
		await page.getByTestId(`condition-set-actions-${setId}`).click();
		await page.getByTestId(`condition-set-delete-${setId}`).click();
		await expect(page.getByTestId("dialog-confirm")).toBeVisible();
		await page.getByTestId("dialog-confirm").click();
		await expect(page.getByTestId(`condition-set-row-${setId}`)).toHaveCount(0);

		const listResponse = await request.get("/api/v2/condition-sets", { headers: SEC_FETCH });
		expect(listResponse.ok()).toBeTruthy();
		const remaining = ((await listResponse.json()) as V2Page<Array<{ id: number }>>).data;
		expect(remaining.find((set) => set.id === setId)).toBeUndefined();
		} finally {
			await request.delete(`/api/v2/workflows/${fixture.workflowId}`, { headers: SEC_FETCH });
			for (const statusId of [
				fixture.reviewStatusId,
				fixture.approvedStatusId,
				fixture.rejectedStatusId,
			]) {
				await request.delete(`/api/v2/statuses/${statusId}`, { headers: SEC_FETCH });
			}
		}
	});
});
