import { render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import RecentItemsWidget from './RecentItemsWidget.svelte';

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

afterEach(() => vi.unstubAllGlobals());

it('requests a bounded newest-first summary page and never queries without a workspace', async () => {
  const fetch = vi.fn(async () => Response.json({ data: [] }));
  vi.stubGlobal('fetch', fetch);
  const { rerender } = render(RecentItemsWidget, { workspaceId: 7, maxItems: 3 });

  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
  const url = new URL(fetch.mock.calls[0][0], 'https://example.test');
  expect(url.pathname).toBe('/api/v2/items');
  expect(Object.fromEntries(url.searchParams)).toEqual({
    workspace_id: '7', sort: '-updated_at', page_size: '3', fields: 'summary',
  });

  await rerender({ workspaceId: null, collectionFilter: 'status = "Open"' });
  expect(screen.getByText('widgets.recentItems.emptyTitle')).toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
});
