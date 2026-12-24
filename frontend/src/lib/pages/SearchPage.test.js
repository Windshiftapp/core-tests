import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { navigate } from '../router.js';
import SearchPage from './SearchPage.svelte';

vi.mock('../router.js', () => ({ navigate: vi.fn() }));
vi.mock('../features/shared/QlQueryBar.svelte', () => ({ default: () => {} }));
vi.mock('../features/items/WorkItemFilterPanel.svelte', () => ({ default: () => {} }));
vi.mock('../stores/searchStore.svelte.js', () => ({
  createWorkItemSearchStore: () => ({
    restoreFromURL: async () => {},
    loadReferenceData: async () => {},
    executeSearch: async () => {},
    subscribe: (run) => {
      run({
        workspaces: [{ id: 7, key: 'APP', name: 'Application' }],
        workItems: [
          {
            id: 42,
            workspace_id: 7,
            workspace_item_number: 3,
            title: 'Example',
            status_name: 'Reviewing',
            status_color: '#008800',
            priority_name: 'Urgent',
            priority_color: '#ff0000',
          },
        ],
      });
      return () => {};
    },
  }),
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

it('shows the status and priority colors from each search result', () => {
  render(SearchPage);
  expect(screen.getByText('Reviewing')).toHaveStyle({ color: 'rgb(0, 136, 0)' });
  expect(screen.getByText('Urgent')).toHaveStyle({ color: 'rgb(255, 0, 0)' });
});

it('leaves modified link clicks to the browser and still opens the item on row click', async () => {
  render(SearchPage);
  for (const [text, modifier] of [['APP-3', 'metaKey'], ['Example', 'ctrlKey']]) {
    const link = screen.getByText(text).closest('a');
    expect(link).toHaveAttribute('href', '/workspaces/7/items/42');
    document.addEventListener('click', (e) => e.preventDefault(), { once: true });
    await fireEvent.click(link, { [modifier]: true });
    expect(navigate).not.toHaveBeenCalled();
  }
  await fireEvent.click(screen.getByTestId('global-search-result-42'));
  expect(navigate).toHaveBeenCalledExactlyOnceWith('/workspaces/7/items/42');
});
