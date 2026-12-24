import { createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { generateWorkspace } from "../fixtures/test-data";
import { expectContained, scrollToContent } from "../helpers/scroll-to-content";
import { KnowledgePage } from "../pages/knowledge.page";

test.afterEach(async ({ page }, testInfo) => {
	if (
		testInfo.status === testInfo.expectedStatus ||
		!testInfo.title.startsWith("long page")
	)
		return;
	const layout = await page
		.getByTestId("page-editor")
		.getByText("Final paragraph.", { exact: true })
		.evaluate((el) => {
			const chain = [];
			for (let node = el; node; node = node.parentElement) {
				const rect = node.getBoundingClientRect();
				const css = getComputedStyle(node);
				chain.push({
					tag: node.tagName,
					className: node.className,
					top: rect.top,
					bottom: rect.bottom,
					height: rect.height,
					scrollHeight: node.scrollHeight,
					clientHeight: node.clientHeight,
					scrollTop: node.scrollTop,
					overflowY: css.overflowY,
					flex: css.flex,
				});
			}
			return { chain, fonts: document.fonts.status };
		});
	await testInfo.attach("layout.json", {
		body: JSON.stringify(layout, null, 2),
		contentType: "application/json",
	});
});

for (const mode of ["edit", "read"]) {
	test(`long page can scroll to its end in ${mode} mode @critical-browser`, async ({
		page,
		request,
	}, testInfo) => {
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace("page-content-end"),
		);
		try {
			const response = await request.post(
				`/api/v2/workspaces/${workspace.id}/pages`,
				{
					data: {
						title: "Long document",
						content: `${"# Section\n\nA paragraph of content.\n\n".repeat(80)}Final paragraph.`,
					},
				},
			);
			expect(response.ok()).toBe(true);
			const created = (await response.json()).data;
			await page.setViewportSize({ width: 1280, height: 480 });
			await page.goto(`/workspaces/${workspace.id}/pages/${created.id}`);
			await page.getByTestId(`page-mode-${mode}`).click();
			await expect(page.getByTestId(`page-mode-${mode}`)).toHaveAttribute(
				"aria-pressed",
				"true",
			);
			const final = page
				.getByTestId("page-editor")
				.getByText("Final paragraph.", { exact: true });
			await expect(final).toBeAttached();
			await page.evaluate(() => document.fonts.ready);
			// The document must stay within its canvas, including the last paragraph.
			await expect
				.poll(async () => {
					const canvas = await page.getByTestId("page-canvas").boundingBox();
					const paragraph = await final.boundingBox();
					if (!canvas || !paragraph)
						throw new Error("Document is not rendered");
					return canvas.y + canvas.height - (paragraph.y + paragraph.height);
				})
				.toBeGreaterThanOrEqual(0);
			await scrollToContent(page, page.getByTestId("pages-view"), final);
			await expectContained(page.getByTestId("pages-view"), final);
			await expect(page.locator("#pages-add-button")).toBeInViewport();
			await page.setViewportSize({ width: 900, height: 320 });
			await scrollToContent(page, page.getByTestId("pages-view"), final);
			await expectContained(page.getByTestId("pages-view"), final);
			await expect(page.locator("#pages-add-button")).toBeInViewport();
			await page.screenshot({
				path: testInfo.outputPath(`page-content-${mode}.png`),
			});
		} finally {
			expect(
				(await request.delete(`/api/v2/workspaces/${workspace.id}`)).status(),
			).toBe(204);
		}
	});
}

test("header action row meets the editor toolbar divider on the right", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("page-toolbar-align"),
	);
	try {
		const response = await request.post(
			`/api/v2/workspaces/${workspace.id}/pages`,
			{ data: { title: "Alignment", content: "Body." } },
		);
		expect(response.ok(), await response.text()).toBeTruthy();
		const created = (await response.json()).data;

		// The pane opens full-width; 1440px and 1100px both land at the full
		// pane width now, so the header controls must share the divider's
		// right edge in either frame.
		for (const width of [1440, 1100]) {
			await page.setViewportSize({ width, height: 900 });
			await page.goto(`/workspaces/${workspace.id}/pages/${created.id}`);
			const kebab = page.getByTestId("page-toolbar-kebab");
			const divider = page
				.getByTestId("page-editor")
				.getByTestId("milkdown-toolbar");
			await expect(kebab).toBeVisible();
			await expect(divider).toBeVisible();
			await page.evaluate(() => document.fonts.ready);
			await expect
				.poll(async () => {
					const kebabBox = await kebab.boundingBox();
					const dividerBox = await divider.boundingBox();
					if (!kebabBox || !dividerBox)
						throw new Error("Toolbars are not rendered");
					return Math.abs(
						kebabBox.x + kebabBox.width - (dividerBox.x + dividerBox.width),
					);
				})
				.toBeLessThanOrEqual(1);
		}
	} finally {
		expect(
			(await request.delete(`/api/v2/workspaces/${workspace.id}`)).status(),
		).toBe(204);
	}
});

