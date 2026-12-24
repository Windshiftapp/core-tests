import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";
import { tick } from "svelte";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

vi.mock("../api/misc.js", () => ({
	search: { items: vi.fn() },
	homepage: { get: vi.fn() },
}));
vi.mock("../router.js", async () => {
	const { writable } = await import("svelte/store");
	return {
		currentRoute: writable({
			path: "/workspaces/7/board",
			params: { id: "7" },
		}),
		navigate: vi.fn(),
	};
});
vi.mock("../utils/contextCommands.js", async () => {
	const { writable } = await import("svelte/store");
	return {
		contextCommands: writable([
			{ id: "board", label: "Board", url: "/workspaces/7/board" },
		]),
	};
});
vi.mock("../stores/permissions.svelte.js", async () => {
	const { writable } = await import("svelte/store");
	return { permissionStore: writable({}), isSystemAdmin: writable(false) };
});
vi.mock("../stores/workspaces.svelte.js", async () => {
	const { writable } = await import("svelte/store");
	const store = writable({
		loaded: true,
		personalWorkspace: { id: 1, is_personal: true, name: "Personal" },
		regularWorkspaces: [{ id: 7, name: "Team" }],
		truncated: false,
	});
	return {
		workspacesStore: { ...store, load: vi.fn(), searchWorkspaces: vi.fn() },
		currentWorkspace: writable({ id: 7, name: "Team" }),
	};
});
vi.mock("../stores/itemDetailStore.svelte.js", () => ({
	itemDetailStore: { item: null, workspace: null },
}));
vi.mock("../stores/moduleSettings.js", async () => {
	const { writable } = await import("svelte/store");
	return { moduleSettings: writable({}) };
});
vi.mock("../stores/workspacePermissions.svelte.js", () => ({
	workspacePermissions: {
		canAdminWorkspace: () => false,
		canEdit: () => false,
		canViewTests: () => false,
		canCreateItem: () => false,
	},
}));
vi.mock("../stores/viewSettings.svelte.js", () => ({
	viewSettingsStore: {
		enabledViewIds: () => ["board", "list"],
		enabledNavIds: () => [],
		testsVisible: () => false,
	},
}));
vi.mock("../stores/timerStore.svelte.js", () => ({
	timerStore: { activeTimer: null },
}));
vi.mock("../stores/extensions.svelte.js", () => ({
	extensions: { value: {} },
	getExtensionsForPoint: () => [],
}));
vi.mock("../stores/i18n.svelte.js", () => ({
	t: (key, params) =>
		key === "workspaceSettings.views.board"
			? "Board"
			: params?.name
				? `${key} ${params.name}`
				: key,
}));

import { homepage, search } from "../api/misc.js";
import { currentRoute, navigate } from "../router.js";
import { workspacesStore } from "../stores/workspaces.svelte.js";
import CommandPalette from "./CommandPalette.svelte";

function deferred() {
	let resolve;
	let reject;
	const promise = new Promise((res, rej) => {
		resolve = res;
		reject = rej;
	});
	return { promise, resolve, reject };
}

async function flush() {
	for (let i = 0; i < 12; i += 1) await Promise.resolve();
	await tick();
}

async function type(text) {
	await fireEvent.input(screen.getByTestId("command-palette-input"), {
		target: { value: text },
	});
	await flush();
}

const item = (id, title) => ({
	id,
	title,
	workspace_id: 7,
	workspace_key: "TEAM",
	workspace_name: "Team",
	status_name: "Open",
});
const row = (id) =>
	screen.queryByTestId(`command-palette-option-goto-item-${id}`);

beforeEach(() => {
	vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"] });
	vi.clearAllMocks();
	search.items.mockReset().mockResolvedValue([]);
	homepage.get.mockResolvedValue({ recently_viewed: [] });
	workspacesStore.update((state) => ({ ...state, truncated: false }));
	workspacesStore.searchWorkspaces
		.mockReset()
		.mockResolvedValue({ workspaces: [], total: 0 });
});

afterEach(() => {
	cleanup();
	vi.useRealTimers();
	vi.restoreAllMocks();
});

