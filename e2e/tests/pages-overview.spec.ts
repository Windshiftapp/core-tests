import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

/**
 * Workspace pages land on a recent-documents overview instead of an empty
 * prompt. The cards link into the editor and must survive the same round
 * trip as a tree click.
 */
test("pages index opens with a recent-documents overview", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("pages-overview"),
	);
	try {
		const titles = ["Onboarding guide", "Mission", "Values & Principles"];
		const created: Array<{ id: number; title: string }> = [];
		for (const title of titles) {
			const response = await request.post(
				`/api/v2/workspaces/${workspace.id}/pages`,
				{ data: { title, content: `Body of ${title}.` } },
			);
			expect(response.ok(), await response.text()).toBeTruthy();
			created.push((await response.json()).data);
		}

		await page.goto(`/workspaces/${workspace.id}/pages`);

		const overview = page.getByTestId("pages-overview");
		await expect(overview).toBeVisible();
		const siteTitle = await page.title();

		// One card per visible page, carrying a deep link into the editor.
		const first = created[0];
		const card = page.getByTestId(`pages-overview-card-${first.id}`);
		await expect(card).toBeVisible();
		await expect(card).toContainText(first.title);
		await expect(card).toHaveAttribute(
			"href",
			`/workspaces/${workspace.id}/pages/${first.id}`,
		);
		await expect(
			page.getByTestId(`pages-overview-card-${created[1].id}`),
		).toBeVisible();
		await expect(
			page.getByTestId(`pages-overview-card-${created[2].id}`),
		).toBeVisible();

		await card.click();
		await expect(page).toHaveURL(
			new RegExp(`/workspaces/${workspace.id}/pages/${first.id}$`),
		);
		const title = page.locator("#page-title-input");
		await expect(title).toHaveValue(first.title);
		await expect(page).toHaveTitle(`${first.title} - ${siteTitle}`);
		await title.fill("Updated guide");
		await title.blur();
		await expect(page).toHaveTitle(`Updated guide - ${siteTitle}`);

		await page
			.getByTestId(`page-tree-item-${created[1].id}`)
			.getByTestId("page-tree-page")
			.click();
		await expect(page).toHaveTitle(`${created[1].title} - ${siteTitle}`);
		await page.goBack();
		await expect(page).toHaveTitle(`Updated guide - ${siteTitle}`);
		await page.goBack();
		await expect(overview).toBeVisible();
		await expect(page).toHaveTitle(siteTitle);
	} finally {
		expect(
			(await request.delete(`/api/v2/workspaces/${workspace.id}`)).status(),
		).toBe(204);
	}
});
