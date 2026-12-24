import { vi } from "vitest";

export function virtualEnvironment({
	height = 480,
	width = 1000,
	rowHeight = 48,
} = {}) {
	const root = document.createElement("div");
	document.body.append(root);
	Object.defineProperties(root, {
		clientHeight: { configurable: true, get: () => height },
		clientWidth: { configurable: true, get: () => width },
		scrollHeight: { configurable: true, get: () => 480000 },
	});
	root.scrollTo = vi.fn(({ top }) => {
		root.scrollTop = top;
		root.dispatchEvent(new Event("scroll"));
	});
	const rect = vi
		.spyOn(HTMLElement.prototype, "getBoundingClientRect")
		.mockImplementation(function () {
			const size =
				this === root
					? height
					: this.hasAttribute("data-virtual-key")
						? rowHeight
						: 0;
			return {
				x: 0,
				y: 0,
				top: 0,
				left: 0,
				right: width,
				bottom: size,
				width,
				height: size,
				toJSON() {},
			};
		});
	const observers = new Set();
	class ResizeObserver {
		constructor(callback) {
			this.callback = callback;
			this.nodes = new Set();
			observers.add(this);
		}
		observe(node) {
			this.nodes.add(node);
			queueMicrotask(() => {
				if (!this.nodes.has(node)) return;
				const rect = node.getBoundingClientRect();
				this.callback([
					{
						target: node,
						contentRect: rect,
						borderBoxSize: [{ blockSize: rect.height, inlineSize: rect.width }],
					},
				]);
			});
		}
		unobserve(node) {
			this.nodes.delete(node);
		}
		disconnect() {
			this.nodes.clear();
			observers.delete(this);
		}
	}
	vi.stubGlobal("ResizeObserver", ResizeObserver);
	return {
		root,
		context: new Map([
			[
				"windshift:virtual-scroll-root",
				{
					get element() {
						return root;
					},
				},
			],
		]),
		scrollTo(top) {
			root.scrollTo({ top });
		},
		destroy() {
			root.remove();
			rect.mockRestore();
			vi.unstubAllGlobals();
		},
		get observedNodes() {
			return [...observers].reduce(
				(sum, observer) => sum + observer.nodes.size,
				0,
			);
		},
	};
}
