import {
	cleanup,
	fireEvent,
	render,
	screen,
	waitFor,
} from "@testing-library/svelte";
import { tick } from "svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearVirtualAnchors } from "../virtualization/scrollRestoration";
import { virtualEnvironment } from "../virtualization/virtualEnvironment.js";
import PairedVirtualRowsHarness from "./PairedVirtualRowsHarness.svelte";
import RetainedEditorHarness from "./RetainedEditorHarness.svelte";
import VirtualRowsHarness from "./VirtualRowsHarness.svelte";

const items = Array.from({ length: 1000 }, (_, index) => ({
	key: String(index),
	label: `Record ${index}`,
}));
let environment: ReturnType<typeof virtualEnvironment>;
beforeEach(() => {
	clearVirtualAnchors();
	environment = virtualEnvironment();
});
afterEach(() => {
	cleanup();
	environment.destroy();
});

function mount(props = {}) {
	return render(VirtualRowsHarness, {
		props: { items, ...props },
		context: environment.context,
	});
}

describe("VirtualRows rendered contracts", () => {
	it("stops attachment updates when its node is removed while the keyed row survives", async () => {
		const initial = items.slice(0, 2);
		const view = mount({ items: initial });
		const oldNode = await screen.findByTestId("row-0");
		expect(oldNode.dataset.index).toBe("0");
		await view.rerender({ items: initial, showRows: false });
		expect(oldNode).not.toBeInTheDocument();
		await view.rerender({ items: [...initial].reverse(), showRows: false });
		expect(oldNode.dataset.index).toBe("0");
		await view.rerender({ items: [...initial].reverse(), showRows: true });
		expect(screen.getByTestId("row-0")).not.toBe(oldNode);
		expect(screen.getByTestId("row-0").dataset.index).toBe("1");
	});

	it("renders malformed occurrence keys without blanking the view or warning repeatedly", async () => {
		const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
		try {
			const malformed = [
				{ key: "same", label: "First occurrence" },
				{ key: "same", label: "Second occurrence" },
				{ key: "", label: "Missing key" },
				{ key: "fallback:2", label: "Real fallback-looking key" },
			];
			const view = mount({ items: malformed });
			await screen.findByText("Missing key");
			expect(screen.getByText("First occurrence")).toBeInTheDocument();
			expect(screen.getByText("Second occurrence")).toBeInTheDocument();
			expect(
				new Set(
					[...view.container.querySelectorAll("[data-virtual-key]")].map(
						(node) => node.getAttribute("data-virtual-key"),
					),
				).size,
			).toBe(4);
			await view.rerender({ items: malformed.map((item) => ({ ...item })) });
			expect(warn).toHaveBeenCalledTimes(1);
		} finally {
			warn.mockRestore();
		}
	});

	it("retains an offscreen draft and failed save until editing is cancelled", async () => {
		const view = render(RetainedEditorHarness, {
			props: {
				items,
				oncommit: async () => {
					throw new Error("Save rejected");
				},
			},
			context: environment.context,
		});
		await fireEvent.click(await screen.findByTestId("edit-0"));
		const input = screen.getByTestId("draft-0");
		await fireEvent.input(input, { target: { value: "Uncommitted draft" } });
		environment.scrollTo(24000);
		await screen.findByTestId("row-500");
		expect(screen.getByTestId("draft-0")).toBe(input);
		expect(input).toHaveValue("Uncommitted draft");
		await fireEvent.keyDown(input, { key: "Enter" });
		await screen.findByTestId("error-0");
		expect(screen.getByTestId("error-0")).toHaveTextContent("Save rejected");
		await view.rerender({
			items: items.map((item) => ({ ...item })),
			oncommit: async () => {},
		});
		expect(screen.getByTestId("draft-0")).toBe(input);
		expect(input).toHaveValue("Uncommitted draft");
		await fireEvent.keyDown(input, { key: "Escape" });
		await waitFor(() =>
			expect(screen.queryByTestId("row-0")).not.toBeInTheDocument(),
		);
	});

	it("virtualizes at 101 rows but not at 100", async () => {
		const view = mount({ items: items.slice(0, 100) });
		await screen.findByTestId("row-99");
		await view.rerender({ items: items.slice(0, 101) });
		await waitFor(() =>
			expect(screen.queryByTestId("row-99")).not.toBeInTheDocument(),
		);
		expect(screen.queryAllByTestId(/^row-/).length).toBeLessThanOrEqual(28);
	});

	it("bounds ten thousand rows and repeated mount/unmount observations", async () => {
		const many = Array.from({ length: 10000 }, (_, index) => ({
			key: String(index),
			label: `Record ${index}`,
		}));
		for (let cycle = 0; cycle < 10; cycle++) {
			const view = mount({ items: many });
			await screen.findByTestId("row-0");
			environment.scrollTo(24000);
			await screen.findByTestId("row-500");
			expect(screen.queryAllByTestId(/^row-/).length).toBeLessThanOrEqual(28);
			view.unmount();
			expect(environment.observedNodes).toBe(0);
			environment.root.scrollTop = 0;
			clearVirtualAnchors();
		}
	});

	it("falls back to loaded rows without ResizeObserver", async () => {
		const loaded = items.slice(0, 101);
		const observer = globalThis.ResizeObserver;
		globalThis.ResizeObserver = undefined;
		try {
			mount({ items: loaded });
			await screen.findByTestId("row-100");
			expect(screen.getAllByTestId(/^row-/).map((row) => row.textContent)).toEqual(
				loaded.map((item) => item.label),
			);
		} finally {
			globalThis.ResizeObserver = observer;
		}
	});

	it("renders loaded rows for print and releases them on cancel", async () => {
		const loaded = items.slice(0, 200);
		mount({ items: loaded });
		await screen.findByTestId("row-0");
		environment.scrollTo(4800);
		await screen.findByTestId("row-100");
		expect(screen.queryByTestId("row-199")).not.toBeInTheDocument();

		window.dispatchEvent(new Event("beforeprint"));
		await tick();
		expect(
			screen.getAllByTestId(/^row-/).map((row) => row.textContent),
		).toEqual(loaded.map((item) => item.label));

		window.dispatchEvent(new Event("afterprint"));
		await tick();
		expect(screen.queryAllByTestId(/^row-/).length).toBeLessThanOrEqual(28);
		expect(environment.root.scrollTop).toBe(4800);
		expect(screen.getByTestId("row-100")).toBeInTheDocument();
	});

	it("updates both paired panes without feeding its own render revision back into configuration", async () => {
		const initial = [{ id: 1, workspace_id: 1, title: "Before" }];
		const view = render(PairedVirtualRowsHarness, {
			items: initial,
			root: environment.root,
		});
		const button = await screen.findByTestId("left-1");
		button.focus();
		await fireEvent.focusIn(button);
		await view.rerender({
			items: [{ ...initial[0], title: "After" }],
			root: environment.root,
		});
		expect(screen.getByTestId("left-1")).toHaveTextContent("After");
		expect(screen.getByTestId("right-1")).toHaveTextContent("After");
	});

	it("renders a bounded window with its exact logical contents after scrolling", async () => {
		mount();
		await screen.findByTestId("row-0");
		expect(screen.queryAllByTestId(/^row-/).length).toBeLessThanOrEqual(28);
		environment.scrollTo(24000);
		await screen.findByTestId("row-500");
		expect(screen.queryByTestId("row-0")).not.toBeInTheDocument();
		expect(screen.getByTestId("row-500")).toHaveTextContent("Record 500");
		expect(screen.queryAllByTestId(/^row-/).length).toBeLessThanOrEqual(28);
	});

	it("pins a focused distant row without mounting the intervening rows", async () => {
		mount();
		const button = await screen.findByTestId("focus-0");
		button.focus();
		await fireEvent.focusIn(button);
		environment.scrollTo(24000);
		await screen.findByTestId("row-500");
		expect(screen.getByTestId("focus-0")).toBe(button);
		expect(button).toHaveFocus();
		expect(screen.queryAllByTestId(/^row-/).length).toBeLessThanOrEqual(29);
		const next = screen.getByTestId("focus-500");
		next.focus();
		await fireEvent.focusOut(button);
		await waitFor(() =>
			expect(screen.queryByTestId("row-0")).not.toBeInTheDocument(),
		);
	});

	it("tabs to an unmounted logical neighbor instead of skipping the gap", async () => {
		mount();
		const last = await screen.findByTestId("focus-17");
		last.focus();
		await fireEvent.keyDown(last, { key: "Tab" });
		await waitFor(() => expect(screen.getByTestId("focus-18")).toHaveFocus());
		await fireEvent.keyDown(screen.getByTestId("focus-18"), {
			key: "Tab",
			shiftKey: true,
		});
		await waitFor(() => expect(screen.getByTestId("focus-17")).toHaveFocus());
	});

	it("keeps semantic native table rows and aria-hidden spacer rows", async () => {
		const { container } = mount({ table: true });
		await screen.findByTestId("row-0");
		const body = container.querySelector("tbody");
		if (!body) throw new Error("Expected a native table body");
		expect([...body.children].every((node) => node.tagName === "TR")).toBe(
			true,
		);
		expect(
			container.querySelector('tr[aria-hidden="true"] td'),
		).toHaveAttribute("colspan", "1");
		expect(container.querySelector('tr[aria-hidden="true"] button')).toBeNull();
	});

	it("renders all loaded rows when explicitly disabled without extra data requests", async () => {
		const loaded = items.slice(0, 101);
		mount({ items: loaded, enabled: false });
		await screen.findByTestId("row-100");
		expect(screen.getAllByTestId(/^row-/).map((row) => row.textContent)).toEqual(
			loaded.map((item) => item.label),
		);
	});

	it("renders a small collection normally", async () => {
		mount({ items: items.slice(0, 100) });
		await screen.findByTestId("row-99");
		expect(screen.getAllByTestId(/^row-/)).toHaveLength(100);
	});

	it("releases observations after unmount", async () => {
		const view = mount();
		await screen.findByTestId("row-0");
		expect(environment.observedNodes).toBeGreaterThan(0);
		view.unmount();
		expect(environment.observedNodes).toBe(0);
	});
});
