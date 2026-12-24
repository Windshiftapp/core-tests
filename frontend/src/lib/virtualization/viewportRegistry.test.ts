import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { subscribeViewport } from "./viewportRegistry";
import { virtualEnvironment } from "./virtualEnvironment.js";

let environment: ReturnType<typeof virtualEnvironment>;
beforeEach(() => {
	environment = virtualEnvironment();
});
afterEach(() => {
	environment.destroy();
	vi.restoreAllMocks();
	vi.useRealTimers();
});

it("shares one scroll listener and observer for consumers on the same root", () => {
	vi.useFakeTimers();
	const add = vi.spyOn(environment.root, "addEventListener");
	const remove = vi.spyOn(environment.root, "removeEventListener");
	const first = vi.fn();
	const second = vi.fn();
	const releaseFirst = subscribeViewport(environment.root, first);
	const releaseSecond = subscribeViewport(environment.root, second);
	expect(add.mock.calls.filter(([name]) => name === "scroll")).toHaveLength(1);
	expect(environment.observedNodes).toBe(1);
	environment.scrollTo(123.5);
	expect(first).toHaveBeenLastCalledWith({
		offset: 123.5,
		width: 1000,
		height: 480,
		scrolling: true,
	});
	expect(second).toHaveBeenLastCalledWith({
		offset: 123.5,
		width: 1000,
		height: 480,
		scrolling: true,
	});
	releaseFirst();
	expect(environment.observedNodes).toBe(1);
	releaseSecond();
	expect(environment.observedNodes).toBe(0);
	expect(remove.mock.calls.filter(([name]) => name === "scroll")).toHaveLength(
		1,
	);
	expect(vi.getTimerCount()).toBe(0);
});

it("supports a window root and unsubscribes its document observation", () => {
	const snapshot = vi.fn();
	const release = subscribeViewport(window, snapshot);
	expect(snapshot).toHaveBeenCalledWith({
		offset: window.scrollY,
		width: window.innerWidth,
		height: window.innerHeight,
		scrolling: false,
	});
	expect(environment.observedNodes).toBe(1);
	release();
	expect(environment.observedNodes).toBe(0);
});

it("supports direct subscription without ResizeObserver and removes its fallback listeners", () => {
	vi.stubGlobal("ResizeObserver", undefined);
	const add = vi.spyOn(window, "addEventListener");
	const remove = vi.spyOn(window, "removeEventListener");
	const snapshot = vi.fn();
	const release = subscribeViewport(environment.root, snapshot);
	window.dispatchEvent(new Event("resize"));
	expect(snapshot).toHaveBeenCalledTimes(2);
	release();
	release();
	expect(add.mock.calls.filter(([type]) => type === "resize")).toHaveLength(1);
	expect(remove.mock.calls.filter(([type]) => type === "resize")).toHaveLength(
		1,
	);
	expect(environment.observedNodes).toBe(0);
});
