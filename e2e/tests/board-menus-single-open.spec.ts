import {
	authenticateAdminRequest,
	createItemViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateItem, generateWorkspace } from "../fixtures/test-data";

/**
 * Opening a menu must close any other open menu surface.
 *
 * The regression is a trigger click that stopped propagating, so melt's
 * document-level outside-click handling never ran for the previously open
 * menu. These specs drive the real board chrome: the header controls, a card
 * action menu, and the multi-select action bar.
 */

test.describe.configure({ retries: 0 });

test.describe("Board menu surfaces open one at a time", () => {
	test("opening the sort menu closes the group-by menu", async ({ page, request }) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `menu${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-a`).title,
		});

		try {
			await page.goto(`/workspaces/${ws.id}/board`);
			await expect(page.getByTestId("board-group-by-menu")).toBeVisible();

			await page.getByTestId("board-group-by-menu").click();
			await expect(page.getByTestId("board-group-by-menu-menu")).toBeVisible();

			await page.getByTestId("board-sort-by-menu").click();
			await expect(page.getByTestId("board-sort-by-menu-menu")).toBeVisible();
			await expect(page.getByTestId("board-group-by-menu-menu")).toHaveCount(0);

			// The menu click must not navigate away from the board.
			await expect(page).toHaveURL(new RegExp(`/workspaces/${ws.id}/board$`));
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});

	test("opening a header menu closes a card action menu", async ({ page, request }) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `menu${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		const item = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-card`).title,
		});

		try {
			await page.goto(`/workspaces/${ws.id}/board`);
			await expect(page.getByTestId(`board-item-${item.id}`)).toBeVisible();

			await page.getByTestId(`board-card-move-menu-${item.id}`).click();
			await expect(page.getByTestId(`board-card-move-menu-${item.id}-menu`)).toBeVisible();
			// The trigger belongs to the menu, not the card: it must not open the item.
			await expect(page.getByTestId("item-detail-ready")).toBeHidden();

			await page.getByTestId("board-group-by-menu").click();
			await expect(page.getByTestId("board-group-by-menu-menu")).toBeVisible();
			await expect(page.getByTestId(`board-card-move-menu-${item.id}-menu`)).toHaveCount(0);
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});

	test("opening the bulk status menu closes the bulk priority menu", async ({
		page,
		request,
	}) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `menu${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		const item = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-bulk`).title,
		});

		try {
			await page.goto(`/workspaces/${ws.id}/board`);
			await page.getByTestId("board-select-mode-toggle").click();
			await expect(page.getByTestId("board-bulk-toolbar")).toBeVisible();

			await page.getByTestId(`board-item-${item.id}`).click();
			await expect(page.getByTestId("board-bulk-count")).toContainText("1");

			await page.getByTestId("board-bulk-priority").click();
			await expect(page.getByTestId("board-bulk-priority-menu")).toBeVisible();

			await page.getByTestId("board-bulk-status").click();
			await expect(page.getByTestId("board-bulk-status-menu")).toBeVisible();
			await expect(page.getByTestId("board-bulk-priority-menu")).toHaveCount(0);
			// Opening the menu must not change the current selection.
			await expect(page.getByTestId("board-bulk-count")).toContainText("1");
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});

	test("the bulk assignee action opens a picker modal", async ({ page, request }) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `menu${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		const item = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-assignee`).title,
		});

		try {
			await page.goto(`/workspaces/${ws.id}/board`);
			await page.getByTestId("board-select-mode-toggle").click();
			await expect(page.getByTestId("board-bulk-toolbar")).toBeVisible();

			await page.getByTestId(`board-item-${item.id}`).click();
			await expect(page.getByTestId("board-bulk-count")).toContainText("1");

			await page.getByTestId("board-bulk-assignee").click();
			await expect(page.getByTestId("board-bulk-assignee-modal")).toBeVisible();
			// Confirm stays disabled until the user actually picks someone.
			await expect(page.getByTestId("board-bulk-assignee-apply")).toBeDisabled();

			await page.getByTestId("board-bulk-assignee-cancel").click();
			await expect(page.getByTestId("board-bulk-assignee-modal")).toHaveCount(0);
			// Closing the modal must not change the current selection.
			await expect(page.getByTestId("board-bulk-count")).toContainText("1");
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});
});
