import {
	cleanup,
	fireEvent,
	render,
	screen,
	waitFor,
} from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	getAll: vi.fn(),
	get: vi.fn(),
	create: vi.fn(),
	update: vi.fn(),
	navigate: vi.fn(),
	errorToast: vi.fn(),
	successToast: vi.fn(),
	canManage: true,
	canSetActor: true,
}));
vi.mock("../../api/actions.js", () => ({ actions: mocks }));
vi.mock("../../api/workspaces.js", () => ({
	workspaces: { getStatuses: async () => [] },
}));
vi.mock("../../stores/statusCategories.svelte.js", () => ({
	statusCategoriesStore: { init: async () => {} },
}));
vi.mock("../../stores/workspacePermissions.svelte.js", () => ({
	workspacePermissions: { canManageActions: () => mocks.canManage },
}));
vi.mock("../../stores/permissions.svelte.js", () => ({
	permissionStore: { hasPermissionKey: () => mocks.canSetActor },
}));
vi.mock("../../stores/toasts.svelte.js", () => ({
	errorToast: mocks.errorToast,
	successToast: mocks.successToast,
}));
vi.mock("../../router.js", () => ({ navigate: mocks.navigate }));
vi.mock("../../stores/i18n.svelte.js", () => ({
	t: (key, params = {}) =>
		key === "actions.copyName" ? `Copy of ${params.name}` : key,
}));
vi.mock("./ActionFlowEditor.svelte", async () => ({
	default: (await import("../items/ItemDetailChildStub.svelte")).default,
}));
vi.mock("./ActionLogs.svelte", async () => ({
	default: (await import("../items/ItemDetailChildStub.svelte")).default,
}));
vi.mock("./ActionHistory.svelte", async () => ({
	default: (await import("../items/ItemDetailChildStub.svelte")).default,
}));
vi.mock("./ActionTemplatePicker.svelte", async () => ({
	default: (await import("../items/ItemDetailChildStub.svelte")).default,
}));
vi.mock("./TestActionModal.svelte", async () => ({
	default: (await import("../items/ItemDetailChildStub.svelte")).default,
}));

import ActionsSettings from "./ActionsSettings.svelte";

const source = {
	id: 9,
	workspace_id: 4,
	name: "Notify support",
	description: "Original description",
	is_enabled: true,
	trigger_type: "manual",
	trigger_config: "{}",
	triggers: [
		{ position: 0, trigger_type: "manual", trigger_config: "{}" },
		{ position: 1, trigger_type: "item_created", trigger_config: '{"item_type_id":2}' },
	],
	actor_user_id: 7,
	allowed_role_ids: [3],
	created_by: 1,
	created_at: "2026-11-01",
	nodes: [
		{
			id: 21,
			action_id: 9,
			node_type: "trigger",
			node_config: "{}",
			position_x: 10,
			position_y: 20,
		},
		{
			id: 22,
			action_id: 9,
			node_type: "condition",
			node_config: '{"field_name":"priority","operator":"eq","value":"2"}',
			position_x: 200,
			position_y: 20,
		},
		{
			id: 23,
			action_id: 9,
			node_type: "add_comment",
			node_config: '{"content":"Hello","is_private":false}',
			position_x: 400,
			position_y: 20,
		},
	],
	edges: [
		{
			id: 31,
			action_id: 9,
			source_node_id: 21,
			target_node_id: 22,
			edge_type: "default",
			source_handle: "output",
			target_handle: "input",
		},
		{
			id: 32,
			action_id: 9,
			source_node_id: 22,
			target_node_id: 23,
			edge_type: "true",
			source_handle: "true",
			target_handle: "input",
		},
	],
};

async function openMenu(item = "rename") {
	render(ActionsSettings, { workspaceId: 4 });
	await fireEvent.click(await screen.findByTestId("action-more-9"));
	const menuItem = await screen.findByTestId(`action-${item}-9`);
	expect(menuItem).toHaveTextContent(
		item === "rename" ? "actions.rename" : "common.duplicate",
	);
	await fireEvent.click(menuItem);
	return screen.findByTestId("action-details-name");
}

beforeEach(() => {
	vi.clearAllMocks();
	mocks.canManage = true;
	mocks.canSetActor = true;
	mocks.getAll.mockResolvedValue([
		{ ...source, nodes: undefined, edges: undefined },
	]);
	mocks.get.mockResolvedValue(structuredClone(source));
	mocks.update.mockResolvedValue({ ...source, name: "Renamed" });
	mocks.create.mockResolvedValue({ id: 99 });
});
afterEach(cleanup);

