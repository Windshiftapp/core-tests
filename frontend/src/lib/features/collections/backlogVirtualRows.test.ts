import { expect, it } from "vitest";
import { projectBacklogRows } from "./backlogVirtualRows";

it("projects one ordered sequence with collapsed headers, empty destinations and unassigned items", () => {
	const sections = [
		{ iteration: { id: 1 }, items: [{ id: 10, workspace_id: 2 }] },
		{ iteration: { id: 2 }, items: [{ id: 20, workspace_id: 2 }] },
		{ iteration: { id: 3 }, items: [] },
		{ iteration: null, items: [{ id: 30, workspace_id: 2 }] },
	];
	const rows = projectBacklogRows(sections, new Set([2]));
	expect(rows.map((row) => [row.key, row.kind, row.sectionId])).toEqual([
		["section:1", "header", 1],
		["item:2:10", "item", 1],
		["section:2", "header", 2],
		["section:3", "header", 3],
		["empty:3", "empty", 3],
		["section:unassigned", "header", "unassigned"],
		["item:2:30", "item", "unassigned"],
	]);
	expect(rows[1].item).toBe(sections[0].items[0]);
	expect(sections[1].items).toHaveLength(1);
});
