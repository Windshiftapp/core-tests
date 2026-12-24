import { randomUUID } from "node:crypto";
import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import {
	assignWorkspaceRole,
	createWorkspaceUser,
	openSession,
} from "../fixtures/role-sessions";
import { generateWorkspace } from "../fixtures/test-data";

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

test("column create highlights its destination and persists the card there", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(request, generateWorkspace());
	try {
		await page.goto(`/workspaces/${workspace.id}/board`);
		const column = page.getByTestId("board-column").nth(1);
		const add = column.getByTestId(/^board-column-add-/);
		await add.click();
		const dialog = page.getByTestId("create-modal");
		const spotlight = page.getByTestId("modal-spotlight");
		await expect(dialog).toBeVisible();
		await expect(page.locator("#work-item-title")).toBeFocused();
		await expect(spotlight).toBeVisible();
		const bounds = await column.boundingBox();
		const highlight = await spotlight.boundingBox();
		expect(highlight?.x).toBeCloseTo(bounds!.x, 0);
		expect(highlight?.y).toBeCloseTo(bounds!.y, 0);
		expect(highlight?.width).toBeCloseTo(bounds!.width, 0);
		await page.keyboard.press("Escape");
		await expect(spotlight).toHaveCount(0);
		await expect(add).toBeFocused();

		await add.click();
		const title = `Column card ${randomUUID()}`;
		await page.locator("#work-item-title").fill(title);
		await page.locator("#create-modal-submit").click();
		await expect(dialog).toHaveCount(0);
		await expect(column).toContainText(title);
		await page.reload();
		await expect(column).toContainText(title);
		const card = column.getByTestId(/^board-item-\d+$/);
		await card.press("c");
		await expect(spotlight).toBeVisible();
		await page.getByTestId("create-modal-close").click();
		await expect(spotlight).toHaveCount(0);
		await expect(card).toBeFocused();
	} finally {
		const deleted = await request.delete(`/api/v2/workspaces/${workspace.id}`, {
			headers: SEC_FETCH,
		});
		expect(deleted.status()).toBe(204);
	}
});

test("German create actions fit inside the dialog beside the column", async ({
	browser,
	request,
}) => {
	const suffix = randomUUID().slice(0, 8);
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`qa-footer-${suffix}`),
	);
	const user = await createWorkspaceUser(request, `qa-footer-${suffix}`);
	await assignWorkspaceRole(request, user.id, workspace.id, "Editor");
	const regionalResponse = await request.put(
		`/api/users/${user.id}/regional-settings`,
		{ headers: SEC_FETCH, data: { language: "de", timezone: "UTC" } },
	);
	expect(regionalResponse.ok()).toBeTruthy();

	const session = await openSession(browser, user);
	try {
		await session.page.goto(`/workspaces/${workspace.id}/board`);
		await expect(session.page.getByTestId("board-view")).toBeVisible();
		await session.page
			.getByTestId(/^board-column-add-/)
			.first()
			.click();

		const createButton = session.page.locator("#create-modal-submit");
		await expect(createButton).toContainText("Erstellen");
		const dialog = await session.page.getByTestId("create-modal").boundingBox();
		const spot = await session.page.getByTestId("modal-spotlight").boundingBox();
		expect(dialog!.x).toBeGreaterThan(spot!.x + spot!.width);
		await session.page.setViewportSize({ width: 480, height: 720 });
		await expect(createButton).toBeInViewport({ ratio: 1 });
		await expect(session.page.getByTestId("create-modal")).toBeInViewport({ ratio: 1 });
	} finally {
		await session.context.close();
		const deletedWorkspace = await request.delete(
			`/api/v2/workspaces/${workspace.id}`,
			{ headers: SEC_FETCH },
		);
		expect(deletedWorkspace.status()).toBe(204);
		const deletedUser = await request.delete(`/api/users/${user.id}`, {
			headers: SEC_FETCH,
		});
		expect(deletedUser.ok()).toBeTruthy();
	}
});
