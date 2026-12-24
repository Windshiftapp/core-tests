import { expect, test } from "../fixtures/context-path";
import {
	createCustomFieldViaAPI,
	createItemViaAPI,
	createItemsViaAPI,
	createPriorityViaAPI,
	createWorkspaceViaAPI,
	deleteCustomFieldViaAPI,
	deletePriorityViaAPI,
} from "../fixtures/api-helpers";
import { preferenceSave } from "../helpers/preferences";

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

/**
 * GH #277: the list view groups work items by a field and sums visible numeric
 * columns per group and across all matching rows. Collapsed groups and the
 * chosen group field are personal view state.
 */
test.describe("List view grouping and aggregation", () => {
	test("groups rows, sums numeric columns, collapses groups, and restores the view", async ({
		page,
		request,
	}) => {
		const stamp = Date.now();
		const workspace = await createWorkspaceViaAPI(request, {
			name: `list-group-${stamp}`,
			key: `LG${stamp.toString().slice(-6)}`.toUpperCase(),
			description: "GH #277 list grouping",
		});

		const high = await createPriorityViaAPI(request, {
			name: `High ${stamp}`,
			sort_order: 10,
		});
		const low = await createPriorityViaAPI(request, {
			name: `Low ${stamp}`,
			sort_order: 30,
		});

		const customerField = await createCustomFieldViaAPI(request, {
			name: `Customer ${stamp}`,
			field_type: "select",
			required: false,
			options: JSON.stringify({
				next_id: 3,
				items: [
					{ id: 1, label: "Customer A" },
					{ id: 2, label: "Customer B" },
				],
			}),
		});
		const costField = await createCustomFieldViaAPI(request, {
			name: `Cost ${stamp}`,
			field_type: "number",
			required: false,
		});

		const configResponse = await request.put(
			`/api/v2/workspaces/${workspace.id}/board-configuration`,
			{
				headers: SEC_FETCH,
				data: {
					columns: [],
					backlog_status_ids: [],
					list_columns: [
						{ field_identifier: "key", field_type: "system", display_order: 0, width: 1 },
						{ field_identifier: "title", field_type: "system", display_order: 1, width: 4 },
						{ field_identifier: "priority", field_type: "system", display_order: 2, width: 2 },
						{
							field_identifier: String(costField.id),
							field_type: "custom",
							display_order: 3,
							width: 2,
						},
					],
				},
			},
		);
		expect(
			configResponse.ok(),
			`save list config: ${configResponse.status()} ${await configResponse.text()}`,
		).toBeTruthy();

		const createItem = (
			title: string,
			priorityId: number | null,
			customerOption: number | null,
			cost: number,
		) =>
			createItemViaAPI(request, workspace.id, {
				title: `${title} ${stamp}`,
				...(priorityId ? { priority_id: priorityId } : {}),
				custom_field_values: {
					[String(costField.id)]: cost,
					...(customerOption
						? { [String(customerField.id)]: customerOption }
						: {}),
				},
			});

		const highOne = await createItem("High A", high.id, 1, 100);
		const highTwo = await createItem("High B", high.id, 2, 50);
		const lowA = await createItem("Low A", low.id, 1, 20);
		await createItem("No priority", null, null, 10);

		const highGroupKey = `system:priority:${high.id}`;
		const highGroupTestId = `list-group-${highGroupKey}`;
		const customerATestId = `list-group-custom:${customerField.id}:1`;
		const customerBTestId = `list-group-custom:${customerField.id}:2`;
		const noValueTestId = `list-group-custom:${customerField.id}:none`;
		const sumTestId = (groupTestId: string) => `${groupTestId}-sum-${costField.id}`;

		try {
			await page.goto(`/workspaces/${workspace.id}/list`);
			await expect(page.getByTestId(/^workspace-item-row-/)).toHaveCount(4);

			// Aggregation works without grouping: the visible numeric column gets
			// an overall total row.
			await expect(page.getByTestId(`list-total-sum-${costField.id}`)).toHaveText("180");

			// Group by the custom select field. The item without a value lands in
			// the no-value group, which stays last.
			await page.getByTestId("list-group-selector").click();
			const fieldSearch = page.getByTestId("list-group-selector-search");
			await expect(fieldSearch).toBeFocused();
			await fieldSearch.fill(`customer ${stamp}`);
			await expect(page.getByTestId(`list-group-by-custom-${customerField.id}`)).toBeVisible();
			await fieldSearch.press("Enter");

			// A group header owns exactly one collapse toggle; its sum cells and
			// load-more button share the group key prefix but never end in -toggle.
			const groupToggles = page.getByTestId(/^list-group-(?:system|custom):.*-toggle$/);
			await expect(groupToggles).toHaveCount(3);
			await expect(page.getByTestId(customerATestId)).toBeVisible();
			await expect(page.getByTestId(customerBTestId)).toBeVisible();
			await expect(groupToggles.last()).toHaveAttribute("aria-label", "No value");

			// Per-group sums follow the group's rows; the no-value group still
			// counts and sums its rows.
			await expect(page.getByTestId(sumTestId(customerATestId))).toHaveText("120");
			await expect(page.getByTestId(sumTestId(customerBTestId))).toHaveText("50");
			await expect(page.getByTestId(sumTestId(noValueTestId))).toHaveText("10");
			await expect(page.getByTestId(`list-total-sum-${costField.id}`)).toHaveText("180");

			// Shift-select follows the visible order: collapsing Customer B removes
			// High B from the range even though it sits between the two Customer A
			// items in the ungrouped list.
			await page.getByTestId(`${customerBTestId}-toggle`).click();
			await page.getByTestId("list-select-mode-toggle").click();
			await page.getByTestId(`list-row-select-${highOne.id}`).click();
			await page.getByTestId(`list-row-select-${lowA.id}`).click({ modifiers: ["Shift"] });
			await expect(page.getByTestId("list-bulk-count")).toContainText("2");
			await page.getByTestId(`${customerBTestId}-toggle`).click();
			await expect(page.getByTestId(`workspace-item-row-${highTwo.id}`)).toHaveAttribute(
				"data-selected",
				"false",
			);

			// Escape from a focused group toggle exits selection mode.
			await page.getByTestId(`${customerBTestId}-toggle`).focus();
			await page.keyboard.press("Escape");
			await expect(page.getByTestId("list-select-mode-toggle")).toHaveAttribute(
				"aria-pressed",
				"false",
			);

			// System fields group too; both High items share one group. Unset
			// priorities fall back to the catalog default, so three groups remain.
			await page.getByTestId("list-group-selector").click();
			await expect(fieldSearch).toHaveValue("");
			await page.getByTestId("list-group-by-system-priority").click();
			await expect(groupToggles).toHaveCount(3);
			await expect(page.getByTestId(sumTestId(highGroupTestId))).toHaveText("150");

			// Collapsing hides only that group's rows. Switching the group field has
			// its own pending save, so identify the collapse write by its payload.
			const saved = preferenceSave(page, highGroupKey);
			await page.getByTestId(`${highGroupTestId}-toggle`).click();
			await expect(page.getByTestId(`workspace-item-row-${highOne.id}`)).toHaveCount(0);
			await expect(page.getByTestId(`workspace-item-row-${highTwo.id}`)).toHaveCount(0);
			await expect(page.getByTestId(/^workspace-item-row-/)).toHaveCount(2);
			await expect(page.getByTestId(sumTestId(highGroupTestId))).toHaveText("150");
			await expect(page.getByTestId(`list-total-sum-${costField.id}`)).toHaveText("180");

			expect((await saved).ok()).toBeTruthy();
			await page.reload();

			await expect(page.getByTestId("list-group-selector")).toContainText("Priority");
			await expect(groupToggles).toHaveCount(3);
			await expect(page.getByTestId(`workspace-item-row-${highOne.id}`)).toHaveCount(0);
			await expect(page.getByTestId(`workspace-item-row-${highTwo.id}`)).toHaveCount(0);
			await expect(page.getByTestId(/^workspace-item-row-/)).toHaveCount(2);

			await page.getByTestId(`${highGroupTestId}-toggle`).click();
			await expect(page.getByTestId(`workspace-item-row-${highOne.id}`)).toBeVisible();
			await expect(page.getByTestId(`workspace-item-row-${highTwo.id}`)).toBeVisible();

			await page.getByTestId(`list-custom-field-${costField.id}-${highOne.id}`).click();
			const input = page.getByTestId(`custom-field-input-${costField.id}`);
			await input.fill("125");
			await input.press("Enter");
			await expect(page.getByTestId(sumTestId(highGroupTestId))).toHaveText("175");
			await expect(page.getByTestId(`list-total-sum-${costField.id}`)).toHaveText("205");
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
			await deleteCustomFieldViaAPI(request, costField.id);
			await deleteCustomFieldViaAPI(request, customerField.id);
			await deletePriorityViaAPI(request, high.id);
			await deletePriorityViaAPI(request, low.id);
		}
	});

	test("sums all matches before paging and continues one group", async ({ page, request }) => {
		const stamp = Date.now();
		const workspace = await createWorkspaceViaAPI(request, {
			name: `list-totals-${stamp}`,
			key: `LT${stamp.toString().slice(-6)}`,
			description: "List totals across pages",
		});
		const cost = await createCustomFieldViaAPI(request, {
			name: `Across pages ${stamp}`, field_type: "number", required: false,
		});
		const customer = await createCustomFieldViaAPI(request, {
			name: `Customers ${stamp}`, field_type: "select", required: false,
			options: JSON.stringify({
				next_id: 52,
				items: Array.from({ length: 51 }, (_, i) => ({ id: i + 1, label: `Customer ${i + 1}` })),
			}),
		});
		try {
			const config = await request.put(`/api/v2/workspaces/${workspace.id}/board-configuration`, {
				headers: SEC_FETCH,
				data: {
					columns: [], backlog_status_ids: [],
					list_columns: [
						{ field_identifier: "key", field_type: "system", display_order: 0, width: 1 },
						{ field_identifier: "title", field_type: "system", display_order: 1, width: 4 },
						{ field_identifier: String(cost.id), field_type: "custom", display_order: 2, width: 2 },
					],
				},
			});
			expect(config.ok()).toBeTruthy();
			const invoices = await createItemsViaAPI(request, workspace.id, Array.from({ length: 101 }, (_, i) => ({
				title: `Invoice ${String(i).padStart(3, "0")}`, custom_field_values: { [cost.id]: 1, [customer.id]: (i % 51) + 1 },
			})));
			await createItemViaAPI(request, workspace.id, {
				title: "Excluded", custom_field_values: { [cost.id]: 10 },
			});
			await page.goto(`/workspaces/${workspace.id}/list`);
			const total = page.getByTestId(`list-total-sum-${cost.id}`);
			await expect(page.getByTestId(/^workspace-item-row-/)).toHaveCount(50);
			await expect(total).toHaveText("111");
			await page.getByTestId("list-group-selector").click();
			await page.getByTestId("list-group-by-system-assignee").click();
			const group = "list-group-system:assignee:none";
			await expect(page.getByTestId(`${group}-sum-${cost.id}`)).toHaveText("111");
			await page.getByTestId("list-search-input").fill("Invoice");
			await expect(total).toHaveText("101");
			await expect(page.getByTestId(`${group}-sum-${cost.id}`)).toHaveText("101");
			// Sort by title so the continuation row is deterministic: Invoice 100 is
			// the group's 101st item and only arrives with Load more. Wait for the
			// sorted report so Load more cannot target the pre-sort page.
			const sortedReport = page.waitForResponse((response) => {
				const url = new URL(response.url());
				return url.pathname.endsWith("/items/groups") && url.searchParams.get("sort") === "title";
			});
			await page.getByTestId("list-sort-title").click();
			expect((await sortedReport).ok()).toBeTruthy();
			const more = page.getByTestId(`${group}-more`);
			await total.scrollIntoViewIfNeeded();
			await expect(more).toContainText("(1)");
			await more.click();
			await expect(more).toHaveCount(0);
			const lastRow = page.getByTestId(`workspace-item-row-${invoices[100].id}`);
			await expect(lastRow).toBeVisible();
			await expect(total).toHaveText("101");

			const lastCost = page.getByTestId(`list-custom-field-${cost.id}-${invoices[100].id}`);
			await lastCost.click();
			const input = page.getByTestId(`custom-field-input-${cost.id}`);
			await input.fill("2");
			await input.press("Enter");
			await expect(total).toHaveText("102");
			await expect(more).toHaveCount(0);
			await expect(lastRow).toBeVisible();
			await expect(lastCost).toHaveText("2");

			await page.getByTestId("list-group-selector").click();
			await page.getByTestId(`list-group-by-custom-${customer.id}`).click();
			const pagination = page.getByTestId("list-group-pagination");
			await expect(pagination).toBeVisible();
			await page.getByTestId("list-sort-title").click();
			await pagination.getByTestId("pagination-next").click();
			await expect(page.getByTestId(`list-group-custom:${customer.id}:51-sum-${cost.id}`)).toHaveText("1");
			await expect(total).toHaveText("102");
			await page.getByTestId("list-sort-title").click();
			await expect(pagination.getByTestId("pagination-previous")).toBeDisabled();
			await expect(total).toHaveText("102");
			await page.getByTestId("list-group-selector").click();
			await page.getByTestId("list-group-by-none").click();
			await expect(page.getByTestId("list-search-load-more")).toBeVisible();
			await expect(total).toHaveText("102");
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
			await deleteCustomFieldViaAPI(request, cost.id);
			await deleteCustomFieldViaAPI(request, customer.id);
		}
	});
});
