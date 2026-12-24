import {
	createCollectionViaAPI,
	createItemViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/errors";

/**
 * Regression: the item-detail modal used to close on an outside/backdrop click,
 * silently discarding an unsent comment or field edit. Like the other editing
 * dialogs it must ignore backdrop clicks and close only through its own
 * controls or Escape.
 */
test("item-detail modal ignores a backdrop click", async ({ page, request }) => {
	const stamp = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
	const workspace = await createWorkspaceViaAPI(request, {
		name: `Modal backdrop ${stamp}`,
		key: `MB${stamp.toString().slice(-6)}`.toUpperCase(),
		description: "item modal backdrop dismissal regression",
	});
	const item = await createItemViaAPI(request, workspace.id, {
		title: `Backdrop item ${stamp}`,
	});
	const collection = await createCollectionViaAPI(request, {
		name: `Backdrop collection ${stamp}`,
		workspace_id: workspace.id,
		ql_query: `title ~ "${stamp}"`,
	});

	await page.goto(
		`/workspaces/${workspace.id}/collections/${collection.id}/tree`,
	);
	await expect(page.getByTestId("tree-view")).toBeVisible();

	await page.getByTestId(`list-cell-key-${item.id}`).click();
	const modal = page.getByTestId("item-detail-modal");
	await expect(modal).toBeVisible({ timeout: 10_000 });
	await expect(modal).toContainText(item.title);

	// The top-left corner of the backdrop is outside the centered dialog body.
	await modal.click({ position: { x: 5, y: 5 } });
	await expect(modal).toBeVisible();

	// Escape still closes the modal so the dismissal path stays usable.
	await page.keyboard.press("Escape");
	await expect(modal).toBeHidden();
	await expect(page.locator("#app-main:focus-within")).toHaveCount(1);
});
