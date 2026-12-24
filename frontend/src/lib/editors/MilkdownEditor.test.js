import { render, waitFor } from "@testing-library/svelte";
import { beforeEach, describe, expect, it, vi } from "vitest";

// The Milkdown builder is async: `create()` resolves after the component may
// already have unmounted. Drive it with a deferred promise and capture the
// listener callbacks so teardown behavior can be asserted.
const h = vi.hoisted(() => {
	const state = { chain: null, deferred: null };
	// Mirror the listener plugin's subscriber arrays: the component registers
	// through markdownUpdated/updated and teardown clears both arrays before the
	// view is destroyed so the debounced serializer cannot run against a
	// removed editorView context.
	const listenerManager = {
		markdownUpdatedListeners: [],
		updatedListeners: [],
		selectionUpdatedListeners: [],
		markdownUpdated(cb) {
			this.markdownUpdatedListeners.push(cb);
		},
		updated(cb) {
			this.updatedListeners.push(cb);
		},
		selectionUpdated(cb) {
			this.selectionUpdatedListeners.push(cb);
		},
		get listeners() {
			return {
				markdownUpdated: this.markdownUpdatedListeners,
				updated: this.updatedListeners,
				selectionUpdated: this.selectionUpdatedListeners,
			};
		},
	};
	const editorViewCtx = Symbol("editorView");
	const view = {
		state: {
			doc: {},
			selection: {
				$from: { depth: 0, parent: { type: { name: "paragraph" } } },
			},
			schema: { marks: {} },
		},
	};
	const ctx = {
		set: () => {},
		update: () => {},
		isInjected: () => true,
		get: (key) => (key === editorViewCtx ? view : listenerManager),
	};

	function makeChain() {
		const configs = [];
		const chain = {};
		chain.config = (fn) => {
			configs.push(fn);
			return chain;
		};
		chain.use = () => chain;
		chain.create = () => {
			// `.config()` accepts both callbacks and plugin objects (e.g. nord).
			for (const fn of configs) {
				if (typeof fn === "function") fn(ctx);
			}
			state.deferred = {};
			state.deferred.promise = new Promise((resolve) => {
				state.deferred.resolve = resolve;
			});
			return state.deferred.promise;
		};
		state.chain = chain;
		return chain;
	}

	return { state, listenerManager, ctx, editorViewCtx, makeChain };
});

vi.mock("@milkdown/kit/core", () => ({
	Editor: { make: () => h.makeChain() },
	rootCtx: Symbol("root"),
	defaultValueCtx: Symbol("defaultValue"),
	editorViewOptionsCtx: Symbol("editorViewOptions"),
	editorViewCtx: h.editorViewCtx,
	serializerCtx: Symbol("serializer"),
	remarkPluginsCtx: Symbol("remarkPlugins"),
}));
vi.mock("@milkdown/kit/preset/commonmark", () => ({
	commonmark: {},
	toggleStrongCommand: { key: "strong" },
	toggleEmphasisCommand: { key: "emphasis" },
	wrapInBulletListCommand: { key: "bullet" },
	wrapInOrderedListCommand: { key: "ordered" },
	toggleInlineCodeCommand: { key: "inlineCode" },
	wrapInHeadingCommand: { key: "heading" },
	turnIntoTextCommand: { key: "text" },
	wrapInBlockquoteCommand: { key: "blockquote" },
	createCodeBlockCommand: { key: "codeBlock" },
	insertHrCommand: { key: "hr" },
	toggleLinkCommand: { key: "link" },
	updateLinkCommand: { key: "updateLink" },
}));
vi.mock("@milkdown/kit/preset/gfm", () => ({
	gfm: {},
	toggleStrikethroughCommand: { key: "strikethrough" },
	insertTableCommand: { key: "insertTable" },
}));
vi.mock("@milkdown/kit/component/table-block", () => ({
	tableBlock: {},
	tableBlockConfig: { key: "tableBlockConfig" },
}));
vi.mock("@milkdown/kit/prose/tables", () => ({
	isInTable: () => false,
	deleteTable: () => {},
}));
vi.mock("@milkdown/kit/prose/commands", () => ({ lift: () => {} }));
vi.mock("@milkdown/kit/prose/state", () => ({
	TextSelection: { near: () => ({}) },
}));
vi.mock("@milkdown/kit/plugin/listener", () => ({
	listener: {},
	listenerCtx: Symbol("listener"),
}));
vi.mock("@milkdown/kit/plugin/clipboard", () => ({ clipboard: {} }));
vi.mock("@milkdown/kit/plugin/upload", () => ({
	upload: {},
	uploadConfig: { key: Symbol("upload") },
}));
vi.mock("@milkdown/kit/utils", () => ({
	insert: () => {},
	callCommand: () => () => {},
}));
vi.mock("@milkdown/utils", () => ({ replaceAll: () => {} }));
vi.mock("@milkdown/theme-nord", () => ({ nord: {} }));
vi.mock("@milkdown/kit/component/image-block", () => ({
	imageBlockComponent: {},
}));
vi.mock("../api/misc.js", () => ({
	attachments: {},
}));
vi.mock("../composables/useConfirm.js", () => ({ confirm: vi.fn() }));
vi.mock("../stores/i18n.svelte.js", () => ({ t: (key) => key }));
vi.mock("../stores/attachmentStatus.svelte.js", () => ({
	attachmentStatus: { loaded: true, enabled: true },
}));
vi.mock("../router.js", () => ({ navigate: vi.fn() }));
vi.mock("./milkdown-mention-mark.js", () => ({ mentionDecorationPlugin: {} }));
vi.mock("./milkdown-link-sanitizer.js", () => ({
	linkSanitizerPlugin: {},
	isSafeUrl: () => true,
}));
vi.mock("./milkdown-image-blocker.js", () => ({ imageBlockerPlugin: {} }));
vi.mock("./milkdown-hardbreak.js", () => ({ rewriteBreakHTML: {} }));
vi.mock("./milkdown-task-list.js", () => ({
	taskListPlugin: {},
	toggleTaskListCommand: { key: "taskList" },
}));
vi.mock("./milkdown-table-block-icons.js", () => ({ tableBlockIcons: {} }));
vi.mock("./milkdown-excalidraw-block.svelte.js", () => ({
	excalidrawBlock: {},
}));
vi.mock("../layout/DropdownMenu.svelte", () => ({
	default: function DropdownMenu() {},
}));
vi.mock("./code-highlight.js", () => ({ highlightCodeBlocks: () => {} }));