describe("desktop palette search ownership", () => {
	test.each(["2354", "7"])(
		"looks up item number %s in the active workspace",
		async (number) => {
			search.items.mockResolvedValue([
				{
					...item(91, "Delivery guarantees"),
					workspace_item_number: Number(number),
				},
			]);
			render(CommandPalette, { isOpen: true });
			await type(` ${number} `);
			await vi.advanceTimersByTimeAsync(300);
			expect(search.items).toHaveBeenCalledExactlyOnceWith(
				expect.objectContaining({ query: number, workspaceIds: [7] }),
			);
			expect(row(91)).toHaveTextContent(`TEAM-${number}: Delivery guarantees`);
			await fireEvent.click(row(91));
			expect(navigate).toHaveBeenCalledWith("/workspaces/7/items/91");
		},
	);

	test("keeps the exact ticket when newer text matches fill the first page", async () => {
		const mentions = Array.from({ length: 6 }, (_, index) => ({
			...item(index + 1, index === 0 ? "2354" : "References 2354"),
			workspace_item_number: 3000 + index,
		}));
		search.items
			.mockResolvedValueOnce(mentions)
			.mockResolvedValueOnce([
				{ ...item(91, "Delivery guarantees"), workspace_item_number: 2354 },
			]);
		render(CommandPalette, { isOpen: true });
		await type("2354");
		await vi.advanceTimersByTimeAsync(300);
		expect(row(91)).toHaveTextContent("TEAM-2354: Delivery guarantees");
		expect(row(1)).toHaveTextContent("TEAM-3000: 2354");
		await fireEvent.keyDown(screen.getByTestId("command-palette-input"), {
			key: "Enter",
		});
		expect(navigate).toHaveBeenCalledWith("/workspaces/7/items/91");
	});

	test("keeps text results when the exact key lookup fails", async () => {
		vi.spyOn(console, "error").mockImplementation(() => {});
		search.items
			.mockResolvedValueOnce(
				Array.from({ length: 6 }, (_, i) => item(i + 1, "Budget for 2026")),
			)
			.mockRejectedValueOnce(new Error("Lookup unavailable"));
		render(CommandPalette, { isOpen: true });
		await type("2026");
		await vi.advanceTimersByTimeAsync(300);
		expect(search.items).toHaveBeenLastCalledWith(
			expect.objectContaining({ ql: 'key = "TEAM-2026"', workspaceIds: [7] }),
		);
		expect(row(6)).toHaveTextContent("Budget for 2026");
	});

	test("uses the route rather than a cached workspace when the same number is searched", async () => {
		const pending = deferred();
		search.items.mockReturnValueOnce(pending.promise);
		const view = render(CommandPalette, { isOpen: true });
		try {
			await type("2354");
			await vi.advanceTimersByTimeAsync(300);
			const signal = search.items.mock.calls[0][0].signal;
			currentRoute.set({ path: "/collections/42/board", params: { id: "42" } });
			await flush();
			expect(signal.aborted).toBe(true);
			pending.resolve([item(91, "Old workspace")]);
			await vi.advanceTimersByTimeAsync(300);
			expect(row(91)).not.toBeInTheDocument();
			expect(search.items).toHaveBeenCalledTimes(2);
			expect(search.items.mock.lastCall[0].workspaceIds).toBeUndefined();
		} finally {
			view.unmount();
			currentRoute.set({ path: "/workspaces/7/board", params: { id: "7" } });
		}
	});

	test("keeps full keys global and displays only available v2 result fields", async () => {
		const match = {
			...item(91, "Delivery guarantees"),
			workspace_id: 2,
			workspace_key: "WI",
			workspace_item_number: 2354,
			workspace_name: "Windshift",
			priority_name: "Medium",
		};
		search.items.mockResolvedValue([
			match,
			{
				...match,
				id: 92,
				workspace_item_number: 23540,
				status_name: null,
				priority_name: null,
			},
		]);
		render(CommandPalette, { isOpen: true });
		await type("wi-2354");
		await vi.advanceTimersByTimeAsync(300);
		expect(search.items.mock.lastCall[0].workspaceIds).toBeUndefined();
		expect(row(91)).toHaveTextContent("Windshift • Open • Medium");
		expect(row(92)).toHaveTextContent(/Windshift$/);
	});

	test("a failed directory read waits for the next open", async () => {
		workspacesStore.update((state) => ({ ...state, loaded: false }));
		try {
			const view = render(CommandPalette, { isOpen: true });
			await flush();
			workspacesStore.update((state) => ({ ...state, loadError: true }));
			await flush();
			expect(workspacesStore.load).toHaveBeenCalledTimes(1);
			await view.rerender({ isOpen: false });
			await view.rerender({ isOpen: true });
			expect(workspacesStore.load).toHaveBeenCalledTimes(2);
		} finally {
			workspacesStore.update((state) => ({
				...state,
				loaded: true,
				loadError: false,
			}));
		}
	});

	test.each(["resolve", "reject"])(
		"ignores an older %s after a newer success",
		async (settle) => {
			vi.spyOn(console, "error").mockImplementation(() => {});
			const old = deferred();
			search.items
				.mockReturnValueOnce(old.promise)
				.mockResolvedValueOnce([item(2, "New query")]);
			render(CommandPalette, { isOpen: true });
			await type("Old query");
			await vi.advanceTimersByTimeAsync(300);
			await type("New query");
			await vi.advanceTimersByTimeAsync(300);
			expect(row(2)).toHaveTextContent("New query");
			old[settle](
				settle === "resolve"
					? [item(1, "Old query")]
					: new Error("old failure"),
			);
			await flush();
			expect(row(2)).toHaveTextContent("New query");
			expect(row(1)).not.toBeInTheDocument();
		},
	);

	test.each(["clear", "shorten", "close", "unmount", "recent"])(
		"cancels queued searches on %s",
		async (action) => {
			const view = render(CommandPalette, { isOpen: true });
			await flush();
			await vi.advanceTimersByTimeAsync(50);
			await type("recent");
			if (action === "clear") await type("");
			if (action === "shorten") await type("a");
			if (action === "close") await view.rerender({ isOpen: false });
			if (action === "unmount") view.unmount();
			if (action === "recent")
				await fireEvent.click(
					screen.getByTestId("command-palette-option-recently-viewed"),
				);
			await flush();
			await vi.advanceTimersByTimeAsync(300);
			expect(search.items).not.toHaveBeenCalled();
		},
	);

	test("aborts in-flight work and hides old hits as soon as the query changes", async () => {
		search.items.mockResolvedValueOnce([item(1, "Old query")]);
		render(CommandPalette, { isOpen: true });
		await type("Old query");
		await vi.advanceTimersByTimeAsync(300);
		expect(row(1)).toBeInTheDocument();
		const signal = search.items.mock.calls[0][0].signal;
		expect(signal).toBeInstanceOf(AbortSignal);
		await type("New query");
		expect(signal.aborted).toBe(true);
		expect(row(1)).not.toBeInTheDocument();
	});

	test.each(["clear", "close", "unmount", "recent"])(
		"aborts in-flight searches on %s and ignores late results",
		async (action) => {
			const pending = deferred();
			search.items.mockReturnValueOnce(pending.promise);
			const view = render(CommandPalette, { isOpen: true });
			await type("recent");
			await vi.advanceTimersByTimeAsync(300);
			const signal = search.items.mock.calls[0][0].signal;
			expect(signal).toBeInstanceOf(AbortSignal);
			if (action === "clear") await type("");
			if (action === "close") await view.rerender({ isOpen: false });
			if (action === "unmount") view.unmount();
			if (action === "recent")
				await fireEvent.click(
					screen.getByTestId("command-palette-option-recently-viewed"),
				);
			await flush();
			expect(signal.aborted).toBe(true);
			if (action === "close") await view.rerender({ isOpen: true });
			pending.resolve([item(77, "recent late result")]);
			await flush();
			expect(row(77)).not.toBeInTheDocument();
		},
	);

	test("cancels delayed focus when unmounted immediately after opening", async () => {
		const view = render(CommandPalette, { isOpen: true });
		await flush();
		const focus = vi.spyOn(
			screen.getByTestId("command-palette-input"),
			"focus",
		);
		view.unmount();
		await vi.advanceTimersByTimeAsync(50);
		expect(focus).not.toHaveBeenCalled();
	});

	test("normalizes before requesting and does not search whitespace", async () => {
		render(CommandPalette, { isOpen: true });
		await type("  ");
		await vi.advanceTimersByTimeAsync(300);
		expect(search.items).not.toHaveBeenCalled();
		await type(" UniqueNeedle ");
		await vi.advanceTimersByTimeAsync(300);
		expect(search.items).toHaveBeenCalledWith(
			expect.objectContaining({ query: "UniqueNeedle", limit: 6 }),
		);
		expect(search.items.mock.lastCall[0].workspaceIds).toBeUndefined();
	});

	test("shows and opens description-only server matches", async () => {
		search.items.mockResolvedValue([item(7, "Unrelated title")]);
		render(CommandPalette, { isOpen: true });
		await type("UniqueNeedle");
		await vi.advanceTimersByTimeAsync(300);
		expect(row(7)).toHaveTextContent("Unrelated title");
		await fireEvent.click(row(7));
		expect(navigate).toHaveBeenCalledWith("/workspaces/7/items/7");
	});

	test("merges server workspace hits by ID only for the current query", async () => {
		workspacesStore.update((state) => ({ ...state, truncated: true }));
		const old = deferred();
		workspacesStore.searchWorkspaces
			.mockReturnValueOnce(old.promise)
			.mockResolvedValueOnce({
				workspaces: [
					{ id: 500, name: "Far team" },
					{ id: 7, name: "Far team duplicate" },
				],
			});
		render(CommandPalette, { isOpen: true });
		await type("Old team");
		await vi.advanceTimersByTimeAsync(300);
		await type("Far team");
		await vi.advanceTimersByTimeAsync(300);
		expect(
			screen.getByTestId("command-palette-option-goto-workspace-500"),
		).toHaveTextContent("Far team");
		expect(
			screen.getAllByTestId("command-palette-option-goto-workspace-7"),
		).toHaveLength(1);
		old.resolve({ workspaces: [{ id: 501, name: "Old team" }] });
		await flush();
		expect(
			screen.queryByTestId("command-palette-option-goto-workspace-501"),
		).not.toBeInTheDocument();
		expect(
			screen.getByTestId("command-palette-option-goto-workspace-500"),
		).toBeInTheDocument();
	});
});

