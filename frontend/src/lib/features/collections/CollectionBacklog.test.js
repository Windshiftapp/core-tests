import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { userPreferencesMock } = vi.hoisted(() => ({
	userPreferencesMock: { get: vi.fn(), update: vi.fn() },
}));

const { store, workspaceData, defaultBacklogItems } = vi.hoisted(() => ({
	defaultBacklogItems: [
		{ id: 1, title: "First item" },
		{ id: 2, title: "Second item" },
	],
	store: {
		backlogItems: [
			{ id: 1, title: "First item" },
			{ id: 2, title: "Second item" },
		],
		backlogPagination: { total_items: 293 },
		collectionTotal: 1299,
		backlogHasMore: true,
		loading: false,
		subFilterQL: "",
		effectiveSubFilterQL: "",
		loadBacklog: vi.fn(),
		setBacklogIterationScope: vi.fn(),
		getBoardConfiguration: vi.fn().mockResolvedValue(null),
		get backlogTotal() {
			return this.backlogPagination?.total_items ?? this.backlogItems.length;
		},
		get backlogRemaining() {
			return Math.max(0, (this.backlogPagination?.total_items ?? 0) - this.backlogItems.length);
		},
		loadMoreBacklog: vi.fn(),
		insertCreatedItem: vi.fn(),
	},
	workspaceData: {
		workspace: { id: 1, name: "Workspace" },
		itemTypes: [],
		statuses: [],
		statusCategories: [],
		screenConfigs: {},
		initialize: vi.fn(),
		initializeGlobal: vi.fn(),
		screenConfigFor: vi.fn().mockResolvedValue(null),
	},
}));

vi.mock("../../stores/collectionContext.js", () => ({
	collectionStore: store,
	scheduleCollectionReconciliation: vi.fn(),
	reloadCollection: vi.fn(),
}));
vi.mock('../../stores/backlogStore.svelte.js', () => ({
  backlogStore: { setCount: vi.fn() },
}))
vi.mock("../../api/users.js", () => ({
  userPreferences: userPreferencesMock,
}));

vi.mock('../../stores/workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: workspaceData,
}));
vi.mock('../../api/configuration.js', () => ({
  screens: { getAllWithFields: vi.fn().mockResolvedValue([]) },
}))

vi.mock('../../api/planning.js', () => ({
  iterations: { getAll: vi.fn().mockResolvedValue([]) },
  milestoneCategories: { getAll: vi.fn().mockResolvedValue([]) },
}));
vi.mock("../../stores/workspaceGradient.svelte.js", () => ({
	useGradientStyles: () => ({}),
	loadWorkspaceGradient: vi.fn(),
}));
vi.mock("../../stores/i18n.svelte.js", () => ({
  i18n: { locale: 'en', getLocale: () => 'en' },
	t: (key, params = {}) =>
		({
			"layout.items": "items",
			"collections.itemsShown": `${params.count} shown`,
			"collections.showingItemsFromBacklog": `Showing ${params.count} items from backlog`,
			"common.loadMore": "Load more",
			"common.remaining": "remaining",
		})[key] ?? key,
}));
vi.mock(
	"./BacklogIterationSection.svelte",
	() => import("./BacklogIterationSectionStub.svelte"),
);
vi.mock("./SubFilterBar.svelte", () => import("./EmptyBacklogChild.svelte"));
vi.mock(
	"./CollectionViewSwitcher.svelte",
	() => import("./EmptyBacklogChild.svelte"),
);
vi.mock(
	"../../pickers/ItemPicker.svelte",
	() => import("./EmptyBacklogChild.svelte"),
);
vi.mock(
	"../items/ItemDetail.svelte",
	() => import("./EmptyBacklogChild.svelte"),
);
vi.mock(
	"../../dialogs/CompleteIterationDialog.svelte",
	() => import("./EmptyBacklogChild.svelte"),
);

import CollectionBacklog from "./CollectionBacklog.svelte";
import { scheduleCollectionReconciliation } from "../../stores/collectionContext.js";
import { screens } from '../../api/configuration.js';
import { iterations } from '../../api/planning.js';
import { collectionPreferences } from '../../stores/collectionPreferences.svelte.js';

async function toggleCompleted() {
	await fireEvent.click(await screen.findByTestId("backlog-configure-iterations"));
	await fireEvent.click(screen.getByTestId("backlog-show-completed-iterations-input"));
	await fireEvent.click(screen.getByTestId("backlog-iterations-save"));
}

