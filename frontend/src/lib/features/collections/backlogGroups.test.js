import { describe, expect, it } from "vitest";
import { backlogReorderNeighbors } from "./backlogGroups.js";

describe("backlog block drop positions", () => {
	const rows = [1, 2, 3, 4, 5].map((id) => ({ id }));

	it("skips the whole selection on either side of an insertion gap", () => {
		const gap = { previous_item_id: 1, next_item_id: 4 };
		expect(backlogReorderNeighbors(rows, [2, 3, 5], 1, "bottom")).toEqual(gap);
		expect(backlogReorderNeighbors(rows, [2, 3, 5], 4, "top")).toEqual(gap);
	});

	it("ignores a drop on the selection or at either edge of its current position", () => {
		expect(backlogReorderNeighbors(rows, [2, 3], 3, "top")).toBeNull();
		expect(backlogReorderNeighbors(rows, [2, 3], 1, "bottom")).toBeNull();
		expect(backlogReorderNeighbors(rows, [2, 3], 4, "top")).toBeNull();
	});

	it("rejects a drop if a selected item has left the target group", () => {
		expect(backlogReorderNeighbors(rows, [2, 6], 5, "bottom")).toBeNull();
	});
});
