import {
	createCustomFieldViaAPI,
	createItemViaAPI,
	createWorkspaceViaAPI,
	deleteCustomFieldViaAPI,
} from "../fixtures/api-helpers";
import {
	type APIRequestContext,
	expect,
	type Locator,
	type Page,
	test,
} from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";
import { shot } from "../helpers/screenshot";
import { chooseCalendarDate } from "../helpers/calendar";
import { ItemPage } from "../pages/item.page";

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

const LONG_TEXT_VALUE =
	"This custom field value is intentionally long enough to be truncated in the item sidebar.";
const LONG_URL_VALUE =
	"https://example.com/projects/windshift/custom-fields/this-is-a-long-path-that-must-remain-usable";

const SELECT_OPTIONS = {
	next_id: 4,
	items: [
		{ id: 1, label: "Low" },
		{ id: 2, label: "Medium" },
		{ id: 3, label: "High" },
	],
};

test.describe("Custom field rendering and editing", () => {
	test("renders API-seeded values and edits scalar custom fields in item detail", async ({
		page,
		request,
	}) => {
		const suffix = `${Date.now()}-${Math.floor(Math.random() * 10000)}`;
		const createdFieldIds: number[] = [];

		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`cf-render-${suffix}`),
		);

		const screen = await createScreen(request, `E2E CF screen ${suffix}`);

		const fields = await Promise.all([
			createField(request, createdFieldIds, `E2E Text ${suffix}`, "text"),
			createField(
				request,
				createdFieldIds,
				`E2E Textarea ${suffix}`,
				"textarea",
			),
			createField(request, createdFieldIds, `E2E URL text ${suffix}`, "text"),
			createField(request, createdFieldIds, `E2E Number ${suffix}`, "number"),
			createField(request, createdFieldIds, `E2E Date ${suffix}`, "date"),
			createField(
				request,
				createdFieldIds,
				`E2E Select ${suffix}`,
				"select",
				JSON.stringify(SELECT_OPTIONS),
			),
			createField(
				request,
				createdFieldIds,
				`E2E Multiselect ${suffix}`,
				"multiselect",
				JSON.stringify(SELECT_OPTIONS),
			),
			createField(request, createdFieldIds, `Region ${suffix}`, "cascading_select", JSON.stringify({
				next_id: 5,
				require_child: true,
				items: [
					{ id: 1, label: "Sales / Marketing" },
					{ id: 2, label: "Support" },
					{ id: 3, label: "EU", parent_id: 1 },
					{ id: 4, label: "EU", parent_id: 2 },
				],
			})),
		]);
		const [
			textField,
			textareaField,
			urlTextField,
			numberField,
			dateField,
			selectField,
			multiselectField,
			cascadingField,
		] = fields;

		await updateScreenFields(
			request,
			screen.id,
			fields.map((field, index) => ({
				field_type: "custom",
				field_identifier: String(field.id),
				display_order: index,
				is_required: false,
				field_width: "full",
			})),
		);

		const configSet = await createConfigurationSet(request, {
			name: `E2E CF config ${suffix}`,
			description: "Exercises custom field item rendering/editing in browser",
			workspace_ids: [workspace.id],
			create_screen_id: screen.id,
			edit_screen_id: screen.id,
			view_screen_id: screen.id,
		});

		const item = await createItemViaAPI(request, workspace.id, {
			title: `E2E custom field item ${suffix}`,
			description:
				"Seeded via API so the browser test focuses on rendering and inline editing.",
			custom_field_values: {
				[textField.id]: LONG_TEXT_VALUE,
				[textareaField.id]: "Initial long value",
				[urlTextField.id]: LONG_URL_VALUE,
				[numberField.id]: 7.5,
				[dateField.id]: "2026-05-15",
				[selectField.id]: 2,
				[multiselectField.id]: [1, 3],
				[cascadingField.id]: 3,
			},
		});

		try {
			const itemPage = new ItemPage(page);
			await itemPage.gotoWorkspaceBacklog(String(workspace.id));
			await itemPage.openItemDetailModal(item.title);
			const dialog = page.getByTestId("item-detail");

			await expect(dialog).toContainText(`E2E Text ${suffix}`);
			await expect(dialog).toContainText(LONG_TEXT_VALUE);
			await expect(dialog).toContainText(`E2E Textarea ${suffix}`);
			await expect(dialog).toContainText("Initial long value");
			await expect(dialog).toContainText(`E2E URL text ${suffix}`);
			const urlLink = dialog.getByTestId(
				`item-custom-field-value-${urlTextField.id}`,
			);
			await expect(urlLink).toHaveAttribute("href", LONG_URL_VALUE);
			await expect(urlLink).toHaveAttribute("target", "_blank");
			await expect(urlLink).toHaveAttribute("rel", /noopener/);
			await expect(dialog).toContainText(`E2E Number ${suffix}`);
			await expect(dialog).toContainText("7.5");
			await expect(dialog).toContainText(`E2E Date ${suffix}`);
			await expect(dialog).toContainText("May 15, 2026");
			await expect(dialog).toContainText(`E2E Select ${suffix}`);
			await expect(dialog).toContainText("Medium");
			await expect(dialog).toContainText(`E2E Multiselect ${suffix}`);
			await expect(dialog).toContainText("Low, High");
			const region = dialog.getByTestId(`item-custom-field-edit-${cascadingField.id}`);
			await expect(region).toContainText("Sales / Marketing › EU");
			await region.click();
			await page.getByTestId(`custom-field-${cascadingField.id}-option-2`).click();
			const child = page.getByTestId(`custom-field-${cascadingField.id}-option-4`);
			await expect(child).toBeVisible();
			await expect(page.getByTestId(`custom-field-${cascadingField.id}-option-3`)).toHaveCount(0);
			await child.click();
			await expect(region).toContainText("Support › EU");

			const longTextValue = dialog.getByTestId(
				`item-custom-field-edit-${textField.id}`,
			);
			await longTextValue.hover();
			await expect(page.getByTestId("tooltip")).toHaveText(LONG_TEXT_VALUE);

			await urlLink.hover();
			await expect(page.getByTestId("tooltip")).toHaveText(LONG_URL_VALUE);
			await shot(page, "01-seeded-custom-field-rendering", { fullPage: true });

			await editSingleLineTextField(
				page,
				dialog,
				textField.id,
				"Edited text value",
			);
			await expect(dialog).toContainText("Edited text value");

			await editCommittedField(
				page,
				dialog,
				textareaField.id,
				"Edited multiline value",
			);
			await expect(dialog).toContainText("Edited multiline value");

			await editNumberField(page, dialog, numberField.id, "42.25");
			await expect(dialog).toContainText("42.25");

			await editTextLikeField(page, dialog, dateField.id, "2026-06-20");
			await expect(dialog).toContainText("Jun 20, 2026");
			await shot(page, "02-edited-custom-field-values", { fullPage: true });

			const refreshed = await request.get(`/api/v2/items/${item.id}`, {
				headers: SEC_FETCH,
			});
			expect(
				refreshed.ok(),
				`reload item: ${refreshed.status()} ${await refreshed.text()}`,
			).toBeTruthy();
			const refreshedItem = (await refreshed.json()).data;
			expect(refreshedItem.custom_field_values[String(cascadingField.id)]).toBe(4);
			expect(refreshedItem.custom_field_values[String(textField.id)]).toBe(
				"Edited text value",
			);
			expect(refreshedItem.custom_field_values[String(textareaField.id)]).toBe(
				"Edited multiline value",
			);
			expect(refreshedItem.custom_field_values[String(numberField.id)]).toBe(
				42.25,
			);
			expect(refreshedItem.custom_field_values[String(dateField.id)]).toBe(
				"2026-06-20",
			);
		} finally {
			await request
				.delete(`/api/configuration-sets/${configSet.id}`, {
					headers: SEC_FETCH,
				})
				.catch(() => {});
			await request
				.delete(`/api/screens/${screen.id}`, { headers: SEC_FETCH })
				.catch(() => {});
			for (const fieldId of createdFieldIds.reverse()) {
				await deleteCustomFieldViaAPI(request, fieldId).catch(() => {});
			}
		}
	});

	test("multi-value sidebar fields save once on switching fields and discard on Escape", async ({
		page,
		request,
	}) => {
		const suffix = Date.now();
		const ids: number[] = [];
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`cf-multi-${suffix}`),
		);
		const screen = await createScreen(request, `E2E multi ${suffix}`);
		const users = await createField(
			request,
			ids,
			`Reviewers ${suffix}`,
			"multi_user",
		);
		const tags = await createField(
			request,
			ids,
			`Tags ${suffix}`,
			"multiselect",
			JSON.stringify(SELECT_OPTIONS),
		);
		await updateScreenFields(
			request,
			screen.id,
			ids.map((id, index) => ({
				field_type: "custom",
				field_identifier: String(id),
				display_order: index,
				is_required: false,
				field_width: "full",
			})),
		);
		const config = await createConfigurationSet(request, {
			name: `E2E multi config ${suffix}`,
			description: "Multi-value sidebar editing",
			workspace_ids: [workspace.id],
			create_screen_id: screen.id,
			edit_screen_id: screen.id,
			view_screen_id: screen.id,
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: `E2E multi item ${suffix}`,
			custom_field_values: { [tags.id]: [1] },
		});
		try {
			const itemPage = new ItemPage(page);
			await itemPage.gotoWorkspaceBacklog(String(workspace.id));
			await itemPage.openItemDetailModal(item.title);
			const dialog = page.getByTestId("item-detail");
			const tagField = dialog.getByTestId(`item-custom-field-edit-${tags.id}`);
			const reviewers = dialog.getByTestId(
				`item-custom-field-display-${users.id}`,
			);
			const tag = (id: number) =>
				page.getByTestId(`custom-field-${tags.id}-option-${id}`);
			const updates: unknown[] = [];
			page.on("request", (req) => {
				if (
					req.method() === "PATCH" &&
					req.url().endsWith(`/api/v2/items/${item.id}`)
				) {
					updates.push(req.postDataJSON().custom_field_values);
				}
			});

			await tagField.click();
			await tag(2).click();
			await expect(tag(2)).toHaveAttribute("aria-selected", "true");
			await tag(1).click();
			await expect(tag(1)).toHaveAttribute("aria-selected", "false");
			await tag(3).click();
			expect(updates).toEqual([]);

			await reviewers.click();
			await expect(tagField).toHaveText("Medium, High");
			const search = page.getByTestId("user-picker-search");
			await expect(search).toBeFocused();
			const user = page.getByTestId(/^user-picker-option-\d+$/).first();
			await user.click();
			await expect(user).toHaveAttribute("aria-selected", "true");
			await expect(search).toBeFocused();
			await page.keyboard.press("Tab");
			await expect(search).not.toBeFocused();
			await expect(user).toBeVisible();
			await page.keyboard.press("Escape");
			await expect(reviewers).toBeVisible();

			await tagField.click();
			await tag(1).click();
			await page.keyboard.press("Tab");
			await expect(tag(1)).toBeVisible();
			await page.keyboard.press("Escape");
			await expect(tagField).toHaveText("Medium, High");

			await tagField.click();
			await tag(1).click();
			await page.getByTestId("item-title-edit").click();
			await expect(tagField).toHaveText("Medium, High, Low");
			expect(updates).toEqual([
				{ [tags.id]: [2, 3] },
				{ [tags.id]: [2, 3, 1] },
			]);
		} finally {
			for (const path of [
				`/api/v2/workspaces/${workspace.id}`,
				`/api/configuration-sets/${config.id}`,
				`/api/screens/${screen.id}`,
			]) {
				const response = await request.delete(path, { headers: SEC_FETCH });
				expect(response.ok(), `delete ${path}: ${response.status()}`).toBe(true);
			}
			for (const id of ids) await deleteCustomFieldViaAPI(request, id);
		}
	});

	// WI-1793: the sidebar's date branch must keep saving on change, not on
	// blur. A refactor that routes dates through the deferred free-form path
	// would leave the change unsaved until blur, so this waits for the PATCH
	// before any blur happens.
	test("date custom fields save on change in item detail", async ({
		page,
		request,
	}) => {
		const suffix = `${Date.now()}-${Math.floor(Math.random() * 10000)}`;
		const createdFieldIds: number[] = [];

		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`cf-date-${suffix}`),
		);
		const screen = await createScreen(request, `E2E date screen ${suffix}`);
		const dateField = await createField(
			request,
			createdFieldIds,
			`E2E Date only ${suffix}`,
			"date",
		);
		await updateScreenFields(request, screen.id, [
			{
				field_type: "custom",
				field_identifier: String(dateField.id),
				display_order: 0,
				is_required: false,
				field_width: "full",
			},
		]);
		const configSet = await createConfigurationSet(request, {
			name: `E2E date config ${suffix}`,
			description: "Pins the sidebar date custom-field save contract",
			workspace_ids: [workspace.id],
			create_screen_id: screen.id,
			edit_screen_id: screen.id,
			view_screen_id: screen.id,
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: `E2E date item ${suffix}`,
			custom_field_values: { [dateField.id]: "2026-05-15" },
		});

		try {
			const itemPage = new ItemPage(page);
			await itemPage.gotoWorkspaceBacklog(String(workspace.id));
			await itemPage.openItemDetailModal(item.title);
			const dialog = page.getByTestId("item-detail");

			await expect(dialog).toContainText(`E2E Date only ${suffix}`);
			await expect(dialog).toContainText("May 15, 2026");

			await dialog.getByTestId(`item-custom-field-edit-${dateField.id}`).click();
			const input = dialog.getByTestId(`custom-field-input-${dateField.id}`);
			await expect(input).toBeVisible();
			await expect(input).toHaveAttribute("role", "combobox");

			const savePromise = page.waitForResponse(
				(res) =>
					res.request().method() === "PATCH" &&
					/\/api\/v2\/items\/\d+$/.test(res.url()),
			);
			await input.click();
			await chooseCalendarDate(page, `custom-field-input-${dateField.id}`, "2026-06-20");
			const save = await savePromise;
			expect(
				save.ok(),
				`date custom field save: ${save.status()} ${await save.text()}`,
			).toBeTruthy();
			await expect(input).toBeHidden({ timeout: 10000 });
			await expect(dialog).toContainText("Jun 20, 2026");
			await shot(page, "03-date-custom-field-saved-on-change", {
				fullPage: true,
			});

			const refreshed = await request.get(`/api/v2/items/${item.id}`, {
				headers: SEC_FETCH,
			});
			expect(refreshed.ok()).toBeTruthy();
			const refreshedItem = (await refreshed.json()).data;
			expect(refreshedItem.custom_field_values[String(dateField.id)]).toBe(
				"2026-06-20",
			);
		} finally {
			await request
				.delete(`/api/configuration-sets/${configSet.id}`, {
					headers: SEC_FETCH,
				})
				.catch(() => {});
			await request
				.delete(`/api/screens/${screen.id}`, { headers: SEC_FETCH })
				.catch(() => {});
			for (const fieldId of createdFieldIds.reverse()) {
				await deleteCustomFieldViaAPI(request, fieldId).catch(() => {});
			}
		}
	});

	// WI-1793: the sidebar keeps one custom-field editor open at a time. Opening
	// a second field must close the first instead of stacking editors.
	test("opening a second custom field closes the first editor", async ({
		page,
		request,
	}) => {
		const suffix = `${Date.now()}-${Math.floor(Math.random() * 10000)}`;
		const createdFieldIds: number[] = [];

		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`cf-single-editor-${suffix}`),
		);
		const screen = await createScreen(request, `E2E single editor ${suffix}`);
		const [firstField, secondField] = await Promise.all([
			createField(request, createdFieldIds, `E2E First ${suffix}`, "text"),
			createField(request, createdFieldIds, `E2E Second ${suffix}`, "text"),
		]);
		await updateScreenFields(
			request,
			screen.id,
			[firstField, secondField].map((field, index) => ({
				field_type: "custom",
				field_identifier: String(field.id),
				display_order: index,
				is_required: false,
				field_width: "full",
			})),
		);
		const configSet = await createConfigurationSet(request, {
			name: `E2E single editor config ${suffix}`,
			description: "Pins the sidebar's single-active custom-field editor rule",
			workspace_ids: [workspace.id],
			create_screen_id: screen.id,
			edit_screen_id: screen.id,
			view_screen_id: screen.id,
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: `E2E single editor item ${suffix}`,
			custom_field_values: {
				[firstField.id]: "first value",
				[secondField.id]: "second value",
			},
		});

		try {
			const itemPage = new ItemPage(page);
			await itemPage.gotoWorkspaceBacklog(String(workspace.id));
			await itemPage.openItemDetailModal(item.title);
			const dialog = page.getByTestId("item-detail");

			const firstInput = dialog.getByTestId(
				`custom-field-input-${firstField.id}`,
			);
			await dialog
				.getByTestId(`item-custom-field-edit-${firstField.id}`)
				.click();
			await expect(firstInput).toBeVisible();

			const secondInput = dialog.getByTestId(
				`custom-field-input-${secondField.id}`,
			);
			await dialog
				.getByTestId(`item-custom-field-edit-${secondField.id}`)
				.click();
			await expect(secondInput).toBeVisible();
			await expect(firstInput).toHaveCount(0);

			// Escape cancels the open editor and restores the stored value.
			await secondInput.press("Escape");
			await expect(secondInput).toHaveCount(0);
			await expect(
				dialog.getByTestId(`item-custom-field-edit-${secondField.id}`),
			).toHaveText("second value");
		} finally {
			await request
				.delete(`/api/configuration-sets/${configSet.id}`, {
					headers: SEC_FETCH,
				})
				.catch(() => {});
			await request
				.delete(`/api/screens/${screen.id}`, { headers: SEC_FETCH })
				.catch(() => {});
			for (const fieldId of createdFieldIds.reverse()) {
				await deleteCustomFieldViaAPI(request, fieldId).catch(() => {});
			}
		}
	});

	// WI-2269: richtext stores Markdown and renders formatted content instead of
	// the raw source. Editing goes through the Milkdown editor, which must
	// initialize in the production bundle and commit the deferred draft.
	test("renders and edits a richtext custom field", async ({ page, request }) => {
		const suffix = `${Date.now()}-${Math.floor(Math.random() * 10000)}`;
		const createdFieldIds: number[] = [];

		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`cf-richtext-${suffix}`),
		);
		const screen = await createScreen(
			request,
			`E2E CF richtext screen ${suffix}`,
		);
		const field = await createField(
			request,
			createdFieldIds,
			`E2E Rich text ${suffix}`,
			"richtext",
		);
		await updateScreenFields(request, screen.id, [
			{
				field_type: "custom",
				field_identifier: String(field.id),
				display_order: 0,
				is_required: false,
				field_width: "full",
			},
		]);
		const configSet = await createConfigurationSet(request, {
			name: `E2E CF richtext config ${suffix}`,
			description: "Exercises richtext rendering/editing in browser",
			workspace_ids: [workspace.id],
			create_screen_id: screen.id,
			edit_screen_id: screen.id,
			view_screen_id: screen.id,
		});

		const item = await createItemViaAPI(request, workspace.id, {
			title: `E2E richtext item ${suffix}`,
			description: "Seeded via API so the browser test focuses on richtext.",
			custom_field_values: {
				[field.id]: "# Release notes\n\n**bold** content",
			},
		});

		try {
			const itemPage = new ItemPage(page);
			await itemPage.gotoWorkspaceBacklog(String(workspace.id));
			await itemPage.openItemDetailModal(item.title);
			const dialog = page.getByTestId("item-detail");

			// Formatted Markdown, not the raw source.
			const display = dialog.getByTestId(`custom-field-display-${field.id}`);
			await expect(display).toBeVisible();
			await expect(display).toContainText("Release notes");
			await expect(display).toContainText("bold");
			await expect(display).not.toContainText("**");
			await shot(page, "01-richtext-rendered", { fullPage: true });

			// Editing mounts the Milkdown editor in the production bundle.
			const editTrigger = dialog.getByTestId(`item-custom-field-edit-${field.id}`);
			await editTrigger.click();
			const editor = dialog.getByTestId(`custom-field-input-${field.id}`);
			await expect(editor).toBeVisible();
			await editor.click();
			await page.keyboard.press("ControlOrMeta+End");
			await page.keyboard.type(" updated");

			// Clicking the field label (outside the editor) commits the draft.
			const responsePromise = page.waitForResponse(
				(res) =>
					res.request().method() === "PATCH" &&
					/\/api\/v2\/items\/\d+$/.test(res.url()),
			);
			await editTrigger.click();
			const response = await responsePromise;
			expect(
				response.ok(),
				`richtext save: ${response.status()} ${await response.text()}`,
			).toBeTruthy();

			const refreshed = await request.get(`/api/v2/items/${item.id}`, {
				headers: SEC_FETCH,
			});
			expect(
				refreshed.ok(),
				`reload item: ${refreshed.status()} ${await refreshed.text()}`,
			).toBeTruthy();
			const refreshedItem = (await refreshed.json()).data;
			const stored = refreshedItem.custom_field_values[String(field.id)] as string;
			expect(stored).toContain("updated");
			expect(stored).toContain("Release notes");
		} finally {
			await request
				.delete(`/api/configuration-sets/${configSet.id}`, {
					headers: SEC_FETCH,
				})
				.catch(() => {});
			await request
				.delete(`/api/screens/${screen.id}`, { headers: SEC_FETCH })
				.catch(() => {});
			for (const fieldId of createdFieldIds.reverse()) {
				await deleteCustomFieldViaAPI(request, fieldId).catch(() => {});
			}
		}
	});
});

