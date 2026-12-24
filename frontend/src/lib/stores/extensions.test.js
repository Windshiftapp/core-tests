import { afterEach, describe, expect, it, vi } from 'vitest';
import { EDITOR_MARKDOWN_POINT, getEditorProviders } from './extensions.svelte.js';

describe('getEditorProviders', () => {
	const data = {
		[EDITOR_MARKDOWN_POINT]: [
			{ id: 'b', pluginName: 'p', entityTypes: ['item'], order: 20 },
			{ id: 'a', pluginName: 'p', entityTypes: ['item', 'page'], order: 10 },
			{ id: 'any', pluginName: 'p', order: 5 },
			{ id: 'page-only', pluginName: 'p', entityTypes: ['page'], order: 1 },
		],
	};

	it('filters by entity type and sorts by order', () => {
		expect(getEditorProviders(data, 'item').map((provider) => provider.id)).toEqual([
			'any',
			'a',
			'b',
		]);
	});

	it('treats a provider without entityTypes as applying to every surface', () => {
		expect(getEditorProviders(data, 'comment').map((provider) => provider.id)).toEqual(['any']);
	});

	it('returns every provider when no entity type is given', () => {
		expect(getEditorProviders(data, null).map((provider) => provider.id)).toEqual([
			'page-only',
			'any',
			'a',
			'b',
		]);
	});

	it('returns an empty list when the point is absent', () => {
		expect(getEditorProviders({}, 'item')).toEqual([]);
		expect(getEditorProviders(null, 'item')).toEqual([]);
	});

	it('does not mutate the source list', () => {
		const before = data[EDITOR_MARKDOWN_POINT].map((provider) => provider.id);
		getEditorProviders(data, 'item');
		expect(data[EDITOR_MARKDOWN_POINT].map((provider) => provider.id)).toEqual(before);
	});
});

function jsonResponse(payload) {
	return { ok: true, statusText: 'OK', json: async () => payload };
}

// A fresh module instance per test: the cache lives at module scope and a
// remount inside one editor session keeps that instance.
async function freshStore(responses) {
	const fetchMock = vi.fn(async () => jsonResponse(responses.shift() ?? {}));
	vi.stubGlobal('fetch', fetchMock);
	const store = await import('./extensions.svelte.js');
	return { fetchMock, store };
}

describe('ensureExtensionsLoaded caching', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
	});

	it('fetches once for an empty registry and caches it across reruns and remounts', async () => {
		const { fetchMock, store } = await freshStore([{}]);

		const first = await store.ensureExtensionsLoaded();
		expect(first).toEqual({});
		expect(store.extensions.value).toEqual({});

		// Each call stands in for a reactive effect re-run or an editor remount.
		await store.ensureExtensionsLoaded();
		await store.ensureExtensionsLoaded();

		expect(fetchMock).toHaveBeenCalledTimes(1);
	});

	it('shares one in-flight request between concurrent callers', async () => {
		const { fetchMock, store } = await freshStore([
			{ [EDITOR_MARKDOWN_POINT]: [{ id: 'a', pluginName: 'p' }] },
		]);

		const [first, second] = await Promise.all([
			store.ensureExtensionsLoaded(),
			store.ensureExtensionsLoaded(),
		]);

		expect(fetchMock).toHaveBeenCalledTimes(1);
		expect(first).toBe(second);
		expect(store.extensions.value[EDITOR_MARKDOWN_POINT]).toHaveLength(1);
	});

	it('caches a populated registry', async () => {
		const { fetchMock, store } = await freshStore([
			{ [EDITOR_MARKDOWN_POINT]: [{ id: 'a', pluginName: 'p' }] },
		]);

		await store.ensureExtensionsLoaded();
		await store.ensureExtensionsLoaded();

		expect(fetchMock).toHaveBeenCalledTimes(1);
	});

	it('refetches on explicit refresh', async () => {
		const { fetchMock, store } = await freshStore([{}, {}]);

		await store.ensureExtensionsLoaded();
		await store.ensureExtensionsLoaded({ force: true });
		await store.loadExtensions();

		expect(fetchMock).toHaveBeenCalledTimes(3);
	});

	it('retries after a failed load instead of caching the failure', async () => {
		const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
		const fetchMock = vi
			.fn()
			.mockResolvedValueOnce({ ok: false, statusText: 'Bad Gateway' })
			.mockResolvedValueOnce(jsonResponse({}));
		vi.stubGlobal('fetch', fetchMock);
		const store = await import('./extensions.svelte.js');

		await store.ensureExtensionsLoaded();
		await store.ensureExtensionsLoaded();

		expect(fetchMock).toHaveBeenCalledTimes(2);
		expect(consoleError).toHaveBeenCalled();
		consoleError.mockRestore();
	});
});

describe('invalidateExtensions', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
	});

	it('refetches the registry after a plugin change', async () => {
		const { fetchMock, store } = await freshStore([{}, {}]);

		await store.ensureExtensionsLoaded();
		await store.ensureExtensionsLoaded();
		expect(fetchMock).toHaveBeenCalledTimes(1);

		store.invalidateExtensions();

		await store.ensureExtensionsLoaded();
		expect(fetchMock).toHaveBeenCalledTimes(2);
	});

	it('ignores a response that lands after the invalidation', async () => {
		let respond;
		const fetchMock = vi.fn(
			() =>
				new Promise((resolve) => {
					respond = resolve;
				})
		);
		vi.stubGlobal('fetch', fetchMock);
		const store = await import('./extensions.svelte.js');

		const pending = store.ensureExtensionsLoaded();
		store.invalidateExtensions();
		respond(jsonResponse({ [EDITOR_MARKDOWN_POINT]: [{ id: 'stale', pluginName: 'p' }] }));
		await pending;

		expect(store.extensions.value).toEqual({});

		fetchMock.mockResolvedValueOnce(jsonResponse({}));
		await store.ensureExtensionsLoaded();
		expect(fetchMock).toHaveBeenCalledTimes(2);
		expect(store.extensions.value).toEqual({});
	});
});
