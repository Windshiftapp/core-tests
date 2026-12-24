import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";
import { KnowledgePage } from "../pages/knowledge.page";

test.describe.configure({ retries: 0 });

test("scrolls a long page tree with no selected page and after opening a page", async ({
	page,
	request,
}) => {
	await page.setViewportSize({ width: 1280, height: 600 });
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("pages-scroll"),
	);
	try {
		const ids: number[] = [];
		for (let index = 0; index < 30; index++) {
			const response = await request.post(
				`/api/v2/workspaces/${workspace.id}/pages`,
				{
					data: {
						title: `Page ${String(index).padStart(2, "0")}`,
						content: "",
					},
				},
			);
			expect(response.ok(), await response.text()).toBeTruthy();
			ids.push((await response.json()).data.id);
		}

		const knowledge = new KnowledgePage(page);
		await knowledge.gotoIndex(String(workspace.id));
		await expect(page.getByTestId("pages-view")).toBeVisible();
		await expect(knowledge.titleInput).toHaveCount(0);
		const scroll = page.getByTestId("pages-navigation-scroll");
		const lastPage = knowledge
			.treeItem(ids[ids.length - 1])
			.getByTestId("page-tree-page");
		await expect(lastPage).toBeAttached();
		await expect(lastPage).not.toBeInViewport();
		await scroll.hover();
		await page.mouse.wheel(0, 3000);
		await expect(lastPage).toBeInViewport();
		await expect(knowledge.addButton).toBeInViewport();

		await lastPage.click();
		await expect(knowledge.titleInput).toHaveValue("Page 29");
		await scroll.hover();
		await page.mouse.wheel(0, -3000);
		await expect(
			knowledge.treeItem(ids[0]).getByTestId("page-tree-page"),
		).toBeInViewport();
		await expect(knowledge.titleInput).toBeInViewport();
	} finally {
		const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
		expect(response.ok(), await response.text()).toBeTruthy();
	}
});

test("switches wiki pages without reloading navigation or dropping a pending edit", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("pages-navigation"),
	);
	const pagesPath = `/api/v2/workspaces/${workspace.id}/pages`;
	try {
		const ids: number[] = [];
		for (const title of ["First page", "Second page"]) {
			const response = await request.post(pagesPath, {
				data: { title, content: "" },
			});
			expect(response.ok(), await response.text()).toBeTruthy();
			ids.push((await response.json()).data.id);
		}

		const knowledge = new KnowledgePage(page);
		await knowledge.gotoPage(String(workspace.id), ids[0]);
		const secondPage = knowledge.treeItem(ids[1]).getByTestId("page-tree-page");
		await expect(secondPage).toBeVisible();
		await expect(knowledge.titleInput).toHaveValue("First page");
		const navigationReads: string[] = [];
		const navigationPaths = [
			`/api/workspaces/${workspace.id}/bootstrap`,
			pagesPath,
			`${pagesPath}/effective-levels`,
		];
		page.on("request", (req) => {
			const path = new URL(req.url()).pathname;
			if (
				req.method() === "GET" &&
				navigationPaths.some((suffix) => path.endsWith(suffix))
			) {
				navigationReads.push(path);
			}
		});

		await knowledge.titleInput.fill("Edited first page");
		const saved = page.waitForResponse(
			(res) =>
				res.request().method() === "PATCH" &&
				new URL(res.url()).pathname.endsWith(`${pagesPath}/${ids[0]}`),
		);
		await secondPage.click();
		await expect(knowledge.titleInput).toHaveValue("Second page");
		expect((await saved).ok()).toBeTruthy();

		await knowledge.treeItem(ids[0]).getByTestId("page-tree-page").click();
		await expect(knowledge.titleInput).toHaveValue("Edited first page");
		expect(navigationReads).toEqual([]);
	} finally {
		const response = await request.delete(`/api/v2/workspaces/${workspace.id}`);
		expect(response.ok(), await response.text()).toBeTruthy();
	}
});