const { default: MilkdownEditor } = await import("./MilkdownEditor.svelte");

function fakeEditor() {
	return {
		destroy: vi.fn().mockResolvedValue(undefined),
		action: vi.fn((fn) => fn(h.ctx)),
	};
}

describe("MilkdownEditor async creation lifecycle (WI-1613)", () => {
	beforeEach(() => {
		h.state.deferred = null;
		h.listenerManager.markdownUpdatedListeners.length = 0;
		h.listenerManager.updatedListeners.length = 0;
		h.listenerManager.selectionUpdatedListeners.length = 0;
	});

	it("destroys an editor that finishes creating after unmount exactly once", async () => {
		const editor = fakeEditor();
		const { unmount } = render(MilkdownEditor, { props: { content: "hello" } });
		await waitFor(() => expect(h.state.deferred).not.toBeNull());

		// Unmount while builder.create() is still pending.
		unmount();
		h.state.deferred.resolve(editor);

		await waitFor(() => expect(editor.destroy).toHaveBeenCalledTimes(1));
	});

	it("destroys a normally created editor exactly once on unmount", async () => {
		const editor = fakeEditor();
		const { unmount } = render(MilkdownEditor, { props: { content: "hello" } });
		await waitFor(() => expect(h.state.deferred).not.toBeNull());
		h.state.deferred.resolve(editor);

		await waitFor(() => expect(editor.action).toHaveBeenCalled());
		expect(editor.destroy).not.toHaveBeenCalled();
		unmount();
		await waitFor(() => expect(editor.destroy).toHaveBeenCalledTimes(1));
	});

	it("ignores editor listener callbacks after disposal", async () => {
		const editor = fakeEditor();
		const onContentChange = vi.fn();
		const { unmount } = render(MilkdownEditor, {
			props: { content: "hello", onContentChange },
		});
		await waitFor(() => expect(h.state.deferred).not.toBeNull());
		h.state.deferred.resolve(editor);
		await waitFor(() =>
			expect(h.listenerManager.markdownUpdatedListeners).toHaveLength(1),
		);
		const markdownUpdated = h.listenerManager.markdownUpdatedListeners[0];

		unmount();
		onContentChange.mockClear();
		markdownUpdated(h.ctx, "stale markdown");

		expect(onContentChange).not.toHaveBeenCalled();
		await waitFor(() => expect(editor.destroy).toHaveBeenCalledTimes(1));
	});

	it("unsubscribes listener callbacks before destroying the view", async () => {
		const editor = fakeEditor();
		const { unmount } = render(MilkdownEditor, { props: { content: "hello" } });
		await waitFor(() => expect(h.state.deferred).not.toBeNull());
		h.state.deferred.resolve(editor);
		await waitFor(() =>
			expect(h.listenerManager.markdownUpdatedListeners).toHaveLength(1),
		);
		expect(h.listenerManager.updatedListeners).toHaveLength(1);

		unmount();

		expect(h.listenerManager.markdownUpdatedListeners).toHaveLength(0);
		expect(h.listenerManager.updatedListeners).toHaveLength(0);
		await waitFor(() => expect(editor.destroy).toHaveBeenCalledTimes(1));
	});
});
