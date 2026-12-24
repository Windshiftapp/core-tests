import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { beforeEach, describe, expect, test, vi } from "vitest";

vi.mock("../../stores/i18n.svelte.js", () => ({
	t: (key, fallback) => fallback || key,
}));

vi.mock("../../api/misc.js", () => ({
	attachments: {
		upload: vi.fn(),
	},
}));

import { attachments } from "../../api/misc.js";
import { attachmentStatus } from "../../stores/attachmentStatus.svelte.js";
import ChannelFormConfig from "./ChannelFormConfig.svelte";

function formData(overrides = {}) {
	return {
		slug: "feedback",
		workspace_ids: [],
		enabled: false,
		theme: "light",
		brand_color: "#14b8a6",
		logo_url: "",
		success_message: "",
		redirect_url: "",
		...overrides,
	};
}

describe("ChannelFormConfig", () => {
	beforeEach(() => {
		vi.clearAllMocks();
		attachmentStatus.hydrate({ enabled: true, writable: true });
	});

	test("requires only a public URL and keeps activation out of settings", () => {
		const { component } = render(ChannelFormConfig, {
			props: {
				formData: formData(),
			},
		});

		expect(component.validate()).toEqual({ valid: true });
		expect(component.getConfig()).toMatchObject({
			form_slug: "feedback",
			form_workspace_ids: [],
		});
		expect(screen.queryByText("channel.enableForm")).toBeNull();
		expect(screen.queryByTestId("form-integration-tab-hosted")).toBeNull();
	});

	test("uploads a logo asset for the persisted channel", async () => {
		attachments.upload.mockResolvedValue({
			success: true,
			logo_url: "/api/portal-assets/42",
		});

		const { component } = render(ChannelFormConfig, {
			props: { channelId: 7, formData: formData() },
		});

		const fileInput = document.querySelector('input[type="file"]');
		await fireEvent.change(fileInput, {
			target: { files: [new File(["png"], "logo.png", { type: "image/png" })] },
		});

		await waitFor(() => {
			expect(attachments.upload).toHaveBeenCalledTimes(1);
		});
		const payload = attachments.upload.mock.calls[0][0];
		expect(payload.get("category")).toBe("form_logo");
		expect(payload.get("entity_id")).toBe("7");
		await waitFor(() => {
			expect(component.getConfig().form_logo_url).toBe("/api/portal-assets/42");
		});
	});

	test("clears the logo when it is removed", async () => {
		const { component } = render(ChannelFormConfig, {
			props: {
				channelId: 7,
				formData: formData({ logo_url: "/api/portal-assets/42" }),
			},
		});

		await fireEvent.click(screen.getByRole("button", { name: "Remove" }));

		expect(component.getConfig().form_logo_url).toBe("");
	});

	test("disables uploading until a channel exists", () => {
		render(ChannelFormConfig, { props: { formData: formData() } });

		expect(screen.getByRole("button", { name: "Upload Logo" })).toBeDisabled();
	});
});
