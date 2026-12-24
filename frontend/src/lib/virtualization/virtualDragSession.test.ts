import { afterEach, beforeEach, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({ monitor: vi.fn(), autoScroll: vi.fn() }));
vi.mock("@atlaskit/pragmatic-drag-and-drop/element/adapter", () => ({
	monitorForElements: mocks.monitor,
}));
vi.mock("@atlaskit/pragmatic-drag-and-drop-auto-scroll/element", () => ({
	autoScrollForElements: mocks.autoScroll,
}));

import {
	claimVirtualDrop,
	createVirtualDragSession,
	virtualDropAllowed,
} from "./virtualDragSession";
import { virtualEnvironment } from "./virtualEnvironment.js";
import { VirtualRowsController } from "./virtualRowsController";

let environment: ReturnType<typeof virtualEnvironment>;
let controller: VirtualRowsController;
let session: ReturnType<typeof createVirtualDragSession>;
let source: { element: HTMLElement; data: object };
let handlers: {
	canMonitor(args: { source: typeof source }): boolean;
	onDragStart(args: { source: typeof source }): void;
	onDrop(): void;
};
let stopMonitor: ReturnType<typeof vi.fn>;
let stopScroll: ReturnType<typeof vi.fn>;
beforeEach(() => {
	mocks.monitor.mockReset();
	mocks.autoScroll.mockReset();
	stopMonitor = vi.fn();
	stopScroll = vi.fn();
	mocks.monitor.mockReturnValue(stopMonitor);
	mocks.autoScroll.mockReturnValue(stopScroll);
	environment = virtualEnvironment();
	controller = new VirtualRowsController({ onChange: vi.fn() });
	controller.connect(environment.root, environment.root);
	controller.configure({
		rows: [{ key: "row", value: null, estimatedSize: 48 }],
		identity: "drag",
	});
	const element = document.createElement("div");
	environment.root.append(element);
	controller.attach(element, "row", 0);
	source = { element, data: { id: 1 } };
	session = createVirtualDragSession(controller, environment.root);
	handlers = mocks.monitor.mock.calls[0][0];
});
afterEach(() => {
	session.destroy();
	controller.destroy();
	environment.destroy();
});

it("allows a stable drag-data object again in a new gesture, but only one claim per gesture", () => {
	expect(handlers.canMonitor({ source })).toBe(true);
	handlers.onDragStart({ source });
	expect(claimVirtualDrop(source.data)).toBe(true);
	expect(claimVirtualDrop(source.data)).toBe(false);
	handlers.onDrop();
	expect(handlers.canMonitor({ source })).toBe(true);
	handlers.onDragStart({ source });
	expect(claimVirtualDrop(source.data)).toBe(true);
});

it("retains cancellation through drop dispatch but clears it for the next gesture", () => {
	handlers.canMonitor({ source });
	handlers.onDragStart({ source });
	environment.root.ownerDocument.dispatchEvent(
		new KeyboardEvent("keydown", { key: "Escape" }),
	);
	expect(virtualDropAllowed(source.data)).toBe(false);
	expect(claimVirtualDrop(source.data)).toBe(false);
	expect(controller.pinnedKeys).toEqual([]);
	expect(stopScroll).toHaveBeenCalledTimes(1);
	expect(document.body).not.toHaveClass("is-dragging");
	handlers.onDrop();
	handlers.canMonitor({ source });
	handlers.onDragStart({ source });
	expect(virtualDropAllowed(source.data)).toBe(true);
	expect(claimVirtualDrop(source.data)).toBe(true);
});

it("does not claim another controller node even when its row key matches", () => {
	const other = source.element.cloneNode() as HTMLElement;
	environment.root.append(other);
	expect(handlers.canMonitor({ source: { ...source, element: other } })).toBe(
		false,
	);
});

it("releases the active source and scroll/monitor resources on teardown", () => {
	handlers.canMonitor({ source });
	handlers.onDragStart({ source });
	expect(controller.pinnedKeys).toEqual(["row"]);
	session.destroy();
	expect(controller.pinnedKeys).toEqual([]);
	expect(stopScroll).toHaveBeenCalledTimes(1);
	expect(stopMonitor).toHaveBeenCalledTimes(1);
});