describe("action list metadata workflows", () => {
	it("renames and edits description with a metadata-only patch, then refreshes the list", async () => {
		const input = await openMenu();
		expect(input).toHaveValue(source.name);
		await fireEvent.input(input, { target: { value: "  Renamed  " } });
		await fireEvent.input(screen.getByTestId("action-details-description"), {
			target: { value: "  Updated description  " },
		});
		mocks.getAll.mockResolvedValue([
			{ ...source, name: "Renamed", description: "Updated description" },
		]);
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		await waitFor(() =>
			expect(mocks.update).toHaveBeenCalledWith(4, 9, {
				name: "Renamed",
				description: "Updated description",
			}),
		);
		await waitFor(() =>
			expect(
				screen.queryByTestId("action-details-modal"),
			).not.toBeInTheDocument(),
		);
		expect(screen.getByTestId("action-card-9")).toHaveTextContent("Renamed");
		expect(mocks.get).not.toHaveBeenCalled();
		expect(mocks.create).not.toHaveBeenCalled();
	});

	it("rejects blank names and cancels without writing", async () => {
		const input = await openMenu();
		await fireEvent.input(input, { target: { value: "   " } });
		expect(screen.getByTestId("action-details-submit")).toBeDisabled();
		await fireEvent.click(screen.getByTestId("action-details-cancel"));
		expect(
			screen.queryByTestId("action-details-modal"),
		).not.toBeInTheDocument();
		expect(mocks.update).not.toHaveBeenCalled();
		expect(mocks.create).not.toHaveBeenCalled();
	});

	it("keeps entered values available after a rename failure", async () => {
		mocks.update.mockRejectedValueOnce(new Error("Forbidden"));
		const input = await openMenu();
		await fireEvent.input(input, { target: { value: "Keep this name" } });
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		await waitFor(() => expect(mocks.errorToast).toHaveBeenCalled());
		expect(input).toHaveValue("Keep this name");
		expect(screen.getByTestId("action-details-submit")).not.toBeDisabled();
		expect(mocks.navigate).not.toHaveBeenCalled();
	});

	it("duplicates the full graph as disabled, preserving actor, roles, layout and branch handles", async () => {
		const input = await openMenu("duplicate");
		expect(input).toHaveValue("Copy of Notify support");
		await fireEvent.input(input, { target: { value: "  My copy  " } });
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(1));
		expect(mocks.get).toHaveBeenCalledWith(4, 9);
		expect(mocks.create).toHaveBeenCalledWith(4, {
			name: "My copy",
			description: source.description,
			is_enabled: false,
			trigger_type: "manual",
			trigger_config: "{}",
			triggers: source.triggers,
			actor_user_id: 7,
			allowed_role_ids: [3],
			nodes: source.nodes.map(({ action_id, ...node }) => node),
			edges: source.edges.map(({ id, action_id, ...edge }) => edge),
		});
		await waitFor(() =>
			expect(mocks.navigate).toHaveBeenCalledWith("/workspaces/4/actions/99"),
		);
		expect(mocks.update).not.toHaveBeenCalled();
		expect(source.is_enabled).toBe(true);
	});

	it("does not copy an actor override without permission or silently drop it", async () => {
		mocks.canSetActor = false;
		await openMenu("duplicate");
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		await waitFor(() =>
			expect(mocks.errorToast).toHaveBeenCalledWith(
				"actions.duplicateActorDenied",
			),
		);
		expect(mocks.create).not.toHaveBeenCalled();
		expect(mocks.navigate).not.toHaveBeenCalled();
		expect(screen.getByTestId("action-details-modal")).toBeInTheDocument();
	});

	it("can copy a triggering-user action without the set-actor permission", async () => {
		mocks.canSetActor = false;
		mocks.get.mockResolvedValue({
			...source,
			actor_user_id: undefined,
			allowed_role_ids: [],
		});
		await openMenu("duplicate");
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(1));
		expect(mocks.create.mock.calls[0][1].actor_user_id).toBeUndefined();
		expect(mocks.create.mock.calls[0][1].allowed_role_ids).toEqual([]);
	});

	it.each(["load", "create"])(
		"keeps the duplicate dialog open on %s failure",
		async (failure) => {
			if (failure === "load")
				mocks.get.mockRejectedValueOnce(new Error("Missing source"));
			else mocks.create.mockRejectedValueOnce(new Error("Forbidden"));
			const input = await openMenu("duplicate");
			await fireEvent.click(screen.getByTestId("action-details-submit"));
			await waitFor(() => expect(mocks.errorToast).toHaveBeenCalled());
			expect(input).toHaveValue("Copy of Notify support");
			expect(screen.getByTestId("action-details-submit")).not.toBeDisabled();
			expect(mocks.navigate).not.toHaveBeenCalled();
			if (failure === "load") expect(mocks.create).not.toHaveBeenCalled();
		},
	);

	it("prevents duplicate submissions while creation is pending", async () => {
		let resolve;
		mocks.create.mockReturnValueOnce(
			new Promise((done) => {
				resolve = done;
			}),
		);
		await openMenu("duplicate");
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		await waitFor(() => expect(mocks.create).toHaveBeenCalledTimes(1));
		expect(screen.getByTestId("action-details-submit")).toBeDisabled();
		expect(screen.getByTestId("action-details-cancel")).toBeDisabled();
		await fireEvent.click(screen.getByTestId("action-details-submit"));
		resolve({ id: 99 });
		await waitFor(() => expect(mocks.navigate).toHaveBeenCalled());
		expect(mocks.create).toHaveBeenCalledTimes(1);
	});

	it("does not expose metadata controls without action management permission", async () => {
		mocks.canManage = false;
		render(ActionsSettings, { workspaceId: 4 });
		await waitFor(() => expect(mocks.getAll).toHaveBeenCalled());
		expect(screen.queryByTestId("action-more-9")).not.toBeInTheDocument();
		expect(
			screen.queryByTestId("action-details-modal"),
		).not.toBeInTheDocument();
	});
});
