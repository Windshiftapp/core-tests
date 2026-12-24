import { cleanup, render, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';

// The lazy wrapper dynamically imports the real editor on mount. Swap in a stub
// that lacks getMarkdown so the wrapper's fallback is what gets tested.
vi.mock('./MilkdownEditor.svelte', async () => ({
  default: (await import('./MilkdownEditorStub.svelte')).default,
}));

import LazyMilkdownEditor from './LazyMilkdownEditor.svelte';

afterEach(cleanup);

describe('LazyMilkdownEditor.getMarkdown', () => {
  test('returns the current content while the inner editor is unavailable', async () => {
    const { component } = render(LazyMilkdownEditor, {
      props: { content: '# Existing release notes' },
    });

    await waitFor(() =>
      expect(
        document.querySelector('[data-testid="inner-milkdown-stub"]')
      ).not.toBeNull()
    );

    // The inner stub has no getMarkdown. Returning '' here would let an
    // outside-click commit clear a field the user never edited.
    expect(component.getMarkdown()).toBe('# Existing release notes');
  });
});
