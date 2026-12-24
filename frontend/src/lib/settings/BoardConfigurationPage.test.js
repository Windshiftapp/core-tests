import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
	load: vi.fn(),
	patch: vi.fn(),
	remove: vi.fn(),
	update: vi.fn(),
	confirm: vi.fn(),
	navigate: vi.fn(),
	invalidate: vi.fn(),
	errorToast: vi.fn(),
}));

vi.mock("../api/collections.js", () => ({
	collections: {
		patchBoardConfiguration: mocks.patch,
		deleteBoardConfiguration: mocks.remove,
		updateBoardConfiguration: mocks.update,
	},
}));
vi.mock("./boardConfigurationData.js", () => ({
	loadBoardConfigurationPageData: mocks.load,
}));
vi.mock("../router.js", () => ({ navigate: mocks.navigate }));
vi.mock("../composables/useConfirm.js", () => ({ confirm: mocks.confirm }));
vi.mock("../stores/i18n.svelte.js", () => ({ t: (key) => key }));
vi.mock("../stores/toasts.svelte.js", () => ({ errorToast: mocks.errorToast }));
vi.mock("../stores/auth.svelte.js", () => ({ authStore: { currentUser: { id: 5 } } }));
vi.mock("../stores/workspacePermissions.svelte.js", () => ({
	workspacePermissions: { canAdminWorkspace: () => true, isSystemAdmin: false },
}));
vi.mock("../stores/collectionContext.svelte.js", () => ({
	collectionStore: { invalidateBoardConfiguration: mocks.invalidate },
}));
vi.mock("../stores/workspaceDataStore.svelte.js", () => ({
	workspaceDataStore: {},
}));
vi.mock("../stores/workspaceGradient.svelte.js", () => ({
	useGradientStyles: () => ({}),
	loadWorkspaceGradient: vi.fn(),
}));
vi.mock("../features/collections/CollectionViewSwitcher.svelte", () => ({
	default: () => {},
}));
vi.mock("../layout/ViewHeader.svelte", () => ({ default: () => {} }));

import BoardConfigurationPage from "./BoardConfigurationPage.svelte";

beforeEach(() => {
	vi.resetAllMocks();
	mocks.confirm.mockResolvedValue(true);
	mocks.patch.mockResolvedValue({ id: 12 });
	mocks.load.mockResolvedValue({
		collection: { id: 7, created_by: 5 },
		workspace: { id: 4, name: "Workspace" },
		statuses: [],
		customFieldDefinitions: [],
		boardConfiguration: {
			id: 12,
			columns: [],
			view_settings: {
				enabled_views: ["board", "agents"],
				completed_visibility: "none",
			},
		},
	});
});

afterEach(() => {
	document.body.innerHTML = "";
});

async function resetBoard(collectionId = null) {
	render(BoardConfigurationPage, { props: { workspaceId: 4, collectionId } });
	const reset = await screen.findByTestId("board-config-reset");
	await fireEvent.click(reset);
}

