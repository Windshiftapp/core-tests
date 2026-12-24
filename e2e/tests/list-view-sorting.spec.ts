import {
	createItemViaAPI,
	createPriorityViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";

/**
 * GH #262 / WI-1348: the list view's column headers sort server-side. Clicking
 * a sortable header orders the rows by that column and toggles direction.
 */
test.describe("List view column sorting", () => {
	test("sorts by priority asc then desc from the header", async ({ page, request }) => {
		const stamp = Date.now();
		const workspace = await createWorkspaceViaAPI(request, {
			name: `list-sort-${stamp}`,
			key: `LS${stamp.toString().slice(-6)}`.toUpperCase(),
			description: "WI-1348 list view sorting",
		});

		// A lower sort_order is the more urgent priority, matching the seeded
		// catalog (Critical = 1 … Low = 4). Distinct values keep the server
		// ordering unambiguous.
		const critical = await createPriorityViaAPI(request, {
			name: `Critical ${stamp}`, sort_order: 10,
		});
		const medium = await createPriorityViaAPI(request, {
			name: `Medium ${stamp}`, sort_order: 20,
		});
		const low = await createPriorityViaAPI(request, {
			name: `Low ${stamp}`, sort_order: 30,
		});

		const titles = {
			[critical.id]: "CriticalPrio",
			[medium.id]: "MediumPrio",
			[low.id]: "LowPrio",
		};
		for (const priority of [critical, medium, low]) {
			await createItemViaAPI(request, workspace.id, {
				title: `${titles[priority.id]} ${stamp}`,
				priority_id: priority.id,
			});
		}

		await page.goto(`/workspaces/${workspace.id}/list`);
		const rows = page.getByTestId(/^workspace-item-row-/);
		await expect(rows).toHaveCount(3);

		const orderTitles = () =>
			rows.evaluateAll((elements) =>
				elements.map((element) => element.textContent ?? ""),
			);
		const contains = (haystacks: string[], needle: string) =>
			haystacks.findIndex((haystack) => haystack.includes(needle));
		const isOrdered = async (first: string, second: string) => {
			const titlesInOrder = await orderTitles();
			return (
				contains(titlesInOrder, first) !== -1 &&
				contains(titlesInOrder, first) < contains(titlesInOrder, second)
			);
		};

		// Priority sorts by urgency, not by the priority's numeric id: ascending
		// reads least urgent first.
		await page.getByTestId("list-sort-priority").click();
		await expect.poll(() => isOrdered("LowPrio", "MediumPrio")).toBe(true);
		await expect.poll(() => isOrdered("MediumPrio", "CriticalPrio")).toBe(true);

		// Second click flips to descending: most urgent first.
		await page.getByTestId("list-sort-priority").click();
		await expect.poll(() => isOrdered("CriticalPrio", "MediumPrio")).toBe(true);
		await expect.poll(() => isOrdered("MediumPrio", "LowPrio")).toBe(true);
	});
});
