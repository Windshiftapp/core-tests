import { randomUUID } from "node:crypto";
import {
	createCollectionViaAPI,
	createItemViaAPI,
	createWorkspaceViaAPI,
	listWorkspaceItemTypesViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

test("label filtering preserves the path and drops the last match after an inline edit", async ({
	page,
	request,
}) => {
	const suffix = randomUUID().slice(0, 8);
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`tree-labels-${suffix}`),
	);
	const types: { id: number; hierarchy_level: number }[] =
		await listWorkspaceItemTypesViaAPI(request, workspace.id);
	const createLabel = async (name: string) => {
		const created = await request.post(`/api/v2/workspaces/${workspace.id}/labels`, {
			headers: { "Sec-Fetch-Site": "same-origin" },
			data: { name },
		});
		expect(created.ok()).toBeTruthy();
		return (await created.json()).data;
	};
	const name = `ready-${suffix}`;
	const label = await createLabel(name);
	const other = await createLabel(`blocked-${suffix}`);
	const epic = await createItemViaAPI(request, workspace.id, {
		title: `Parent ${suffix}`,
		item_type_id: types.find((type) => type.hierarchy_level === 1)?.id,
	});
	const story = await createItemViaAPI(request, workspace.id, {
		title: `Child ${suffix}`,
		parent_id: epic.id,
		item_type_id: types.find((type) => type.hierarchy_level === 2)?.id,
	});
	const sibling = await createItemViaAPI(request, workspace.id, {
		title: `Sibling ${suffix}`,
		parent_id: epic.id,
		item_type_id: story.item_type_id,
		label_ids: [other.id],
	});
	const saved = await createCollectionViaAPI(request, {
		name: `Blocked ${suffix}`,
		workspace_id: workspace.id,
		ql_query: `label = "${other.name}"`,
	});

	await page.goto(`/workspaces/${workspace.id}/tree`);
	await page.getByTestId("tree-column-selector-trigger").click();
	await page.getByTestId("add-column-labels").click();
	await page.getByTestId("column-selector-apply").click();
	const cell = page.getByTestId(`list-cell-labels-${story.id}`);
	const option = page.getByTestId(`list-cell-labels-${story.id}-option-${label.id}`);
	await cell.click();
	await option.click();
	await expect(cell).toContainText(name);
	await page.keyboard.press("Escape");
	const treeRows = page.getByTestId(/^tree-row-\d+$/);
	await page.getByTestId("tree-sort-labels").click();
	await expect(treeRows).toContainText([epic.title, sibling.title, story.title]);
	await page.getByTestId("tree-sort-labels").click();
	await expect(treeRows).toContainText([epic.title, story.title, sibling.title]);
	await page.getByTestId("dynamic-filter-toggle").click();
	await page.getByTestId("filter-menu-add").click();
	await page.getByTestId("field-selector-trigger").click();
	await page.getByTestId("field-option-label").click();
	await page.getByTestId("collection-dynamic-filter-0-value-search").click();
	await page.getByTestId(`collection-dynamic-filter-0-value-option-${name}`).click();
	await page.getByTestId("dynamic-filter-apply").click();

	const parent = page.getByTestId(`tree-row-${epic.id}`);
	await expect(parent).toHaveAttribute("data-context", "true");
	await expect(page.getByTestId(`tree-row-${sibling.id}`)).toHaveCount(0);
	await expect(page.getByTestId("page-header-subtitle")).toContainText("1 shown");
	await expect(cell).toContainText(name);
	await page.getByTestId("hierarchy-level-trigger").click();
	await page.getByTestId("hierarchy-level-option-2").click();
	await expect(parent).toHaveCount(0);
	await expect(cell).toContainText(name);
	await page.getByTestId("hierarchy-level-trigger").click();
	await page.getByTestId("hierarchy-level-option-1").click();
	await expect(parent).toHaveAttribute("data-context", "true");
	await cell.click();
	await option.click();
	await expect(page.getByTestId("page-header-subtitle")).toContainText("0 shown");
	await expect(parent).toHaveCount(0);
	await expect(cell).toHaveCount(0);
	await page.goto(`/workspaces/${workspace.id}/list`);
	await expect(cell).toBeVisible();
	await expect(cell).not.toContainText(name);
	await cell.click();
	await option.click();
	await expect(cell).toContainText(name);
	await page.keyboard.press("Escape");
	const listRows = page.getByTestId(/^workspace-item-row-\d+$/);
	await page.getByTestId("list-sort-labels").click();
	await expect(listRows).toContainText([sibling.title, story.title, epic.title]);
	await page.getByTestId("list-sort-labels").click();
	await expect(listRows).toContainText([story.title, sibling.title, epic.title]);
	await page.goto(`/workspaces/${workspace.id}/collections/${saved.id}/tree`);
	await expect(page.getByTestId(`tree-row-${sibling.id}`)).toBeVisible();
	await expect(parent).toHaveAttribute("data-context", "true");
	await expect(page.getByTestId(`tree-row-${story.id}`)).toHaveCount(0);
});