test("title shares the top row with the header actions", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("page-header-row"),
	);
	try {
		const response = await request.post(
			`/api/v2/workspaces/${workspace.id}/pages`,
			{ data: { title: "Alignment", content: "Body." } },
		);
		expect(response.ok(), await response.text()).toBeTruthy();
		const created = (await response.json()).data;

		await page.setViewportSize({ width: 1440, height: 900 });
		await page.goto(`/workspaces/${workspace.id}/pages/${created.id}`);
		const title = page.locator("#page-title-input");
		const kebab = page.getByTestId("page-toolbar-kebab");
		await expect(title).toBeVisible();
		await expect(kebab).toBeVisible();
		await page.evaluate(() => document.fonts.ready);
		await expect
			.poll(async () => {
				const titleBox = await title.boundingBox();
				const kebabBox = await kebab.boundingBox();
				if (!titleBox || !kebabBox) throw new Error("Header is not rendered");
				return {
					onSameRow:
						Math.abs(
							titleBox.y +
								titleBox.height / 2 -
								(kebabBox.y + kebabBox.height / 2),
						) <= 8,
					titleLeftOfActions: titleBox.x < kebabBox.x,
				};
			})
			.toEqual({ onSameRow: true, titleLeftOfActions: true });
	} finally {
		expect(
			(await request.delete(`/api/v2/workspaces/${workspace.id}`)).status(),
		).toBe(204);
	}
});

test("requirement key aligns with toolbar controls and type aligns with the page title", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("page-requirement-layout"),
	);
	const base = `/workspaces/${workspace.id}`;
	try {
		await page.goto(`${base}/nav-config`);
		await page.getByTestId("nav-config-toggle-requirements").click();
		await expect(page.getByTestId("workspace-nav-requirements")).toBeVisible();
		const response = await request.post(`/api/v2${base}/requirements`, {
			data: {
				title: "Integration blueprint",
				content: "Body.",
				requirement_type: "use_case",
			},
		});
		expect(response.ok(), await response.text()).toBeTruthy();
		const doc = (await response.json()).data;
		await page.goto(`${base}/pages/${doc.page_id}`);
		const key = page.getByTestId("page-requirement-key");
		const type = page.getByTestId("page-requirement-type");
		const toggle = page.getByTestId("page-mode-toggle");
		const title = page.locator("#page-title-input");
		await expect(key).toHaveText(doc.key);
		await expect(type).toBeVisible();
		await page.evaluate(() => document.fonts.ready);
		for (const mode of ["edit", "read"]) {
			await page.getByTestId(`page-mode-${mode}`).click();
			await expect
				.poll(async () => {
					const [badge, controls, label, heading] = await Promise.all(
						[key, toggle, type, title].map((element) => element.boundingBox()),
					);
					if (!badge || !controls || !label || !heading)
						throw new Error("Requirement header is not rendered");
					return {
						keyOffset: Math.abs(
							badge.y + badge.height / 2 - (controls.y + controls.height / 2),
						),
						typeOffset: Math.abs(label.x - heading.x),
					};
				})
				.toEqual({ keyOffset: 0, typeOffset: 0 });
		}
	} finally {
		expect((await request.delete(`/api/v2${base}`)).status()).toBe(204);
	}
});

