import { fireEvent, render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import WorkspaceBreadcrumbs from './WorkspaceBreadcrumbs.svelte';

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../router.js', async () => {
  const { readable } = await import('svelte/store');
  return { currentRoute: readable({ path: '/' }) };
});
vi.mock('../stores/workspaces.svelte.js', async () => {
  const { readable } = await import('svelte/store');
  return {
    workspacesStore: {
      ...readable({ truncated: true, regularWorkspaces: [{ id: 1, name: 'Alpha', active: true }] }),
      searchWorkspaces: async (query) => ({
        workspaces: [
          { id: 302, name: `${query} private`, active: true, is_personal: true },
          { id: 303, name: `${query} team`, active: true },
        ],
      }),
    },
  };
});

it('finds regular workspaces beyond the first directory page and restores the cache on clear', async () => {
  render(WorkspaceBreadcrumbs);
  await fireEvent.click(screen.getByTestId('workspace-breadcrumb-picker'));
  const input = await screen.findByTestId('workspaces-search');
  expect(screen.getByTestId('workspace-dropdown-item')).toHaveTextContent('Alpha');
  await fireEvent.input(input, { target: { value: 'Support' } });
  const match = await screen.findByTestId('workspace-dropdown-item');
  expect(match).toHaveTextContent('Support team');
  expect(match).toHaveAttribute('href', '/workspaces/303');
  await fireEvent.input(input, { target: { value: '' } });
  expect(screen.getByTestId('workspace-dropdown-item')).toHaveTextContent('Alpha');
});
