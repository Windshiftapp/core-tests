import { expect, test } from "../fixtures/context-path";

test("IME confirmation keeps the palette open; ordinary Enter navigates", async ({
	page,
}) => {
	await page.goto("/");
	await page.locator("#global-search-button").click();
	const input = page.getByTestId("command-palette-input");
	await input.fill("workspaces");
	await expect(
		page.getByTestId("command-palette-option-nav-workspaces"),
	).toBeVisible();

	await input.dispatchEvent("keydown", { key: "Enter", isComposing: true });
	await expect(input).toBeVisible();
	await expect(page).toHaveURL(/\/$/);

	await input.press("Enter");
	await expect(page).toHaveURL(/\/workspaces$/);
	await expect(input).toHaveCount(0);
});

test("Enter activates Advanced Search rather than the selected command", async ({
	page,
}) => {
	await page.goto("/");
	await page.locator("#global-search-button").click();
	const input = page.getByTestId("command-palette-input");
	await input.fill("workspaces");
	await expect(
		page.getByTestId("command-palette-option-nav-workspaces"),
	).toBeVisible();

	const advanced = page.getByTestId("command-palette-advanced-search");
	await advanced.focus();
	await advanced.press("Enter");

	await expect(page).toHaveURL(/\/search$/);
	await expect(input).toHaveCount(0);
});

test("Backspace only leaves recent mode from the search input", async ({
	page,
}) => {
	await page.goto("/");
	await page.locator("#global-search-button").click();
	await page.getByTestId("command-palette-option-recently-viewed").click();
	const back = page.getByTestId("command-palette-recent-back");
	await expect(back).toBeVisible();

	await back.focus();
	await back.press("Backspace");
	await expect(back).toBeVisible();

	await page.getByTestId("command-palette-input").press("Backspace");
	await expect(back).toHaveCount(0);
	await expect(
		page.getByTestId("command-palette-option-recently-viewed"),
	).toBeVisible();
});
