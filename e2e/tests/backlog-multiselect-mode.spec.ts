import {
	authenticateAdminRequest,
	createItemViaAPI,
	createIterationViaAPI,
	createWorkspaceViaAPI,
	listIterationTypesViaAPI,
	updateItemViaAPI,
} from "../fixtures/api-helpers";
import {
	type Locator,
	expect,
	test,
} from "../fixtures/context-path";
import { generateItem, generateIteration, generateWorkspace } from "../fixtures/test-data";

/**
 * Backlog multi-select mode.
 *
 * The backlog reuses the board's explicit selection mode: rows carry no
 * checkbox at rest, entering the mode dims unselected rows and reveals the bulk
 * toolbar, and leaving the mode restores the plain backlog. The row's drag
 * handle is replaced by the checkbox while the mode is active.
 */

test.describe.configure({ retries: 0 });

test.describe("Backlog multi-select mode", () => {
	test("drags a selection in backlog order and still moves unselected rows individually", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const suffix = `drag${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		try {
			const ids: number[] = [];
			for (const name of ["A", "B", "C", "D", "E", "F"]) {
				const item = await createItemViaAPI(request, ws.id, { title: `${name} ${suffix}` });
				ids.push(item.id);
			}
			const [a, b, c, d, e, f] = ids;
			const row = (id: number) => page.getByTestId(`backlog-row-${id}`);
			const order = () =>
				page.getByTestId("backlog-item").evaluateAll((rows) =>
					rows.map((el) => Number(el.getAttribute("data-item-id"))),
				);
			await page.goto(`/workspaces/${ws.id}/backlog`);
			await expect.poll(order).toEqual(ids);
			await page.getByTestId("backlog-select-mode-toggle").click();
			await page.getByTestId(`backlog-row-select-${e}`).click();
			await row(c).click();
			await expect(page.getByTestId("backlog-bulk-count")).toContainText("2");
			const box = await row(a).boundingBox();
			if (!box) throw new Error("Drop target has no layout box");
			await row(e).dragTo(row(a), { targetPosition: { x: 60, y: box.height - 4 } });
			await expect.poll(order).toEqual([a, c, e, b, d, f]);
			await expect(page.getByTestId("backlog-bulk-count")).toContainText("2");
			await row(f).dragTo(row(c), { targetPosition: { x: 60, y: 4 } });
			await expect.poll(order).toEqual([a, f, c, e, b, d]);
			await row(c).dragTo(row(d), { targetPosition: { x: 60, y: 4 } });
			await expect.poll(order).toEqual([a, f, b, c, e, d]);
			await page.reload();
			await expect.poll(order).toEqual([a, f, b, c, e, d]);
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});

	test("keeps a shift selection in its section when dropped on another iteration", async ({
		page,
		request,
	}) => {
		await authenticateAdminRequest(request);
		const suffix = `scope${Date.now()}`;
		const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
		try {
			const [type] = await listIterationTypesViaAPI(request);
			const iteration = await createIterationViaAPI(request, {
				...generateIteration(suffix),
				workspace_id: ws.id,
				type_id: type.id,
			});
			const target = await createItemViaAPI(request, ws.id, { title: `Target ${suffix}` });
			await updateItemViaAPI(request, target.id, { iteration_id: iteration.id });
			const first = await createItemViaAPI(request, ws.id, { title: `First ${suffix}` });
			const second = await createItemViaAPI(request, ws.id, { title: `Second ${suffix}` });
			await page.goto(`/workspaces/${ws.id}/backlog`);
			const row = (id: number) => page.getByTestId(`backlog-row-${id}`);
			await row(first.id).click({ modifiers: ["Shift"] });
			await row(second.id).click({ modifiers: ["Shift"] });
			await expect(page.getByTestId("backlog-bulk-count")).toContainText("2");
			await row(second.id).dragTo(row(target.id));
			await row(first.id).dragTo(page.getByTestId(`backlog-iteration-section-${iteration.id}`));
			await page.reload();
			for (const item of [first, second]) {
				await expect(page.getByTestId("backlog-item").filter({ has: row(item.id) }))
					.toHaveAttribute("data-section-id", "unassigned");
			}
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});

	test("dims unselected rows and reveals bulk actions only while active", async ({
		page,
		request,
	}) => {
		test.setTimeout(60_000);
		await authenticateAdminRequest(request);

		const suffix = `bms${Date.now()}`;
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
			await page.goto(`/workspaces/${ws.id}/backlog`);
			const firstCard = page.getByTestId(`backlog-row-${first.id}`);
			const secondCard = page.getByTestId(`backlog-row-${second.id}`);
			await expect(firstCard).toBeVisible({ timeout: 15_000 });
			await expect(secondCard).toBeVisible();

			// At rest the backlog shows no selection chrome.
			await expect(page.getByTestId(`backlog-row-select-${first.id}`)).toHaveCount(0);
			await expect(page.getByTestId("backlog-bulk-toolbar")).toHaveCount(0);
			await expect.poll(() => opacityOf(firstCard)).toBe("1");

			// Enter selection mode: the drag handle is replaced by a checkbox,
			// rows dim, and the toolbar shows.
			await page.getByTestId("backlog-select-mode-toggle").click();
			await expect(page.getByTestId("backlog-bulk-toolbar")).toBeVisible();
			await expect(page.getByTestId("backlog-bulk-hint")).toBeVisible();
			await expect(page.getByTestId(`backlog-row-select-${first.id}`)).toBeVisible();
			await expect(page.getByTestId(`backlog-drag-${first.id}`)).toHaveCount(0);
			await expect.poll(() => opacityOf(firstCard)).toBe("0.5");
			await expect.poll(() => opacityOf(secondCard)).toBe("0.5");

			// Clicking a row selects it and makes it fully opaque again.
			await firstCard.click();
			await expect(page.getByTestId(`backlog-row-select-${first.id}`)).toHaveAttribute(
				"aria-pressed",
				"true",
			);
			await expect(page.getByTestId("backlog-bulk-count")).toContainText("1");
			await expect.poll(() => opacityOf(firstCard)).toBe("1");
			await expect.poll(() => opacityOf(secondCard)).toBe("0.5");
			await expect(page.getByTestId("backlog-bulk-status")).toBeEnabled();

			// Shift-click extends the selection across the visible rows.
			await secondCard.click({ modifiers: ["Shift"] });
			await expect(page.getByTestId("backlog-bulk-count")).toContainText("2");

			// Clear empties the selection but keeps the mode open.
			await page.getByTestId("backlog-bulk-clear").click();
			await expect(page.getByTestId("backlog-bulk-hint")).toBeVisible();

			// Done exits the mode and restores the drag handles.
			await page.getByTestId("backlog-bulk-done").click();
			await expect(page.getByTestId("backlog-bulk-toolbar")).toHaveCount(0);
			await expect(page.getByTestId(`backlog-row-select-${first.id}`)).toHaveCount(0);
			await expect(page.getByTestId(`backlog-drag-${first.id}`)).toBeVisible();
			await expect.poll(() => opacityOf(firstCard)).toBe("1");
		} finally {
			expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
		}
	});
});
