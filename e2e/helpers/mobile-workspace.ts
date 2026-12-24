import type { Page } from "@playwright/test";
import { expect } from "../fixtures/context-path";

export async function searchCreateWorkspace(page: Page, key: string) {
	await page.getByTestId("create-workspace").click();
	const search = page.waitForResponse((response) => {
		const url = new URL(response.url());
		return (
			url.pathname.endsWith("/api/v2/workspaces") &&
			url.searchParams.get("search") === key
		);
	});
	await page.getByTestId("create-workspace-search").fill(key);
	expect((await search).ok()).toBeTruthy();
}

export async function selectCreateWorkspace(
	page: Page,
	workspace: { id: number; key: string; name: string },
) {
	await searchCreateWorkspace(page, workspace.key);
	await page.getByTestId(`create-workspace-option-${workspace.id}`).click();
	await expect(page.getByTestId("create-workspace")).toHaveText(workspace.name);
}
