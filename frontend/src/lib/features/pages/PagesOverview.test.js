import { render, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

vi.mock('../../api/pages.js', () => ({
  pages: {
    getAll: vi.fn(),
  },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

vi.mock('../../utils/dateFormatter.js', () => ({
  formatRelativeCompact: () => '1d ago',
}));

import { pages } from '../../api/pages.js';
import PagesOverview from './PagesOverview.svelte';

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(() => {
  document.body.innerHTML = '';
});

test('renders the most recently updated pages as links, newest first', async () => {
  pages.getAll.mockResolvedValue([
    { id: 1, title: 'Older', updated_at: '2026-01-01T00:00:00Z', excerpt: 'old body' },
    { id: 2, title: 'Newer', updated_at: '2026-03-01T00:00:00Z', excerpt: 'new body' },
  ]);

  const { getAllByTestId } = render(PagesOverview, { props: { workspaceId: 7 } });

  await waitFor(() => expect(getAllByTestId(/pages-overview-card-/)).toHaveLength(2));

  const cards = getAllByTestId(/pages-overview-card-/);
  expect(cards.map((card) => card.getAttribute('href'))).toEqual([
    '/workspaces/7/pages/2',
    '/workspaces/7/pages/1',
  ]);
  expect(cards[0].textContent).toContain('Newer');
  expect(cards[0].textContent).toContain('new body');
});

test('shapes each card as an A4 page preview', async () => {
  pages.getAll.mockResolvedValue([
    { id: 2, title: 'Newer', updated_at: '2026-03-01T00:00:00Z', excerpt: 'new body' },
  ]);

  const { getByTestId } = render(PagesOverview, { props: { workspaceId: 7 } });

  const card = await waitFor(() => getByTestId('pages-overview-card-2'));
  expect(card.className).toContain('aspect-[210/297]');
});

test('shows the empty prompt when the workspace has no pages', async () => {
  pages.getAll.mockResolvedValue([]);

  const { getByText, queryByTestId } = render(PagesOverview, { props: { workspaceId: 7 } });

  await waitFor(() => expect(getByText('pages.overviewEmptyTitle')).toBeTruthy());
  expect(queryByTestId(/pages-overview-card-/)).toBeNull();
});

test('surfaces a load failure instead of an empty overview', async () => {
  pages.getAll.mockRejectedValue(new Error('boom'));

  const { getByTestId } = render(PagesOverview, { props: { workspaceId: 7 } });

  await waitFor(() => expect(getByTestId('pages-overview-error')).toBeTruthy());
  expect(getByTestId('pages-overview-error').textContent).toContain('boom');
});