beforeEach(() => {
	const storage = new Map();
	vi.stubGlobal("localStorage", {
		getItem: key => storage.get(key) ?? null,
		setItem: (key, value) => storage.set(key, value),
	});
	userPreferencesMock.get.mockResolvedValue({ view_state: {}, saved_filters: {} });
	userPreferencesMock.update.mockResolvedValue({});
});

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
	collectionPreferences.reset();
	iterations.getAll.mockResolvedValue([]);
	store.backlogItems = [...defaultBacklogItems];
	store.backlogPagination = { total_items: 293 };
	store.backlogHasMore = true;
	workspaceData.screenConfigFor.mockClear();
});

describe("backlog creation events", () => {
	it("reconciles a created item instead of writing the array", async () => {
		scheduleCollectionReconciliation.mockClear();
		store.insertCreatedItem.mockClear();
		render(CollectionBacklog, { workspaceId: 1 });

		window.dispatchEvent(
			new CustomEvent("refresh-work-items", {
				detail: { itemId: 55, item: { id: 55, workspace_id: 1 } },
			}),
		);

		// Configured statuses decide backlog membership, so the created item is
		// routed through an authoritative reconcile rather than inserted directly.
		await vi.waitFor(() =>
			expect(scheduleCollectionReconciliation).toHaveBeenCalled(),
		);
		expect(store.insertCreatedItem).not.toHaveBeenCalled();
	});
});

describe("backlog field availability", () => {
	it("requests effective config once per distinct workspace and item type", async () => {
		store.backlogItems = [
			{ id: 1, title: "A", workspace_id: 1, item_type_id: 5 },
			{ id: 2, title: "B", workspace_id: 1, item_type_id: 5 },
			{ id: 3, title: "C", workspace_id: 1, item_type_id: 6 },
			{ id: 4, title: "D", workspace_id: 2, item_type_id: 5 },
		];
		render(CollectionBacklog, { workspaceId: 1 });

		await vi.waitFor(() =>
			expect(workspaceData.screenConfigFor).toHaveBeenCalledTimes(3),
		);
		expect(workspaceData.screenConfigFor).toHaveBeenCalledWith(1, 5);
		expect(workspaceData.screenConfigFor).toHaveBeenCalledWith(1, 6);
		expect(workspaceData.screenConfigFor).toHaveBeenCalledWith(2, 5);
		expect(screens.getAllWithFields).not.toHaveBeenCalled();
	});

	it("does not request metadata for items without a workspace", async () => {
		store.backlogItems = [{ id: 1, title: "A" }];
		render(CollectionBacklog, { workspaceId: 1 });

		await Promise.resolve();
		expect(workspaceData.screenConfigFor).not.toHaveBeenCalled();
	});
});

