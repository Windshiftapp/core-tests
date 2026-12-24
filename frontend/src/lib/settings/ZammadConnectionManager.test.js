import {
	cleanup,
	fireEvent,
	render,
	screen,
	waitFor,
} from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../api/integrations.js", () => ({
	zammadConnections: { getAll: vi.fn(), create: vi.fn(), update: vi.fn() },
}));
vi.mock("../api/workflows.js", () => ({ statuses: { getAll: vi.fn() } }));
vi.mock("../stores/workspaces.svelte.js", () => ({
	workspacesStore: { load: vi.fn(), searchWorkspaces: vi.fn() },
}));
vi.mock("../stores/toasts.svelte.js", () => ({
	successToast: vi.fn(),
	errorToast: vi.fn(),
	warningToast: vi.fn(),
}));

import { zammadConnections } from "../api/integrations.js";
import { statuses } from "../api/workflows.js";
import { workspacesStore } from "../stores/workspaces.svelte.js";
import ZammadConnectionManager from "./ZammadConnectionManager.svelte";

const connection = {
	id: 7,
	name: "Support",
	slug: "support",
	enabled: true,
	base_url: "https://support.example.com",
	auth_method: "api_token",
	has_api_token: true,
	default_customer: "support@example.com",
	default_group_id: 1,
	default_group_name: "Support",
	applies_to_all_workspaces: false,
	workspace_ids: [1],
};

beforeEach(() => {
	vi.resetAllMocks();
	zammadConnections.getAll.mockResolvedValue([connection]);
	zammadConnections.create.mockResolvedValue({});
	zammadConnections.update.mockResolvedValue({});
	statuses.getAll.mockResolvedValue([]);
	workspacesStore.load.mockResolvedValue([{ id: 1, key: "AL", name: "Alpha" }]);
	workspacesStore.searchWorkspaces.mockResolvedValue({
		workspaces: [{ id: 999, key: "ZE", name: "Zeta" }],
	});
});

afterEach(cleanup);

describe("Zammad workspace selection", () => {
	it("searches beyond the cached directory and saves both existing and newly selected workspaces", async () => {
		render(ZammadConnectionManager);
		await fireEvent.click(
			await screen.findByTestId("zammad-connection-edit-7"),
		);
		const input = document.getElementById("zammad-workspaces");
		await screen.findByText("AL");
		await fireEvent.click(input);
		await fireEvent.input(input, { target: { value: "Zeta" } });
		const option = await screen.findByTestId("zammad-workspace-option-999");
		expect(workspacesStore.searchWorkspaces).toHaveBeenCalledWith(
			"Zeta",
			expect.objectContaining({ page: 1, limit: 100 }),
		);
		await fireEvent.click(option);
		expect(option).toHaveAttribute("aria-selected", "true");
		await fireEvent.keyDown(input, { key: "Escape" });
		expect(option).not.toBeInTheDocument();
		expect(screen.getByText("Alpha")).toBeInTheDocument();
		expect(screen.getByText("ZE")).toBeInTheDocument();
		await fireEvent.click(screen.getByTestId("zammad-connection-submit"));
		await waitFor(() =>
			expect(zammadConnections.update).toHaveBeenCalledWith(
				7,
				expect.objectContaining({
					workspace_ids: [1, 999],
					applies_to_all_workspaces: false,
				}),
			),
		);
	});

	it("preserves restricted selections when toggling all-workspace access", async () => {
		render(ZammadConnectionManager);
		await fireEvent.click(
			await screen.findByTestId("zammad-connection-edit-7"),
		);
		await screen.findByText("AL");
		await fireEvent.click(document.getElementById("zammad-global"));
		expect(
			document.getElementById("zammad-workspaces"),
		).not.toBeInTheDocument();
		await fireEvent.click(document.getElementById("zammad-global"));
		await screen.findByText("AL");
		await fireEvent.click(screen.getByTestId("zammad-connection-submit"));
		await waitFor(() =>
			expect(zammadConnections.update).toHaveBeenCalledWith(
				7,
				expect.objectContaining({
					workspace_ids: [1],
					applies_to_all_workspaces: false,
				}),
			),
		);
	});

	it("requires a workspace for a restricted connection but allows global access without one", async () => {
		zammadConnections.getAll.mockResolvedValue([
			{ ...connection, workspace_ids: [] },
		]);
		render(ZammadConnectionManager);
		await fireEvent.click(
			await screen.findByTestId("zammad-connection-edit-7"),
		);
		expect(screen.getByTestId("zammad-connection-submit")).toBeDisabled();
		await fireEvent.click(document.getElementById("zammad-global"));
		expect(screen.getByTestId("zammad-connection-submit")).toBeEnabled();
		await fireEvent.click(screen.getByTestId("zammad-connection-submit"));
		await waitFor(() =>
			expect(zammadConnections.update).toHaveBeenCalledWith(
				7,
				expect.objectContaining({
					workspace_ids: [],
					applies_to_all_workspaces: true,
				}),
			),
		);
	});
});
