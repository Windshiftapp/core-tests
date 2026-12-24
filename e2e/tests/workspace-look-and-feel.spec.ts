import type { Locator } from "@playwright/test";
import {
	authenticateAdminRequest,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

/** Everything that decides how the painted pane looks on screen. */
function readPaint(pane: Locator) {
	return pane.evaluate((element) => {
		const style = getComputedStyle(element);
		const rect = element.getBoundingClientRect();
		return {
			image: style.backgroundImage,
			position: style.backgroundPosition,
			top: rect.top,
			width: rect.width,
		};
	});
}

test.describe("Workspace look and feel", () => {
	test("persists the selected workspace gradient across reload", async ({
		page,
		request,
	}) => {
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace("look-and-feel"),
		);

		await page.goto(`/workspaces/${workspace.id}/look-and-feel`);
		const view = page.getByTestId("workspace-look-and-feel");
		const pane = page.getByTestId("main-content-background");
		const none = page.getByTestId("gradient-swatch-0");
		const gradient = page.getByTestId("gradient-swatch-3");

		await expect(view).toBeVisible();
		await expect(none).toHaveAttribute("aria-pressed", "true");
		await expect(gradient).toHaveAttribute("aria-pressed", "false");

		const saveResponse = page.waitForResponse(
			(response) =>
				response.request().method() === "PUT" &&
				response
					.url()
					.endsWith(`/api/workspaces/${workspace.id}/homepage/layout`) &&
				response.ok(),
		);
		await gradient.click();
		await saveResponse;

		await expect(gradient).toHaveAttribute("aria-pressed", "true");
		await expect(none).toHaveAttribute("aria-pressed", "false");
		// The shell paints the workspace appearance on a stationary pane outside
		// the scrolling surface (WI-2580).
		await expect(pane).toHaveCSS("background-image", /linear-gradient/);
		await expect(view).toHaveCSS("background-image", "none");

		await page.reload();
		await expect(view).toBeVisible();
		await expect(gradient).toHaveAttribute("aria-pressed", "true");
		await expect(none).toHaveAttribute("aria-pressed", "false");
		await expect(pane).toHaveCSS("background-image", /linear-gradient/);
		await expect(view).toHaveCSS("background-image", "none");
	});

	test("keeps a workspace image stationary while the view scrolls", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace("look-and-feel-image"),
		);
		const layout = await request.put(
			`/api/workspaces/${workspace.id}/homepage/layout`,
			{
				headers: { "Sec-Fetch-Site": "same-origin" },
				data: {
					sections: [],
					widgets: [],
					gradient: 0,
					applyToAllViews: true,
					backgroundImageUrl: "/apple-touch-icon.png",
				},
			},
		);
		expect(layout.status()).toBe(200);

		// Short viewport so the view has to scroll inside the shell.
		await page.setViewportSize({ width: 1280, height: 420 });
		await page.goto(`/workspaces/${workspace.id}/look-and-feel`);
		const pane = page.getByTestId("main-content-background");
		const view = page.getByTestId("workspace-look-and-feel");
		await expect(view).toBeVisible();
		await expect(pane).toHaveCSS("background-image", /apple-touch-icon\.png/);
		await expect(view).toHaveCSS("background-image", "none");

		// Painted outside the scroller and not viewport-fixed, so scrolling the
		// content cannot repaint it (WI-2515, WI-2580).
		expect(
			await pane.evaluate(
				(element) => !element.closest('[data-testid="main-content-scroll"]'),
			),
		).toBe(true);
		expect(
			await pane.evaluate(
				(element) => getComputedStyle(element).backgroundAttachment,
			),
		).not.toContain("fixed");

		const before = await readPaint(pane);
		const main = page.getByTestId("main-content-scroll");
		await main.evaluate((element) => {
			element.scrollTop = element.scrollHeight;
		});
		await expect
			.poll(() => main.evaluate((element) => element.scrollTop))
			.toBeGreaterThan(0);
		expect(await readPaint(pane)).toEqual(before);
	});

	test("drops the workspace appearance when opening an admin view", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace("look-and-feel-admin"),
		);
		const layout = await request.put(
			`/api/workspaces/${workspace.id}/homepage/layout`,
			{
				headers: { "Sec-Fetch-Site": "same-origin" },
				data: {
					sections: [],
					widgets: [],
					gradient: 3,
					applyToAllViews: true,
					backgroundImageUrl: "",
				},
			},
		);
		expect(layout.status()).toBe(200);

		await page.goto(`/workspaces/${workspace.id}/look-and-feel`);
		const pane = page.getByTestId("main-content-background");
		await expect(page.getByTestId("workspace-look-and-feel")).toBeVisible();
		await expect(pane).toHaveCSS("background-image", /linear-gradient/);

		// The workspace appearance is registered by the outgoing view. Switching
		// to an admin surface must drop it on the first paint instead of leaving
		// the workspace gradient behind the grey admin UI (WI-2601).
		await page.getByTestId("workspace-nav-settings").click();
		await expect(
			page.getByTestId("workspace-settings-module-general"),
		).toBeVisible();
		await expect(pane).toHaveCSS("background-image", "none");
	});
});
