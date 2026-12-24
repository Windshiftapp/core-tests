import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { type APIRequestContext, expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";

const BASE_URL = process.env.BASE_URL || "http://localhost:8080";
const defaultHeaders = { "Sec-Fetch-Site": "same-origin" };

/**
 * WI-12: "Test Case Folders look confusing".
 *
 * The old sidebar on /workspaces/:id/tests led with a "No Folder" entry that
 * only counted unassigned cases. Regular folders rendered with an invisible
 * chevron placeholder (~24px), so they looked like children of "No Folder".
 *
 * The fix: replace the entry with "All Tests", which counts every case in
 * the workspace and loads all of them; render it with the same left offset
 * as a root folder so siblings line up.
 */

async function createFolder(
	request: APIRequestContext,
	workspaceId: number,
	name: string,
	parentId: number | null = null,
) {
	const res = await request.post(
		`${BASE_URL}/api/v2/workspaces/${workspaceId}/test-folders`,
		{ headers: defaultHeaders, data: { name, parent_id: parentId } },
	);
	expect(res.ok()).toBeTruthy();
	return (await res.json()).data;
}

async function createTestCase(
	request: APIRequestContext,
	workspaceId: number,
	title: string,
	folderId: number | null,
) {
	const res = await request.post(
		`${BASE_URL}/api/v2/workspaces/${workspaceId}/test-cases`,
		{
			headers: defaultHeaders,
			data: {
				title,
				priority: "medium",
				status: "active",
				folder_id: folderId,
			},
		},
	);
	expect(res.ok()).toBeTruthy();
	return (await res.json()).data;
}

function relativeLuminance([red, green, blue]: number[]): number {
	const linear = [red, green, blue].map((channel) => {
		const value = channel / 255;
		return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
}

function contrastRatio(foreground: string, background: string): number {
	const parse = (color: string) =>
		(color.match(/[\d.]+/g) || []).slice(0, 3).map(Number);
	const foregroundLuminance = relativeLuminance(parse(foreground));
	const backgroundLuminance = relativeLuminance(parse(background));
	return (
		(Math.max(foregroundLuminance, backgroundLuminance) + 0.05) /
		(Math.min(foregroundLuminance, backgroundLuminance) + 0.05)
	);
}

test.describe("Test Cases sidebar — WI-12", () => {
	let workspaceId: number;
	let folderId: number;
	let caseInFolderId: number;
	let caseUnassignedId: number;

	test.beforeEach(async ({ request }) => {
		const ws = generateWorkspace("tc-sidebar");
		const created = await createWorkspaceViaAPI(request, {
			name: ws.name,
			key: ws.key,
			description: ws.description,
		});
		workspaceId = created.id;

		const folder = await createFolder(request, workspaceId, "Smoke tests");
		folderId = folder.id;

		const inFolder = await createTestCase(
			request,
			workspaceId,
			"Case in folder",
			folderId,
		);
		const unassigned = await createTestCase(
			request,
			workspaceId,
			"Case with no folder",
			null,
		);
		caseInFolderId = inFolder.id;
		caseUnassignedId = unassigned.id;
	});

	test.afterEach(async ({ request }) => {
		const response = await request.delete(`/api/v2/workspaces/${workspaceId}`, { headers: defaultHeaders });
		expect(response.status()).toBe(204);
	});

	test("the Tests drilldown owns the folder tree and keeps all destinations available", async ({ page }) => {
		await page.goto(`/workspaces/${workspaceId}/board`);
		await page.getByTestId("workspace-nav-test-cases").click();
		const sidebar = page.getByTestId("workspace-tests-sidebar");
		await expect(sidebar.getByTestId(`test-folder-${folderId}`)).toBeVisible();
		const columns = await sidebar.evaluate((element) => {
			return ["workspace-back-link", "workspace-nav-test-cases"].map((id) => {
				const link = element.querySelector(`[data-testid="${id}"]`);
				const icon = link?.querySelector("svg")?.getBoundingClientRect();
				const label = link?.querySelector("span") ?? link?.lastChild;
				if (!icon || !label) throw new Error(`Missing icon or label for ${id}`);
				const text = document.createRange();
				text.selectNodeContents(label);
				return [icon.left + icon.width / 2, text.getBoundingClientRect().left];
			});
		});
		expect(columns[0]).toEqual(columns[1]);
		await expect(page.getByTestId("workspace-collection-select")).toHaveCount(0);
		for (const section of ["sets", "templates", "runs", "reports"]) {
			const link = sidebar.getByTestId(`workspace-nav-test-${section}`);
			await link.click();
			await expect(page).toHaveURL(new RegExp(`/tests/${section}$`));
			await expect(link).toHaveAttribute("aria-current", "page");
			await expect(sidebar.getByTestId("test-folder-all")).toHaveCount(0);
		}
		await sidebar.getByTestId("workspace-back-link").click();
		await expect(page.getByTestId("workspace-collection-select")).toBeVisible();
	});

	for (const appearance of ["gradient", "image", "homepage only"]) {
		test(`case screens follow workspace appearance: ${appearance}`, async ({ page, request }) => {
			const layout = await request.put(`/api/workspaces/${workspaceId}/homepage/layout`, {
				headers: defaultHeaders,
				data: {
					sections: [], widgets: [], gradient: 5,
					backgroundImageUrl: appearance === "image" ? "/apple-touch-icon.png" : "",
					applyToAllViews: appearance !== "homepage only",
				},
			});
			expect(layout.status()).toBe(200);
			const pane = page.getByTestId("main-content-background");
			await page.goto(`/workspaces/${workspaceId}/board`);
			await expect(page.getByTestId("board-view")).toBeVisible();
			const expected = appearance === "image" ? /apple-touch-icon\.png/ :
				appearance === "gradient" ? /linear-gradient/ : /radial-gradient/;
			await expect(pane).toHaveCSS("background-image", expected);
			const paint = await pane.evaluate(element => getComputedStyle(element).backgroundImage);

			await page.getByTestId("workspace-nav-test-cases").click();
			const title = page.getByTestId(`test-case-title-${caseInFolderId}`);
			await expect(title).toBeVisible();
			await expect(pane).toHaveCSS("background-image", paint);
			await expect(page.getByTestId("test-case-list")).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
			const search = page.getByTestId("test-case-search");
			const labelFilter = page.getByTestId("test-case-label-filter");
			await expect(labelFilter).toHaveCSS("background-color", await search.evaluate(input => getComputedStyle(input).backgroundColor));
			await title.click();
			await expect(page.getByTestId("test-case-detail")).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
			await expect(pane).toHaveCSS("background-image", paint);
			await page.getByTestId("test-case-detail-back").click();
			await page.getByTestId(`test-case-steps-${caseInFolderId}`).click();
			await expect(page.getByTestId("test-steps-back")).toBeVisible();
			await expect(pane).toHaveCSS("background-image", paint);
			await page.reload();
			await expect(page.getByTestId("test-steps-back")).toBeVisible();
			await expect(pane).toHaveCSS("background-image", paint);
		});
	}

	test("choosing a folder on a narrow screen dismisses navigation", async ({ page }) => {
		await page.setViewportSize({ width: 400, height: 800 });
		await page.goto(`/workspaces/${workspaceId}/tests`);
		await page.getByTestId("mobile-workspace-nav-trigger").click();
		await page.getByTestId(`test-folder-${folderId}`).click();
		await expect(page.getByTestId("mobile-workspace-nav-backdrop")).toHaveCount(0);
		await expect(page.getByTestId(`test-case-row-${caseInFolderId}`)).toBeVisible();
		await expect(page.getByTestId(`test-case-row-${caseUnassignedId}`)).toHaveCount(0);
	});

	test("case detail returns to the filtered folder", async ({ page, request }) => {
		const base = `${BASE_URL}/api/v2/workspaces/${workspaceId}`;
		const label = await request.post(`${base}/test-labels`, {
			headers: defaultHeaders, data: { name: "Regression", color: "#336699" },
		});
		expect(label.ok()).toBeTruthy();
		const { id } = (await label.json()).data;
		const assignment = await request.post(`${base}/test-cases/${caseInFolderId}/labels`, {
			headers: defaultHeaders, data: { label_id: id },
		});
		expect(assignment.ok()).toBeTruthy();
		await page.goto(`/workspaces/${workspaceId}/tests?folder=${folderId}`);
		const filter = page.getByTestId("test-case-label-filter");
		await filter.click();
		await page.getByTestId(`test-case-label-option-${id}`).click();
		await expect(page).toHaveURL(new RegExp(`label=${id}$`));
		const search = page.getByTestId("test-case-search");
		await search.fill("Case in");
		await expect(page).toHaveURL(/q=Case\+in/);
		await page.getByTestId(`test-case-title-${caseInFolderId}`).click();
		await page.getByTestId("test-case-detail-back").click();
		await expect(search).toHaveValue("Case in");
		await expect(filter).toHaveValue("Regression");
		await expect(page.getByTestId(`test-case-title-${caseInFolderId}`)).toBeFocused();
		await expect(page.getByTestId(`test-folder-${folderId}`)).toHaveAttribute("aria-current", "page");
		await page.getByTestId("test-case-clear-filters").click();
		await expect(search).toHaveValue("");
		await expect(filter).toHaveValue("");
		await expect(page.getByTestId(`test-case-row-${caseInFolderId}`)).toBeVisible();
		await expect(page.getByTestId(`test-case-row-${caseUnassignedId}`)).toHaveCount(0);
	});

	test("dragging into a subfolder updates only its own count", { tag: "@critical-browser" }, async ({ page, request }) => {
		const child = await createFolder(request, workspaceId, "Mobile", folderId);
		await page.goto(`/workspaces/${workspaceId}/tests`);
		const destination = page.getByTestId(`test-folder-${child.id}`);
		const grip = page.getByTestId(`test-case-drag-${caseUnassignedId}`);
		const box = await grip.boundingBox();
		if (!box) throw new Error("Missing case grip");
		const otherCase = page.getByTestId(`test-case-row-${caseInFolderId}`);
		const otherBox = await otherCase.boundingBox();
		if (!otherBox) throw new Error("Missing second case");
		await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2 + 10);
		await page.mouse.down();
		await page.mouse.move(box.x + box.width + 12, box.y + box.height / 2);
		await page.mouse.move(otherBox.x + 80, otherBox.y + otherBox.height / 2, { steps: 8 });
		await expect(otherCase).toHaveCSS("pointer-events", "none");
		await destination.hover();
		await page.mouse.up();
		await expect(otherCase).toHaveCSS("pointer-events", "auto");
		await expect(page.getByTestId(`test-folder-${child.id}-count`)).toHaveText("1");
		await expect(page.getByTestId(`test-folder-${folderId}-count`)).toHaveText("1");
		await destination.click();
		await expect(page.getByTestId(`test-case-row-${caseInFolderId}`)).toHaveCount(0);
		await expect(page.getByTestId(`test-case-row-${caseUnassignedId}`)).toBeVisible();
	});

	test("dragging a case by its title moves it out of the selected folder", { tag: "@critical-browser" }, async ({ page, request }) => {
		const target = await createFolder(request, workspaceId, "Regression");
		await page.goto(`/workspaces/${workspaceId}/tests?folder=${folderId}`);
		const title = page.getByTestId(`test-case-title-${caseInFolderId}`);
		const destination = page.getByTestId(`test-folder-${target.id}`);
		await title.dragTo(destination);
		await expect(page.getByTestId(`test-folder-${target.id}-count`)).toHaveText("1");
		await expect(title).toHaveCount(0);
		await destination.click();
		await expect(page).toHaveURL(new RegExp(`folder=${target.id}$`));
		await page.reload();
		await expect(title).toBeVisible();
	});

	test("moving a case from the row menu persists in the destination folder", async ({ page }) => {
		await page.goto(`/workspaces/${workspaceId}/tests`);
		await page.getByTestId(`test-case-actions-${caseUnassignedId}`).click();
		await page.getByTestId(`test-case-move-${caseUnassignedId}`).click();
		await page.getByTestId("test-case-move-folder").click();
		await page.locator(`#test-case-move-folder-option-${folderId}`).click();
		await page.getByTestId("test-case-move-confirm").click();
		await expect(page.getByTestId(`test-folder-${folderId}-count`)).toHaveText("2");
		await page.getByTestId(`test-folder-${folderId}`).click();
		await expect(page).toHaveURL(new RegExp(`folder=${folderId}$`));
		await page.reload();
		await expect(page.getByTestId(`test-case-row-${caseUnassignedId}`)).toBeVisible();
	});

	test("the keyboard shortcut opens the scenario for a BDD case", async ({ page, request }) => {
		const response = await request.post(`${BASE_URL}/api/v2/workspaces/${workspaceId}/test-cases`, {
			headers: defaultHeaders,
			data: {
				format: "bdd",
				gherkin: "Feature: Checkout\n  Scenario: Guest checkout\n    Given an empty cart\n    When I add a book\n    Then the cart contains a book",
				priority: "medium",
				status: "active",
			},
		});
		expect(response.ok()).toBeTruthy();
		const { id } = (await response.json()).data;
		await page.goto(`/workspaces/${workspaceId}/tests`);
		const shortcut = page.getByTestId(`test-case-steps-shortcut-${id}`);
		await expect(shortcut).toHaveText("S");
		await page.keyboard.press("s");
		await expect(shortcut).toHaveText(/^\d+$/);
		const [key] = await shortcut.allTextContents();
		await page.keyboard.type(key.trim());
		await expect(page.getByTestId("test-case-bdd-view")).toContainText("Guest checkout");
	});

	test('root entry is "All Tests" and counts every case in the workspace', async ({
		page,
	}) => {
		await page.goto(`/workspaces/${workspaceId}/tests`);

		const allEntry = page.getByTestId("test-folder-all");
		await expect(allEntry).toBeVisible();
		await expect(allEntry).toContainText("All Tests");
		// No stray "No Folder" label anywhere in the sidebar.
		await expect(page.getByText("No Folder", { exact: true })).toHaveCount(0);

		// Count reflects both the in-folder case and the unassigned one.
		await expect(page.getByTestId("test-folder-all-count")).toHaveText("2");

		// The folder is a sibling, not nested under "All Tests".
		const folderEntry = page.getByTestId(`test-folder-${folderId}`);
		await expect(folderEntry).toBeVisible();
		await expect(folderEntry).toContainText("Smoke tests");
		await expect(folderEntry).toContainText("1");
	});

	test('selecting "All Tests" shows cases from every folder', async ({
		page,
	}) => {
		await page.goto(`/workspaces/${workspaceId}/tests`);

		// "All Tests" is selected by default (selectedFolder === null on mount).
		await expect(
			page.locator(`tr[data-test-case-id="${caseInFolderId}"]`),
		).toBeVisible();
		await expect(
			page.locator(`tr[data-test-case-id="${caseUnassignedId}"]`),
		).toBeVisible();

		// Click the folder — the in-folder case stays, the unassigned one goes away.
		await page.getByTestId(`test-folder-${folderId}`).click();
		await expect(
			page.locator(`tr[data-test-case-id="${caseInFolderId}"]`),
		).toBeVisible();
		await expect(
			page.locator(`tr[data-test-case-id="${caseUnassignedId}"]`),
		).toHaveCount(0);
	});

	test("step shortcut codes are high contrast while shortcut mode is active", async ({
		page,
	}) => {
		await page.goto(`/workspaces/${workspaceId}/tests`);

		const shortcut = page.getByTestId(
			`test-case-steps-shortcut-${caseInFolderId}`,
		);
		await expect(shortcut).toHaveText("S");

		await page.keyboard.press("s");
		await expect(shortcut).toHaveText(/^\d+$/);

		const colors = await shortcut.evaluate((element) => {
			const styles = window.getComputedStyle(element);
			return { foreground: styles.color, background: styles.backgroundColor };
		});
		expect(
			contrastRatio(colors.foreground, colors.background),
		).toBeGreaterThanOrEqual(4.5);
	});

	test("chevron collapses and expands a parent folder", async ({
		page,
		request,
	}) => {
		const child = await createFolder(
			request,
			workspaceId,
			"Child folder",
			folderId,
		);

		await page.goto(`/workspaces/${workspaceId}/tests`);

		// Parent has a child folder → chevron renders and the child is visible.
		const toggle = page.getByTestId(`test-folder-${folderId}-toggle`);
		await expect(toggle).toBeVisible();
		await expect(toggle).toHaveAttribute("aria-label", "Collapse folder");
		await expect(page.getByTestId(`test-folder-${child.id}`)).toBeVisible();

		// Collapse — child row disappears and the aria-label flips to expand.
		await toggle.click();
		await expect(page.getByTestId(`test-folder-${child.id}`)).toHaveCount(0);
		await expect(toggle).toHaveAttribute("aria-label", "Expand folder");

		// Expand again.
		await toggle.click();
		await expect(page.getByTestId(`test-folder-${child.id}`)).toBeVisible();
		await expect(toggle).toHaveAttribute("aria-label", "Collapse folder");
	});

	test("chevron click does not select the parent folder", async ({
		page,
		request,
	}) => {
		await createFolder(request, workspaceId, "Child folder", folderId);

		await page.goto(`/workspaces/${workspaceId}/tests`);

		// "All Tests" is the default selection. Clicking the chevron must not
		// re-select the parent folder — stopPropagation on the inner click.
		const caseUnassignedRow = page.locator(
			`tr[data-test-case-id="${caseUnassignedId}"]`,
		);
		await expect(caseUnassignedRow).toBeVisible();

		await page.getByTestId(`test-folder-${folderId}-toggle`).click();

		// Unassigned case is still shown → selection didn't change to the folder.
		await expect(caseUnassignedRow).toBeVisible();
	});

	test('"All Tests" icon aligns horizontally with root folder icon', async ({
		page,
	}) => {
		await page.goto(`/workspaces/${workspaceId}/tests`);

		const allIcon = page.getByTestId("test-folder-all-icon");
		const folderIcon = page.getByTestId(`test-folder-${folderId}-icon`);
		await expect(allIcon).toBeVisible();
		await expect(folderIcon).toBeVisible();

		// Measure both icons in the same frame while the sidebar slides in.
		const [allX, folderX] = await allIcon
			.or(folderIcon)
			.evaluateAll((icons) => icons.map((icon) => icon.getBoundingClientRect().x));
		expect(Math.abs(allX - folderX)).toBeLessThan(2);
	});
});