describe("completed iteration visibility", () => {
	const activeIteration = {
		id: 11,
		name: "Current sprint",
		status: "active",
		is_global: false,
		workspace_id: 1,
	};
	const completedIteration = {
		id: 10,
		name: "Old sprint",
		status: "completed",
		is_global: false,
		workspace_id: 1,
	};

	it("hides completed iterations by default and reveals them from the toggle", async () => {
		iterations.getAll.mockResolvedValue([activeIteration, completedIteration]);
		render(CollectionBacklog, { workspaceId: 1 });

		expect(
			await screen.findByTestId("backlog-iteration-section-11"),
		).toBeInTheDocument();
		expect(
			screen.queryByTestId("backlog-iteration-section-10"),
		).not.toBeInTheDocument();

		await toggleCompleted();

		expect(
			await screen.findByTestId("backlog-iteration-section-10"),
		).toHaveAttribute("data-iteration-status", "completed");
	});

	it("persists the show-completed-iterations preference per view", async () => {
		iterations.getAll.mockResolvedValue([activeIteration, completedIteration]);
		render(CollectionBacklog, { workspaceId: 1 });

		await toggleCompleted();

		expect(
			collectionPreferences.viewStateValue(1, null, "backlog", "show_completed_iterations"),
		).toBe(true);
	});

	it("restores the stored preference when the view mounts", async () => {
		iterations.getAll.mockResolvedValue([activeIteration, completedIteration]);
		collectionPreferences.viewState = {
			"workspace-1": { backlog: { show_completed_iterations: true } },
		};

		render(CollectionBacklog, { workspaceId: 1 });

		expect(
			await screen.findByTestId("backlog-iteration-section-10"),
		).toBeInTheDocument();
	});

	it("never puts items from a hidden iteration in Backlog while a reload is pending", async () => {
		iterations.getAll.mockResolvedValue([completedIteration]);
		store.backlogItems = [
			{ id: 1, title: "Closed", iteration_id: 10, completed_at: "2026-08-01" },
			{ id: 2, title: "Unassigned" },
		];
		render(CollectionBacklog, { workspaceId: 1 });
		expect(await screen.findByTestId("backlog-iteration-section-unassigned")).toHaveTextContent("Backlog (1)");
		expect(screen.queryByTestId("backlog-row-1")).not.toBeInTheDocument();
	});

	it("orders cross-workspace sections by iteration start date rather than item order or ID", async () => {
		store.backlogItems = [
			{ id: 1, workspace_id: 1, iteration_id: 15, iteration_status: "planned", iteration_start_date: "2027-04-01" },
			{ id: 2, workspace_id: 2, iteration_id: 21, iteration_status: "planned", iteration_start_date: "2027-02-01" },
		];
		render(CollectionBacklog, { workspaceId: null, collectionId: 7 });
		const sections = await screen.findAllByTestId(/^backlog-iteration-section-\d+$/);
		expect(sections.map(section => section.dataset.testid)).toEqual([
			"backlog-iteration-section-21", "backlog-iteration-section-15",
		]);
	});

	it("separates unfinished work from cancelled iterations even without a workspace directory", async () => {
		collectionPreferences.viewState = {
			"collection-7": { backlog: { show_open_from_completed_iterations: true } },
		};
		const cancelled = { iteration_id: 15, iteration_name: "Cancelled", iteration_status: "cancelled" };
		store.backlogItems = [
			{ ...cancelled, id: 1, title: "Carry over" },
			{ ...cancelled, id: 2, title: "Done", completed_at: "2026-08-01" },
			{ id: 3, title: "Unassigned" },
		];
		render(CollectionBacklog, { workspaceId: null, collectionId: 7 });
		expect(await screen.findByTestId("backlog-iteration-section-open-from-completed")).toHaveTextContent("(1)");
		expect(screen.getByTestId("backlog-iteration-section-unassigned")).toHaveTextContent("Backlog (1)");
		await toggleCompleted();
		expect(screen.getByTestId("backlog-iteration-section-15")).toHaveTextContent("Cancelled (1)");
		expect(screen.getByTestId("backlog-iteration-section-open-from-completed")).toHaveTextContent("(1)");
	});

	it("keeps pinned empty globals and globals with matching items, and discards cancelled edits", async () => {
		iterations.getAll.mockResolvedValue([20, 21, 22].map(id => ({
			id, name: `Global ${id}`, status: "active", is_global: true,
		})));
		collectionPreferences.viewState = { "workspace-1": { backlog: { global_iteration_ids: [20] } } };
		store.backlogItems = [{ id: 1, title: "Shared", iteration_id: 21 }];
		render(CollectionBacklog, { workspaceId: 1 });
		expect(await screen.findByTestId("backlog-iteration-section-20")).toHaveTextContent("Global 20 (0)");
		expect(screen.getByTestId("backlog-iteration-section-21")).toHaveTextContent("Global 21 (1)");
		expect(screen.queryByTestId("backlog-iteration-section-22")).not.toBeInTheDocument();
		await fireEvent.click(screen.getByTestId("backlog-configure-iterations"));
		await fireEvent.click(screen.getByTestId("backlog-show-open-from-completed-input"));
		await fireEvent.click(screen.getByTestId("backlog-iterations-cancel"));
		await fireEvent.click(screen.getByTestId("backlog-configure-iterations"));
		expect(screen.getByTestId("backlog-show-open-from-completed-input")).not.toBeChecked();
	});
});

describe("configure fields menu", () => {
	it("toggles a visible field immediately and persists it", async () => {
		render(CollectionBacklog, { workspaceId: 1 });

		await fireEvent.click(await screen.findByTestId("backlog-field-selector-trigger"));
		await fireEvent.click(await screen.findByTestId("backlog-field-priority"));

		expect(
			collectionPreferences.viewStateValue(1, null, "backlog", "visible_fields"),
		).toContain("priority");
	});
});

describe("backlog counts", () => {
	it.each([
		[293, [], "293 items · 2 shown", "291 remaining"],
		[2, [], "2 items", null],
		[293, ["unassigned"], "293 items · 0 shown", "291 remaining"],
		[null, [], "2 items", null],
	])(
		"uses backlog totals and visible rows with total %s and collapsed %j",
		async (total, collapsed, summary, remaining) => {
			store.backlogPagination = total === null ? null : { total_items: total };
			store.backlogHasMore = total > store.backlogItems.length;
			localStorage.setItem(
				"backlog-collapsed-sections-1",
				JSON.stringify(collapsed),
			);
			render(CollectionBacklog, { workspaceId: 1 });

			expect(
				await screen.findByTestId("page-header-subtitle"),
			).toHaveTextContent(`Workspace • ${summary}`);
			expect(screen.getByTestId("backlog-count-summary")).toHaveTextContent(
				summary,
			);
			if (remaining) {
				expect(
					screen.getByText(`Load more (${remaining})`),
				).toBeInTheDocument();
			} else {
				expect(screen.queryByText(/Load more/)).not.toBeInTheDocument();
			}
		},
	);
});
