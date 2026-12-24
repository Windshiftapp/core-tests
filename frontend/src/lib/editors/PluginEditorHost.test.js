import { cleanup, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

// The host renders the lazy editor when no plugin provider is active.
vi.mock('./LazyMilkdownEditor.svelte', async () => ({
  default: (await import('./MilkdownEditorStub.svelte')).default,
}));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

import { extensions, invalidateExtensions } from '../stores/extensions.svelte.js';
import PluginEditorHost from './PluginEditorHost.svelte';

afterEach(() => {
  cleanup();
  invalidateExtensions();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('PluginEditorHost extension registry loading', () => {
  it('requests an empty registry once across reactive updates and keeps the native editor', async () => {
    // A regression re-enters the loader from the host's effect. Reject the
    // repeat instead of answering it so the loop fails on the request count
    // rather than spinning until the worker runs out of memory.
    const fetchMock = vi.fn(async () => {
      if (fetchMock.mock.calls.length > 1) {
        throw new Error('extension registry refetched');
      }
      return { ok: true, statusText: 'OK', json: async () => ({}) };
    });
    vi.stubGlobal('fetch', fetchMock);
    vi.spyOn(console, 'error').mockImplementation(() => {});

    const { getByTestId, queryByTestId, rerender } = render(PluginEditorHost, {
      props: { content: 'hello', editorProviders: true },
    });

    await waitFor(() => expect(extensions.loaded).toBe(true));
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await rerender({ content: 'hello again', editorProviders: true });

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(queryByTestId('plugin-editor-toggle')).toBeNull();
    expect(getByTestId('inner-milkdown-stub').dataset.content).toBe('hello again');
  });
});
