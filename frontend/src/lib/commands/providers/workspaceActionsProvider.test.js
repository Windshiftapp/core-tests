import { beforeEach, describe, expect, test, vi } from "vitest";

const permissionState = vi.hoisted(() => ({
	admin: false,
	view: false,
	manage: false,
	execute: false,
}));

vi.mock("../../stores/workspacePermissions.svelte.js", () => ({
	workspacePermissions: {
		canAdminWorkspace: vi.fn(() => permissionState.admin),
		canViewTests: vi.fn(() => permissionState.view),
		canManageTests: vi.fn(() => permissionState.manage),
		canExecuteTests: vi.fn(() => permissionState.execute),
	},
}));

import { workspaceActionsProvider } from "./workspaceActionsProvider.js";

function commandIds() {
	return workspaceActionsProvider({
		t: (key) => key,
		workspaceId: 7,
		workspace: { name: "Platform" },
		collectionId: null,
		modules: { test_management_enabled: false },
	}).map((command) => command.id);
}

// Board configuration saves are gated server-side on workspace.admin for the
// workspace scope (WI-1361); the palette must not offer the entry point to
// users who cannot save.
describe("workspaceActionsProvider configure-board visibility", () => {
	beforeEach(() => {
		permissionState.admin = false;
		permissionState.view = false;
		permissionState.manage = false;
		permissionState.execute = false;
	});

	test("hides workspace-configure-board from non-admins", () => {
		expect(commandIds()).not.toContain("workspace-configure-board");
	});

	test("hides collection-configure-board from non-admins", () => {
		const ids = workspaceActionsProvider({
			t: (key) => key,
			workspaceId: 7,
			workspace: { name: "Platform" },
			collectionId: "3",
			modules: { test_management_enabled: false },
		}).map((command) => command.id);

		expect(ids).not.toContain("collection-configure-board");
	});

	test("shows workspace-configure-board to workspace admins", () => {
		permissionState.admin = true;

		expect(commandIds()).toContain("workspace-configure-board");
	});

	test("an admin cannot configure a collection while ownership is unknown", () => {
		permissionState.admin = true;

		const ids = workspaceActionsProvider({
			t: (key) => key,
			workspaceId: 7,
			workspace: { name: "Platform" },
			collectionId: "3",
			modules: { test_management_enabled: false },
		}).map((command) => command.id);

		expect(ids).not.toContain("collection-configure-board");
		expect(ids).not.toContain("workspace-configure-board");
	});
});

describe("test creation permission contracts", () => {
	test.each([
		[true, false, false, true, []],
		[true, true, false, true, ["create-test-case", "create-test-plan"]],
		[true, false, true, true, ["create-test-run"]],
		[
			true,
			true,
			true,
			true,
			["create-test-case", "create-test-plan", "create-test-run"],
		],
		[true, true, true, false, []],
		[false, false, false, true, []],
	])(
		"view=%s manage=%s execute=%s module=%s",
		(view, manage, execute, enabled, expected) => {
			Object.assign(permissionState, { admin: false, view, manage, execute });
			const commands = workspaceActionsProvider({
				t: (key) => key,
				workspaceId: 7,
				workspace: {},
				modules: { test_management_enabled: enabled },
			});
			expect(commands.map((c) => c.id)).toEqual(expected);
		},
	);
});
