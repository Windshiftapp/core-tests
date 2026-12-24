import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';

vi.mock('../router.js', async () => ({
  currentRoute: (await import('svelte/store')).readable({
    path: '/admin/users',
    params: { tab: 'users' },
  }),
  navigate: vi.fn(),
}));
vi.mock('../stores/permissions.svelte.js', async () => ({
  isSystemAdmin: (await import('svelte/store')).readable(true),
}));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../admin/adminComponentRoutes.js', () => ({
  ADMIN_COMPONENT_LOADERS: {},
  getAdminComponentProps: () => ({}),
}));
vi.mock('../stores/extensions.svelte.js', () => ({
  ensureExtensionsLoaded: async () => {},
  extensions: { value: {
    'admin.tab': [
      { id: 'reports', label: 'Reports' },
      { id: 'analytics', label: 'Analytics', description: 'Daily charts' },
      { id: 'directory', label: 'Directory', section: 'users-access' },
      { id: 'users', label: 'Shadow' },
    ],
  } },
  getExtensionsForPoint: (data, point) => data[point] || [],
}));

import Admin from './Admin.svelte';

afterEach(cleanup);

test('stable section IDs work with translated headings and native routes win', async () => {
  render(Admin);
  expect(await screen.findByText('Directory')).toBeVisible();
  expect(screen.queryByText('Shadow')).not.toBeInTheDocument();
});

test('admin search matches plugin labels and descriptions when a tab has no description', async () => {
  render(Admin);
  await screen.findByText('Reports');
  const search = document.getElementById('admin-search');
  await fireEvent.input(search, { target: { value: 'CHARTS' } });
  expect(screen.queryByText('Reports')).not.toBeInTheDocument();
  expect(screen.getByText('Analytics')).toBeInTheDocument();
  await fireEvent.input(search, { target: { value: 'report' } });
  expect(screen.getByText('Reports')).toBeInTheDocument();
  expect(screen.queryByText('Analytics')).not.toBeInTheDocument();
});
