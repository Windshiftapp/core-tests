import { describe, expect, test } from "vitest";
import { buildContext } from "./context.js";
import { searchProvider } from "./providers/searchProvider.js";
import { workspacesProvider } from "./providers/workspacesProvider.js";
import { rankCommands } from "./rank.js";

const t = (_key, params) => params?.name || "Board";

describe("palette query matching", () => {
	test("searches all cached workspaces before applying display caps", () => {
		const workspaces = Array.from({ length: 12 }, (_, i) => ({
			id: i + 1,
			name: `Team ${i + 1}`,
		}));
		const commands = workspacesProvider({ workspaces, t });
		expect(rankCommands("Team 12", commands).map((c) => c.id)).toContain(
			"goto-workspace-12",
		);
		expect(rankCommands("", commands)).toHaveLength(8);
	});

	test("trims queries for matching and item-key bucket ordering", () => {
		const commands = workspacesProvider({
			workspaces: [{ id: 1, name: "Board" }],
			t,
		});
		expect(rankCommands(" board ", commands)).toEqual(
			rankCommands("board", commands),
		);
	});

	test.each(["UniqueNeedle", 'status = "Open"'])(
		"keeps server hits for owning query %s",
		(query) => {
			const commands = searchProvider({
				query,
				workItemsQuery: query,
				workItems: [
					{
						id: 7,
						title: "Unrelated title",
						workspace_id: 2,
						workspace_key: "WS",
						status: "Open",
					},
				],
			});
			expect(rankCommands(query, commands).map((c) => c.id)).toEqual([
				"goto-item-7",
			]);
			expect(rankCommands("unrelated next query", commands)).toEqual([]);
		},
	);
});

describe("palette route context", () => {
	const workspace = { id: 7, key: "TEAM", name: "Team" };
	const item = {
		id: 90,
		workspace_id: 7,
		workspace_key: "TEAM",
		workspace_item_number: 12,
	};
	const context = (path, params = {}, extra = {}) =>
		buildContext({
			route: { path, params },
			currentWorkspace: workspace,
			workspaces: [workspace],
			t,
			...extra,
		});

	test.each([
		"/collections/42/board",
		"/admin/channels/42",
		"/assets/42",
		"/teams/42",
	])("%s has no workspace context", (path) => {
		const ctx = context(path, { id: "42" });
		expect(ctx.workspaceId).toBeNull();
		expect(ctx.workspace).toBeNull();
		expect(ctx.collectionId).toBe(
			path.startsWith("/collections/") ? "42" : null,
		);
	});

	test("uses workspace and collection IDs only in their route family", () => {
		const ctx = context("/workspaces/7/collections/42/board", {
			id: "7",
			collectionId: "42",
		});
		expect([ctx.workspaceId, ctx.workspace, ctx.collectionId]).toEqual([
			7,
			workspace,
			"42",
		]);
	});

	test("does not use a stale workspace snapshot while a different route hydrates", () => {
		const ctx = context("/workspaces/8/board", { id: "8" });
		expect([ctx.workspaceId, ctx.workspace]).toEqual([8, null]);
	});

	test("resolves personal routes from the personal workspace rather than the previous workspace", () => {
		const personal = { id: 9, is_personal: true };
		const ctx = context(
			"/personal/calendar",
			{},
			{ workspaces: [workspace, personal] },
		);
		expect([ctx.workspaceId, ctx.workspace]).toEqual([9, personal]);
	});

	test.each([
		["/workspace/TEAM/item/12", { workspaceKey: "TEAM", itemNumber: "12" }],
		["/item/TEAM-12", { itemKey: "TEAM-12" }],
	])("uses the hydrated item on %s", (path, params) => {
		const ctx = context(path, params, { item });
		expect([ctx.workspaceId, ctx.workspace, ctx.itemId, ctx.item]).toEqual([
			7,
			workspace,
			90,
			item,
		]);
	});

	test("does not reuse a hydrated item for a different key", () => {
		const ctx = context("/item/TEAM-13", { itemKey: "TEAM-13" }, { item });
		expect([ctx.workspaceId, ctx.workspace, ctx.itemId, ctx.item]).toEqual([
			null,
			null,
			null,
			null,
		]);
	});
});
