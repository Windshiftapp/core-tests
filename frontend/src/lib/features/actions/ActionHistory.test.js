import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	getRevisions: vi.fn(),
	getRevision: vi.fn(),
}));

vi.mock("../../api/actions.js", () => ({ actions: mocks }));
vi.mock("../../stores/i18n.svelte.js", () => ({
	t: (key, fallback) => fallback ?? key,
}));

import ActionHistory from "./ActionHistory.svelte";

const summaries = [
	{
		id: 52,
		action_id: 9,
		revision_number: 2,
		source: "update",
		editor_username: "ada",
		editor_source: "USER",
		changed_fields: ["nodes", "name"],
		created_at: "2026-11-02T10:00:00Z",
	},
	{
		id: 51,
		action_id: 9,
		revision_number: 1,
		source: "create",
		editor_username: "ada",
		editor_source: "USER",
		changed_fields: ["name", "nodes"],
		created_at: "2026-11-01T10:00:00Z",
	},
];

const detail = {
	...summaries[0],
	change_summary: "changed nodes, name",
	snapshot: {
		name: "Notify support",
		is_enabled: true,
		trigger_type: "manual",
		nodes: [
			{ id: 21, node_type: "trigger", node_config: "{}" },
			{ id: 22, node_type: "set_field", node_config: '{"field_name":"description"}' },
		],
		edges: [{ id: 31, source_node_id: 21, target_node_id: 22, edge_type: "default" }],
	},
};

beforeEach(() => {
	vi.clearAllMocks();
	mocks.getRevisions.mockResolvedValue(structuredClone(summaries));
	mocks.getRevision.mockResolvedValue(structuredClone(detail));
});
afterEach(cleanup);

describe("action definition history", () => {
	it("lists revisions and opens an immutable snapshot", async () => {
		render(ActionHistory, { workspaceId: 4, action: { id: 9, name: "Notify support" }, onBack: vi.fn() });

		const row = await screen.findByTestId("action-history-row-52");
		expect(row).toHaveTextContent("#2");
		expect(row).toHaveTextContent("nodes, name");

		await fireEvent.click(screen.getByTestId("action-history-details-52"));

		await waitFor(() => expect(mocks.getRevision).toHaveBeenCalledWith(4, 9, 52));
		const modal = await screen.findByTestId("action-revision-detail");
		expect(modal).toHaveTextContent("Notify support");
		expect(screen.getByTestId("action-revision-changed-fields")).toHaveTextContent(
			"nodes, name",
		);
		expect(screen.getByTestId("action-revision-node-1")).toHaveTextContent("set_field");
	});

	it("renders an empty state without revisions", async () => {
		mocks.getRevisions.mockResolvedValue([]);
		render(ActionHistory, { workspaceId: 4, action: { id: 9, name: "Notify support" }, onBack: vi.fn() });
		await waitFor(() => expect(mocks.getRevisions).toHaveBeenCalled());
		expect(screen.queryByTestId("action-history-row-52")).not.toBeInTheDocument();
	});
});
