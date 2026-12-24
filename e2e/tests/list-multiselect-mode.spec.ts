import {
	authenticateAdminRequest,
	createItemViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import {
	type Locator,
	expect,
	test,
} from "../fixtures/context-path";
import { generateItem, generateWorkspace } from "../fixtures/test-data";

/**
 * List multi-select mode.
 *
 * The list view reuses the board's explicit selection mode: rows carry no
 * checkbox at rest, entering the mode dims unselected rows and reveals the bulk
 * toolbar, and leaving the mode restores the plain list. This exercises the
 * whole browser workflow because the leading selection track and chrome
 * toggling only exist in the rendered list.
 */

test.describe.configure({ retries: 0 });

test.describe("List multi-select mode", () => {
	test("dims unselected rows and reveals bulk actions only while active", async ({
		page,
		request,
	}) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `lms${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		const first = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-a`).title,
		});
		const second = await createItemViaAPI(request, ws.id, {
			title: generateItem(ws.id, `${suffix}-b`).title,
		});

		const opacityOf = (locator: Locator) =>
			locator.evaluate((el) => getComputedStyle(el).opacity);

		try {
			await page.goto(`/workspaces/${ws.id}/list`);
			const firstRow = page.getByTestId(`workspace-item-row-${first.id}`);
			const secondRow = page.getByTestId(`workspace-item-row-${second.id}`);
			await expect(firstRow).toBeVisible({ timeout: 15_000 });
			await expect(secondRow).toBeVisible();

			// At rest the list shows no selection chrome.
			await expect(page.getByTestId(`list-row-select-${first.id}`)).toHaveCount(0);
			await expect(page.getByTestId("list-bulk-toolbar")).toHaveCount(0);
			await expect.poll(() => opacityOf(firstRow)).toBe("1");

			// Enter selection mode: checkboxes appear, rows dim, toolbar shows.
			await page.getByTestId("list-select-mode-toggle").click();
			await expect(page.getByTestId("list-bulk-toolbar")).toBeVisible();
			await expect(page.getByTestId("list-bulk-hint")).toBeVisible();
			await expect(page.getByTestId(`list-row-select-${first.id}`)).toBeVisible();
			await expect.poll(() => opacityOf(firstRow)).toBe("0.5");
			await expect.poll(() => opacityOf(secondRow)).toBe("0.5");

			// Clicking a row selects it and makes it fully opaque again.
			await firstRow.click();
			await expect(firstRow).toHaveAttribute("data-selected", "true");
			await expect(page.getByTestId("list-bulk-count")).toContainText("1");
			await expect.poll(() => opacityOf(firstRow)).toBe("1");
			await expect.poll(() => opacityOf(secondRow)).toBe("0.5");
			await expect(page.getByTestId("list-bulk-status")).toBeEnabled();

			// Shift-click extends the selection across the visible rows.
			await secondRow.click({ modifiers: ["Shift"] });
			await expect(secondRow).toHaveAttribute("data-selected", "true");
			await expect(page.getByTestId("list-bulk-count")).toContainText("2");

			// Clear empties the selection but keeps the mode open.
			await page.getByTestId("list-bulk-clear").click();
			await expect(firstRow).toHaveAttribute("data-selected", "false");
			await expect(page.getByTestId("list-bulk-hint")).toBeVisible();

			// Done exits the mode and removes the selection chrome entirely.
			await page.getByTestId("list-bulk-done").click();
			await expect(page.getByTestId("list-bulk-toolbar")).toHaveCount(0);
			await expect(page.getByTestId(`list-row-select-${first.id}`)).toHaveCount(0);
			await expect.poll(() => opacityOf(firstRow)).toBe("1");
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});
});