test("requirement properties align with the icon picker first and labels last", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("requirement-properties"),
	);
	const base = `/workspaces/${workspace.id}`;
	try {
		await page.setViewportSize({ width: 1600, height: 900 });
		await page.goto(`${base}/nav-config`);
		await page.getByTestId("nav-config-toggle-requirements").click();
		await expect(page.getByTestId("workspace-nav-requirements")).toBeVisible();
		const response = await request.post(`/api/v2${base}/requirements`, {
			data: { title: "Integration blueprint", requirement_type: "use_case" },
		});
		expect(response.ok(), await response.text()).toBeTruthy();
		const doc = (await response.json()).data;
		await page.goto(`${base}/requirements/${doc.requirement_number}`);
		const icon = page.getByTestId("page-icon-picker-trigger");
		const type = page.getByTestId("page-requirement-type");
		const chip = page.getByTestId("page-label-chip");
		const add = page.getByTestId("page-label-picker-trigger");
		await add.click();
		await page.getByTestId("page-label-picker-search").fill("spec");
		await page.getByTestId("page-label-picker-create").click();
		await expect(chip).toHaveText("spec");
		await page.keyboard.press("Escape");
		await page.evaluate(() => document.fonts.ready);
		const boxes = await Promise.all(
			[icon, type, chip, add].map((control) =>
				control.evaluate((element) => {
					const { left, right, top, height } = element.getBoundingClientRect();
					return { left, right, center: top + height / 2 };
				}),
			),
		);
		const centers = boxes.map((box) => box.center);
		expect
			.soft(Math.max(...centers) - Math.min(...centers))
			.toBeLessThanOrEqual(1);
		for (let i = 1; i < boxes.length; i++) {
			expect(boxes[i - 1].right).toBeLessThanOrEqual(boxes[i].left);
		}
		await icon.click();
		await expect(page.getByTestId("page-icon-picker-menu")).toBeVisible();
	} finally {
		expect((await request.delete(`/api/v2${base}`)).status()).toBe(204);
	}
});

test("a long title wraps instead of clipping in edit and read mode", async ({
	page,
	request,
}) => {
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace("page-title-wrap"),
	);
	try {
		const longTitle =
			"Bulk Work Item Operations — API and Atomic Updates for Concurrent Editors";
		const shortTitle = "Short title";
		const created: Array<{ id: number; title: string }> = [];
		for (const title of [longTitle, shortTitle]) {
			const response = await request.post(
				`/api/v2/workspaces/${workspace.id}/pages`,
				{ data: { title, content: "Body." } },
			);
			expect(response.ok(), await response.text()).toBeTruthy();
			created.push((await response.json()).data);
		}
		const [longPage, shortPage] = created;

		// The pane opens full-width, so the long title must still wrap inside
		// the title column that shares the row with the header actions.
		await page.setViewportSize({ width: 1440, height: 900 });
		await page.goto(`/workspaces/${workspace.id}/pages/${longPage.id}`);
		const knowledge = new KnowledgePage(page);
		await expect(knowledge.titleInput).toHaveValue(longTitle);

		const titleMetrics = () =>
			knowledge.titleInput.evaluate((el) => {
				const lineHeight = Number.parseFloat(getComputedStyle(el).lineHeight);
				return {
					clippedHorizontally: el.scrollWidth > el.clientWidth + 1,
					clippedVertically: el.scrollHeight > el.clientHeight + 1,
					wrapped: el.clientHeight > lineHeight * 1.5,
				};
			});

		for (const mode of ["edit", "read"] as const) {
			await page.getByTestId(`page-mode-${mode}`).click();
			await expect(page.getByTestId(`page-mode-${mode}`)).toHaveAttribute(
				"aria-pressed",
				"true",
			);
			await expect.poll(titleMetrics).toEqual({
				clippedHorizontally: false,
				clippedVertically: false,
				wrapped: true,
			});
		}

		// Switching pages in place must re-measure the height for the new title.
		await knowledge.selectPage(shortPage.id);
		await expect(knowledge.titleInput).toHaveValue(shortTitle);
		await expect.poll(titleMetrics).toEqual({
			clippedHorizontally: false,
			clippedVertically: false,
			wrapped: false,
		});
		await knowledge.selectPage(longPage.id);
		await expect(knowledge.titleInput).toHaveValue(longTitle);
		await expect.poll(titleMetrics).toEqual({
			clippedHorizontally: false,
			clippedVertically: false,
			wrapped: true,
		});
	} finally {
		expect(
			(await request.delete(`/api/v2/workspaces/${workspace.id}`)).status(),
		).toBe(204);
	}
});