describe("Board configuration reset", () => {
	test("a workspace admin cannot reset another user's collection", async () => {
		mocks.load.mockResolvedValueOnce({
			collection: { id: 7, created_by: 9 },
			workspace: { id: 4, name: "Workspace" },
			statuses: [],
			customFieldDefinitions: [],
			boardConfiguration: { id: 12, columns: [] },
		});
		await resetBoard(7);
		expect(screen.getByTestId("board-config-reset")).toBeDisabled();
		expect(mocks.patch).not.toHaveBeenCalled();
		expect(mocks.remove).not.toHaveBeenCalled();
	});

	test.each([null, 7])(
		"resets only board settings for collection %s",
		async (collectionId) => {
			await resetBoard(collectionId);
			await waitFor(() =>
				expect(mocks.patch).toHaveBeenCalledExactlyOnceWith(
					collectionId,
					{
						columns: [],
						backlog_status_ids: [],
						list_columns: [],
						card_fields: [],
						roadmap_config: null,
						show_rightmost_column_last_50: false,
						completed_item_retention_days: null,
						view_settings: {
							completed_visibility: "all",
							backlog_group_item_type_id: collectionId == null ? 0 : null,
							completed_limit: 100,
							milestone_swimlanes: {
								global_milestone_ids: [],
								show_completed: true,
								show_open_from_completed: false,
							},
						},
					},
					4,
				),
			);
			expect(mocks.remove).not.toHaveBeenCalled();
			expect(mocks.invalidate).toHaveBeenCalledWith(4, collectionId);
			expect(mocks.navigate).toHaveBeenCalledWith(
				collectionId
					? `/workspaces/4/collections/${collectionId}/board`
					: "/workspaces/4/board",
			);
		},
	);

	test("cancel leaves the configuration unchanged", async () => {
		mocks.confirm.mockResolvedValue(false);
		await resetBoard();
		expect(mocks.patch).not.toHaveBeenCalled();
		expect(mocks.remove).not.toHaveBeenCalled();
		expect(mocks.navigate).not.toHaveBeenCalled();
	});

	test("ordinary board saves never send a navigation override", async () => {
		render(BoardConfigurationPage, { props: { workspaceId: 4 } });
		const visibility = await screen.findByTestId("board-completed-visibility");
		await fireEvent.change(visibility, { target: { value: "last_week" } });
		await fireEvent.click(screen.getByTestId("board-config-save"));
		await waitFor(() => expect(mocks.update).toHaveBeenCalledOnce());
		expect(mocks.update.mock.calls[0][2].view_settings).toEqual({
			completed_visibility: "last_week",
		});
		expect(
			screen.queryByTestId("board-config-views-tab"),
		).not.toBeInTheDocument();
	});

	test("failed reset stays on the page and reports the error", async () => {
		mocks.patch.mockRejectedValue(new Error("offline"));
		await resetBoard();
		await waitFor(() =>
			expect(mocks.errorToast).toHaveBeenCalledWith(
				"dialogs.alerts.failedToResetConfig",
			),
		);
		expect(mocks.invalidate).not.toHaveBeenCalled();
		expect(mocks.navigate).not.toHaveBeenCalled();
		expect(mocks.remove).not.toHaveBeenCalled();
	});
});

describe("Board configuration user card fields", () => {
	function loadWithCardFields(cardFields, customFieldDefinitions) {
		mocks.load.mockResolvedValue({
			workspace: { id: 4, name: "Workspace" },
			statuses: [],
			customFieldDefinitions,
			boardConfiguration: {
				id: 12,
				columns: [],
				card_fields: cardFields,
				view_settings: { completed_visibility: "all" },
			},
		});
	}

	async function openCardFieldsTab() {
		render(BoardConfigurationPage, { props: { workspaceId: 4 } });
		await fireEvent.click(
			await screen.findByTestId("board-config-card-fields-tab"),
		);
	}

	test("offers a text/avatar display choice for user-type fields", async () => {
		loadWithCardFields(
			[
				{
					field_identifier: "custom_field_5",
					field_type: "custom",
					display_order: 0,
					width: 0,
				},
			],
			[
				{ id: 5, name: "Reviewers", field_type: "multi_user" },
				{ id: 6, name: "Notes", field_type: "text" },
			],
		);
		await openCardFieldsTab();

		const select = await screen.findByTestId(
			"board-card-field-display-custom_field_5",
		);
		expect(select).toHaveValue("text");
		expect(
			[...select.options].map((option) => option.textContent.trim()),
		).toEqual([
			"settings.boardConfig.cardFieldDisplayText",
			"settings.boardConfig.cardFieldDisplayAvatars",
		]);
	});

	test("does not offer the display choice for non-user fields", async () => {
		loadWithCardFields(
			[
				{
					field_identifier: "custom_field_6",
					field_type: "custom",
					display_order: 0,
					width: 0,
				},
			],
			[{ id: 6, name: "Notes", field_type: "text" }],
		);
		await openCardFieldsTab();

		expect(
			screen.queryByTestId("board-card-field-display-custom_field_6"),
		).not.toBeInTheDocument();
	});

	test("persists the avatar display mode with card fields", async () => {
		loadWithCardFields(
			[
				{
					field_identifier: "custom_field_5",
					field_type: "custom",
					display_order: 0,
					width: 0,
				},
			],
			[{ id: 5, name: "Reviewers", field_type: "multi_user" }],
		);
		await openCardFieldsTab();

		const select = await screen.findByTestId(
			"board-card-field-display-custom_field_5",
		);
		await fireEvent.change(select, { target: { value: "avatar" } });
		await fireEvent.click(screen.getByTestId("board-config-save"));

		await waitFor(() => expect(mocks.update).toHaveBeenCalledOnce());
		expect(mocks.update.mock.calls[0][2].card_fields).toEqual([
			{
				field_identifier: "custom_field_5",
				field_type: "custom",
				display_order: 0,
				width: 0,
				display_mode: "avatar",
			},
		]);
	});
});
