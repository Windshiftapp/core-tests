import {
	authenticateAdminRequest,
	createCollectionViaAPI,
	createCustomFieldViaAPI,
	createItemViaAPI,
	createUserViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

test.describe("Board card user avatars", () => {
	test("renders avatar-mode user fields as one deduplicated group", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const stamp = Date.now();
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`user-avatars-${stamp}`),
		);

		const meResponse = await request.get("/api/auth/me", {
			headers: SEC_FETCH,
		});
		expect(meResponse.ok(), await meResponse.text()).toBeTruthy();
		const me = await meResponse.json();
		const assigneeID = me.user?.id ?? me.id;

		const users: Array<{ id: number }> = [];
		for (const [index, firstName] of ["Bob", "Cara", "Dana"].entries()) {
			users.push(
				await createUserViaAPI(request, {
					email: `bca-${stamp}-${index}@e.test`,
					username: `bca${stamp.toString().slice(-7)}${index}`,
					first_name: firstName,
					last_name: "Avatar",
					password_hash: "password123",
				}),
			);
		}

		const field = await createCustomFieldViaAPI(request, {
			name: `Reviewers ${stamp}`,
			field_type: "multi_user",
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: `Avatar group ${stamp}`,
			assignee_id: assigneeID,
			custom_field_values: { [field.id]: users.map((user) => user.id) },
		});

		const configResponse = await request.put(
			`/api/v2/workspaces/${workspace.id}/board-configuration`,
			{
				headers: SEC_FETCH,
				data: {
					columns: [],
					backlog_status_ids: [],
					list_columns: [],
					card_fields: [
						{
							field_identifier: `custom_field_${field.id}`,
							field_type: "custom",
							display_order: 0,
							display_mode: "avatar",
						},
					],
				},
			},
		);
		expect(configResponse.ok(), await configResponse.text()).toBeTruthy();

		await page.goto(`/workspaces/${workspace.id}/board`);
		const card = page.getByTestId(`board-item-${item.id}`);
		await expect(card).toBeVisible();

		const avatars = card.getByTestId(`board-card-avatars-${item.id}`);
		await expect(avatars).toBeVisible();
		// The assignee and three field users collapse to three avatars plus +1.
		await expect(avatars.getByTestId(/^board-card-avatar-\d+$/)).toHaveCount(3);
		await expect(
			card.getByTestId(`board-card-avatar-overflow-${item.id}`),
		).toHaveText("+1");
		// Avatar mode replaces the text chip instead of duplicating the users.
		await expect(card).not.toContainText("Bob");

		await page.goto(`/workspaces/${workspace.id}/board/configure`);
		await page.getByTestId("board-config-card-fields-tab").click();
		await expect(
			page.getByTestId(`board-card-field-display-custom_field_${field.id}`),
		).toHaveValue("avatar");
	});

	test("hydrates avatar-mode reviewers on a global collection board", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const stamp = Date.now();
		const marker = `global-avatar-${stamp}`;
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`global-user-avatars-${stamp}`),
		);

		const meResponse = await request.get("/api/auth/me", {
			headers: SEC_FETCH,
		});
		expect(meResponse.ok(), await meResponse.text()).toBeTruthy();
		const me = await meResponse.json();
		const assigneeID = me.user?.id ?? me.id;

		const reviewer = await createUserViaAPI(request, {
			email: `bca-global-${stamp}@e.test`,
			username: `bcag${stamp.toString().slice(-7)}`,
			first_name: "Bob",
			last_name: "Avatar",
			password_hash: "password123",
		});
		const field = await createCustomFieldViaAPI(request, {
			name: `Global reviewers ${stamp}`,
			field_type: "multi_user",
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: marker,
			assignee_id: assigneeID,
			custom_field_values: { [field.id]: [reviewer.id] },
		});
		const collection = await createCollectionViaAPI(request, {
			name: `Global avatars ${stamp}`,
			workspace_id: null,
			ql_query: `title ~ "${marker}"`,
		});

		const configResponse = await request.put(
			`/api/v2/collections/${collection.id}/board-configuration`,
			{
				headers: SEC_FETCH,
				data: {
					columns: [],
					backlog_status_ids: [],
					list_columns: [],
					card_fields: [
						{
							field_identifier: `custom_field_${field.id}`,
							field_type: "custom",
							display_order: 0,
							display_mode: "avatar",
						},
					],
				},
			},
		);
		expect(configResponse.ok(), await configResponse.text()).toBeTruthy();

		// A global collection board does not preload the user directory, so this
		// only passes when the visible-card lookup hydrates the field users.
		await page.goto(`/collections/${collection.id}/board`);
		const card = page.getByTestId(`board-item-${item.id}`);
		await expect(card).toBeVisible();
		await expect(
			card.getByTestId(`board-card-avatars-${item.id}`),
		).toBeVisible();
		const avatar = card.getByTestId(`board-card-avatar-${reviewer.id}`);
		await expect(avatar).toBeVisible();
		await expect(avatar).toHaveAttribute("title", "Bob Avatar");
	});
});