describe("desktop palette keyboard activation", () => {
	test("does not activate a result during IME confirmation", async () => {
		const onclose = vi.fn();
		render(CommandPalette, { isOpen: true, onclose });
		await type("board");
		await fireEvent.keyDown(screen.getByTestId("command-palette-input"), {
			key: "Enter",
			isComposing: true,
		});
		expect(navigate).not.toHaveBeenCalled();
		expect(onclose).not.toHaveBeenCalled();
	});

	test("leaves Enter on Advanced Search to the focused button", async () => {
		render(CommandPalette, { isOpen: true });
		await type("board");
		const button = screen.getByText("commandPalette.advancedSearch");
		button.focus();
		const event = new KeyboardEvent("keydown", {
			key: "Enter",
			bubbles: true,
			cancelable: true,
		});
		button.dispatchEvent(event);
		await flush();
		expect(event.defaultPrevented).toBe(false);
		expect(navigate).not.toHaveBeenCalled();
		await fireEvent.click(button);
		expect(navigate).toHaveBeenCalledWith("/search");
	});

	test("still activates the highlighted input result with Enter", async () => {
		render(CommandPalette, { isOpen: true });
		await type("board");
		expect(
			screen.getByTestId("command-palette-option-board"),
		).toHaveTextContent("Board");
		await fireEvent.keyDown(screen.getByTestId("command-palette-input"), {
			key: "Enter",
		});
		expect(navigate).toHaveBeenCalledWith("/workspaces/7/board");
	});
});
