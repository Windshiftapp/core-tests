import { beforeEach, describe, expect, test, vi } from "vitest";

vi.mock('../../api/channels.js', () => ({
  channels: {
  			getAll: vi.fn(),
  			update: vi.fn(),
  			updateConfig: vi.fn(),
  			toggle: vi.fn(),
  		},
}));

import { channels } from '../../api/channels.js';
import { BACKGROUND_READ } from '../../api/readScheduler.js';
import { loadPortalConnectedMailboxes, parseChannelConfig, portalChannelFormData, prepareFormChannelForWorkspace, saveChannelSettings, tryParseChannelConfig } from "./channelAdmin.js";

beforeEach(() => {
	vi.clearAllMocks();
});

describe("parseChannelConfig", () => {
	test("uses an empty object for absent or blank config", () => {
		expect(parseChannelConfig(null)).toEqual({});
		expect(parseChannelConfig(undefined)).toEqual({});
		expect(parseChannelConfig("")).toEqual({});
		expect(parseChannelConfig("   ")).toEqual({});
	});

	test("accepts object config in either wire representation", () => {
		const config = { portal_slug: "support" };
		expect(parseChannelConfig(config)).toBe(config);
		expect(parseChannelConfig(JSON.stringify(config))).toEqual(config);
	});

	test.each([false, 0, [], "[1]", "null", "false"])(
		"rejects non-object config: %j",
		(config) => {
			expect(() => parseChannelConfig(config)).toThrow("Channel configuration");
		},
	);

	test("rejects malformed JSON", () => {
		expect(() => parseChannelConfig("{")).toThrow(
			"Channel configuration is invalid JSON",
		);
	});
});

describe("tryParseChannelConfig", () => {
	test("returns the parsed object or null instead of throwing", () => {
		expect(tryParseChannelConfig('{"portal_slug":"support"}')).toEqual({ portal_slug: "support" });
		expect(tryParseChannelConfig(null)).toEqual({});
		expect(tryParseChannelConfig("{")).toBeNull();
		expect(tryParseChannelConfig("[1]")).toBeNull();
	});
});

describe("portalChannelFormData", () => {
	test("maps stored portal config to editable fields", () => {
		const form = portalChannelFormData(
			{
				portal_slug: "support",
				portal_workspace_ids: [3],
				portal_title: "Support",
				portal_registration_mode: "manual",
				portal_presentation: "compact",
				portal_status_display: "category",
				portal_modules: null,
				portal_navigation: ["requests"],
				portal_default_module: "requests",
				portal_allowed_domains: ["a.example.com", "b.example.com"],
			},
			{ status: "enabled" },
		);

		expect(form).toEqual({
			slug: "support",
			workspace_ids: [3],
			enabled: true,
			title: "Support",
			description: "",
			registration_mode: "manual",
			presentation: "compact",
			status_display: "category",
			navigation: ["requests"],
			default_module: "requests",
			allowed_domains: "a.example.com, b.example.com",
		});
	});

	test("defaults missing fields and treats a non-enabled channel as disabled", () => {
		const form = portalChannelFormData({}, { status: "disabled" });
		expect(form).toEqual({
			slug: "",
			workspace_ids: [],
			enabled: false,
			title: "",
			description: "",
			registration_mode: "open",
			presentation: "classic",
			status_display: "status",
			navigation: [],
			default_module: "",
			allowed_domains: "",
		});
	});
});

describe("saveChannelSettings", () => {
	test("leaves channel status unchanged when the settings form has no enable control", async () => {
		await saveChannelSettings({
			channel: { id: 7, type: "form", direction: "inbound", status: "enabled" },
			channelFormData: { name: "Feedback", description: "", category_id: null },
			configRef: null,
		});

		expect(channels.update).toHaveBeenCalledOnce();
		expect(channels.toggle).not.toHaveBeenCalled();
	});
});

describe("loadPortalConnectedMailboxes", () => {
	test("includes mailboxes whose intake targets the portal in one background read", async () => {
		channels.getAll.mockResolvedValue([
			{ id: 1, name: "Support", intakes: [{ portal_channel_id: 9, workspace_id: 2 }] },
			{ id: 2, name: "Sales", intakes: [{ portal_channel_id: null, workspace_id: 9 }] },
		]);

		const linked = await loadPortalConnectedMailboxes(9);

		expect(linked.map((channel) => channel.id)).toEqual([1]);
		expect(channels.getAll).toHaveBeenCalledTimes(1);
		expect(channels.getAll).toHaveBeenCalledWith(
			expect.objectContaining({ include_intakes: true }),
			BACKGROUND_READ,
		);
	});

	test("treats a mailbox with no intakes as unlinked", async () => {
		channels.getAll.mockResolvedValue([
			{ id: 1, name: "Legacy", config: '{"email_connected_portal_id":9}', intakes: [] },
		]);

		const linked = await loadPortalConnectedMailboxes(9);

		expect(linked).toEqual([]);
	});

	test("propagates a failed lookup instead of reporting no mailboxes", async () => {
		channels.getAll.mockRejectedValue(new Error("forbidden"));

		await expect(loadPortalConnectedMailboxes(9)).rejects.toThrow("forbidden");
	});
});

describe("prepareFormChannelForWorkspace", () => {
	test("adds the form workspace and enables the channel before form creation", async () => {
		channels.updateConfig.mockResolvedValue({ success: true });
		channels.toggle.mockResolvedValue({ status: "enabled" });

		const result = await prepareFormChannelForWorkspace({
			channel: { id: 7, status: "disabled" },
			workspaceIds: [],
			workspaceId: 42,
		});

		expect(channels.updateConfig).toHaveBeenCalledWith(7, {
			form_workspace_ids: [42],
		});
		expect(channels.toggle).toHaveBeenCalledWith(7);
		expect(result).toEqual({ workspaceIds: [42], status: "enabled" });
	});

	test("preserves an enabled channel that already serves the workspace", async () => {
		const workspaceIds = [42];

		const result = await prepareFormChannelForWorkspace({
			channel: { id: 7, status: "enabled" },
			workspaceIds,
			workspaceId: 42,
		});

		expect(channels.updateConfig).not.toHaveBeenCalled();
		expect(channels.toggle).not.toHaveBeenCalled();
		expect(result).toEqual({ workspaceIds, status: "enabled" });
	});
});