async function createField(
	request: APIRequestContext,
	createdFieldIds: number[],
	name: string,
	fieldType: string,
	options?: string,
) {
	const field = await createCustomFieldViaAPI(request, {
		name,
		field_type: fieldType,
		options,
		required: false,
	});
	createdFieldIds.push(field.id);
	return field;
}

async function createScreen(request: APIRequestContext, name: string) {
	const response = await request.post("/api/screens", {
		headers: SEC_FETCH,
		data: { name, description: "E2E custom field rendering/editing screen" },
	});
	expect(
		response.ok(),
		`create screen: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	return response.json();
}

async function updateScreenFields(
	request: APIRequestContext,
	screenId: number,
	fields: Array<{
		field_type: string;
		field_identifier: string;
		display_order: number;
		is_required: boolean;
		field_width: string;
	}>,
) {
	const response = await request.put(`/api/screens/${screenId}/fields`, {
		headers: SEC_FETCH,
		data: fields,
	});
	expect(
		response.ok(),
		`update screen fields: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
}

async function createConfigurationSet(
	request: APIRequestContext,
	data: {
		name: string;
		description: string;
		workspace_ids: number[];
		create_screen_id: number;
		edit_screen_id: number;
		view_screen_id: number;
	},
) {
	const response = await request.post("/api/configuration-sets", {
		headers: SEC_FETCH,
		data,
	});
	expect(
		response.ok(),
		`create configuration set: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	return response.json();
}

async function editTextLikeField(
	page: Page,
	dialog: Locator,
	fieldId: number,
	value: string,
) {
	await dialog.getByTestId(`item-custom-field-edit-${fieldId}`).click();
	const input = dialog.getByTestId(`custom-field-input-${fieldId}`);
	await expect(input).toBeVisible();

	const responsePromise = page.waitForResponse(
		(res) =>
			res.request().method() === "PATCH" && /\/api\/v2\/items\/\d+$/.test(res.url()),
	);
	await input.click();
	await chooseCalendarDate(page, `custom-field-input-${fieldId}`, value);
	const response = await responsePromise;
	expect(
		response.ok(),
		`custom field save: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	await expect(input).toBeHidden({ timeout: 10000 });
}

async function editCommittedField(
	page: Page,
	dialog: Locator,
	fieldId: number,
	value: string,
) {
	await dialog.getByTestId(`item-custom-field-edit-${fieldId}`).click();
	const input = dialog.getByTestId(`custom-field-input-${fieldId}`);
	await expect(input).toBeVisible();

	await input.fill(value);

	const responsePromise = page.waitForResponse(
		(res) =>
			res.request().method() === "PATCH" && /\/api\/v2\/items\/\d+$/.test(res.url()),
	);
	await input.blur();
	const response = await responsePromise;
	expect(
		response.ok(),
		`custom field save: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	await expect(input).toBeHidden({ timeout: 10000 });
}

async function editNumberField(
	page: Page,
	dialog: Locator,
	fieldId: number,
	value: string,
) {
	await dialog.getByTestId(`item-custom-field-edit-${fieldId}`).click();
	const input = dialog.getByTestId(`custom-field-input-${fieldId}`);
	await expect(input).toBeFocused();

	await input.press("ControlOrMeta+A");
	await input.pressSequentially(value);

	// Typing several digits must keep the editor open (GH #275).
	await expect(input).toBeFocused();
	await expect(input).toHaveValue(value);

	const responsePromise = page.waitForResponse(
		(res) =>
			res.request().method() === "PATCH" && /\/api\/v2\/items\/\d+$/.test(res.url()),
	);
	await input.press("Enter");
	const response = await responsePromise;
	expect(
		response.ok(),
		`custom field save: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	await expect(input).toBeHidden({ timeout: 10000 });
}

async function editSingleLineTextField(
	page: Page,
	dialog: Locator,
	fieldId: number,
	value: string,
) {
	await dialog.getByTestId(`item-custom-field-edit-${fieldId}`).click();
	const input = dialog.getByTestId(`custom-field-input-${fieldId}`);
	await expect(input).toBeFocused();

	await input.press("ControlOrMeta+A");
	await input.pressSequentially(value);

	await expect(input).toBeFocused();
	await expect(input).toHaveValue(value);

	const responsePromise = page.waitForResponse(
		(res) =>
			res.request().method() === "PATCH" && /\/api\/v2\/items\/\d+$/.test(res.url()),
	);
	await input.press("Enter");
	const response = await responsePromise;
	expect(
		response.ok(),
		`custom field save: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	await expect(input).toBeHidden({ timeout: 10000 });
}
