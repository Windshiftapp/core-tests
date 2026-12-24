import { tick } from "svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
	activateVirtualAudience,
	clearVirtualAnchors,
	recalledVirtualAnchor,
	rememberVirtualAnchor,
} from "./scrollRestoration";
import { virtualEnvironment } from "./virtualEnvironment.js";
import { VirtualRowsController } from "./virtualRowsController";

const rows = Array.from({ length: 1000 }, (_, index) => ({
	key: String(index),
	value: index,
	estimatedSize: 48,
}));
let environment: ReturnType<typeof virtualEnvironment>;
let controller: VirtualRowsController<number>;
beforeEach(() => {
	clearVirtualAnchors();
	environment = virtualEnvironment();
	controller = new VirtualRowsController({ onChange: vi.fn() });
	controller.connect(environment.root, environment.root);
	controller.configure({ rows, identity: "first", fixedSize: 48 });
});
afterEach(() => {
	controller.destroy();
	environment.destroy();
	clearVirtualAnchors();
});

describe("virtual row anchor contracts", () => {
	it("measures nonvirtual anchors only in the canonical pane regardless of attachment order", async () => {
		controller.configure({
			rows: rows.slice(0, 2),
			identity: "paired",
			fixedSize: 48,
		});
		const timelineRow = document.createElement("div");
		const treeRow = document.createElement("div");
		environment.root.append(timelineRow);
		document.body.append(treeRow);
		const geometry = (top: number) => ({
			top,
			bottom: top + 48,
			height: 48,
			width: 100,
			left: 0,
			right: 100,
			x: 0,
			y: top,
			toJSON() {},
		});
		timelineRow.getBoundingClientRect = () => geometry(-8);
		treeRow.getBoundingClientRect = () => geometry(300);
		timelineRow.scrollIntoView = vi.fn();
		treeRow.scrollIntoView = vi.fn();
		const right = controller.attach(timelineRow, "0", 0, "timeline");
		const left = controller.attach(treeRow, "0", 0, "tree");
		try {
			expect(controller.captureAnchor()).toEqual({
				key: "0",
				index: 0,
				offset: 8,
			});
			controller.restoreAnchor({ key: "0", index: 0, offset: 8 });
			expect(environment.root.scrollTop).toBe(0);
			left.destroy();
			expect(await controller.scrollToKey("0")).toBe("scrolled");
			expect(timelineRow.scrollIntoView).toHaveBeenCalled();
			expect(treeRow.scrollIntoView).not.toHaveBeenCalled();
		} finally {
			right.destroy();
			treeRow.remove();
		}
	});

	it("preserves the occurrence and fractional offset through prepend and reorder", () => {
		environment.scrollTo(24000.5);
		expect(controller.captureAnchor()).toEqual({
			key: "500",
			index: 500,
			offset: 0.5,
		});
		const prepended = [{ key: "new", value: -1, estimatedSize: 48 }, ...rows];
		controller.configure({ rows: prepended, identity: "first", fixedSize: 48 });
		expect(environment.root.scrollTop).toBe(24048.5);
		const reordered = [
			prepended[501],
			...prepended.slice(0, 501),
			...prepended.slice(502),
		];
		controller.configure({ rows: reordered, identity: "first", fixedSize: 48 });
		expect(controller.captureAnchor()).toEqual({
			key: "500",
			index: 0,
			offset: 0.5,
		});
	});

	it("falls forward to a surviving successor when the anchor is deleted", () => {
		environment.scrollTo(24000);
		controller.configure({
			rows: rows.filter((row) => row.key !== "500"),
			identity: "first",
			fixedSize: 48,
		});
		expect(controller.captureAnchor()).toEqual({
			key: "501",
			index: 500,
			offset: 0,
		});
	});

	it("resets a new query and restores a previous query without sharing its pins", () => {
		environment.scrollTo(24000);
		const release = controller.acquirePin("0", "edit");
		controller.configure({ rows, identity: "second", fixedSize: 48 });
		expect(environment.root.scrollTop).toBe(0);
		expect(controller.pinnedKeys).toEqual([]);
		release();
		controller.configure({ rows, identity: "first", fixedSize: 48 });
		expect(environment.root.scrollTop).toBe(24000);
	});

	it("restores an anchor after a layout-only invalidation", async () => {
		environment.scrollTo(24000.5);
		const restore = vi.spyOn(controller, "restoreAnchor");
		controller.configure({
			rows,
			identity: "first",
			fixedSize: 48,
			layout: "new-columns",
		});
		await tick();
		expect(restore).toHaveBeenCalledWith({
			key: "500",
			index: 500,
			offset: 0.5,
		});
	});

	it("keeps reference-counted pins sparse and releases them idempotently", () => {
		environment.scrollTo(24000);
		const first = controller.acquirePin("0", "edit");
		const second = controller.acquirePin("0", "menu");
		expect(
			controller.tokens.filter((token) => token.kind === "row"),
		).toHaveLength(27);
		first();
		first();
		expect(controller.pinnedKeys).toEqual(["0"]);
		second();
		expect(controller.pinnedKeys).toEqual([]);
	});

	it("cancels pending imperative scrolling on explicit cancellation", async () => {
		const pending = controller.scrollToKey("800");
		controller.cancelScroll();
		expect(await pending).toBe("cancelled");
		expect(controller.pinnedKeys).toEqual([]);
	});
});

describe("audience-scoped bounded anchor storage", () => {
	it("does not let an old controller repopulate anchors after an account switch", () => {
		environment.scrollTo(24000);
		activateVirtualAudience("different-user");
		controller.destroy();
		expect(recalledVirtualAnchor("first")).toBeUndefined();
	});

	it("evicts the least recently used identity at twenty entries", () => {
		for (let index = 0; index < 20; index++)
			rememberVirtualAnchor(String(index), {
				key: "row",
				offset: index,
				index,
			});
		recalledVirtualAnchor("0");
		rememberVirtualAnchor("20", { key: "row", offset: 20, index: 20 });
		expect(recalledVirtualAnchor("1")).toBeUndefined();
		expect(recalledVirtualAnchor("0")?.offset).toBe(0);
	});

	it("never restores a prior account anchor", () => {
		activateVirtualAudience("user:1");
		rememberVirtualAnchor("same-query", {
			key: "private",
			offset: 3,
			index: 2,
		});
		activateVirtualAudience("user:2");
		expect(recalledVirtualAnchor("same-query")).toBeUndefined();
	});
});
