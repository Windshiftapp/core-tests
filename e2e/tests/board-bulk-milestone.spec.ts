import {
	authenticateAdminRequest,
	createItemViaAPI,
	createMilestoneViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateItem, generateWorkspace } from "../fixtures/test-data";

/**
 * Bulk milestone assignment from the board selection toolbar.
 *
 * The selection toolbar offers milestone assignment through the shared
 * searchable milestone picker, so a large milestone list can be narrowed by
 * name instead of scrolled. Applying the modal adds or removes milestones on
 * every selected item in one atomic bulk-patch request.
 */

test.describe.configure({ retries: 0 });

test.describe("Board bulk milestones", () => {
	test("searches for a milestone and applies it to the selection", async ({
		page,
		request,
	}) => {
		test.setTimeout(90_000);
		await authenticateAdminRequest(request);

		const suffix = `bbm${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		const first = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-a`).title,
		});
		const second = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-b`).title,
		});
		const release = await createMilestoneViaAPI(request, {
			name: `release-${suffix}`,
			workspace_id: ws.id,
		});

		try {
			await page.goto(`/workspaces/${ws.id}/board`);
			const firstCard = page.getByTestId(`board-item-${first.id}`);
			const secondCard = page.getByTestId(`board-item-${second.id}`);
			await expect(firstCard).toBeVisible({ timeout: 15_000 });
			await expect(secondCard).toBeVisible();

			await page.getByTestId("board-select-mode-toggle").click();
			await firstCard.click();
			await secondCard.click();
			await expect(page.getByTestId("board-bulk-count")).toContainText("2");

			await page.getByTestId("board-bulk-milestone").click();
			const modal = page.getByTestId("board-bulk-milestone-modal");
			await expect(modal).toBeVisible();

			// The picker must be searchable: open it, filter by name, then pick the row.
			await modal.getByTestId("item-picker-trigger").click();
			const search = page.getByTestId("board-bulk-milestone-search");
			await expect(search).toBeVisible();
			await search.pressSequentially(release.name);
			const option = page.getByTestId(`board-bulk-milestone-option-${release.id}`);
			await expect(option).toBeVisible();
			await option.click();

			await page.getByTestId("board-bulk-milestone-apply").click();
			await expect(page.getByTestId("toast-message-success")).toContainText(
				"Updated milestones on 2 items",
			);
			await expect(modal).toHaveCount(0);

			// Reload and reopen: both items still carry the milestone.
			await page.reload();
			await expect(firstCard).toBeVisible({ timeout: 15_000 });
			await page.getByTestId("board-select-mode-toggle").click();
			await firstCard.click();
			await secondCard.click();
			await page.getByTestId("board-bulk-milestone").click();
			await expect(page.getByTestId("board-bulk-milestone-modal")).toContainText(
				release.name,
			);
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});
});
