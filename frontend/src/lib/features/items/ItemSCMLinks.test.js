import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

vi.mock('../../api/scm.js', () => ({
  itemSCMLinks: {
    getConnectionStatus: vi.fn(),
    get: vi.fn(),
    refresh: vi.fn(),
    delete: vi.fn(),
  },
  scmProviders: { startOAuth: vi.fn() },
}));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../stores/toasts.svelte.js', () => ({ surfaceError: vi.fn() }));
vi.mock('../../composables/useConfirm.js', () => ({ confirm: vi.fn() }));

import { itemSCMLinks } from '../../api/scm.js';
import ItemSCMLinks from './ItemSCMLinks.svelte';

beforeEach(() => {
  vi.clearAllMocks();
  itemSCMLinks.getConnectionStatus.mockResolvedValue({ has_repositories: true, connected: true });
  itemSCMLinks.get.mockResolvedValue([]);
});

afterEach(() => cleanup());

it('skips SCM reads when the summary reports no SCM availability', async () => {
  render(ItemSCMLinks, { itemId: 42, available: false });
  await Promise.resolve();
  expect(itemSCMLinks.getConnectionStatus).not.toHaveBeenCalled();
  expect(itemSCMLinks.get).not.toHaveBeenCalled();
});

it('keeps existing links visible when the provider connection is disconnected', async () => {
  itemSCMLinks.getConnectionStatus.mockResolvedValue({
    has_repositories: true,
    connected: false,
    provider_name: 'GitHub',
  });
  itemSCMLinks.get.mockResolvedValue([
    {
      id: 1,
      link_type: 'pull_request',
      external_id: '12',
      title: 'Linked pull request',
      state: 'open',
      repository_name: 'org/repo',
      external_url: 'https://example.test/pr/12',
    },
  ]);
  render(ItemSCMLinks, { itemId: 42, available: true });
  await waitFor(() => expect(itemSCMLinks.get).toHaveBeenCalledWith(42, expect.anything()));
  expect(await screen.findByText('Linked pull request')).toBeVisible();
  expect(screen.getByText('scm.connect')).toBeVisible();
});


it('loads SCM links when summary presence is unknown', async () => {
  itemSCMLinks.getConnectionStatus.mockResolvedValue({
    has_repositories: true,
    connected: true,
    provider_name: 'GitHub',
  });
  itemSCMLinks.get.mockResolvedValue([
    {
      id: 1,
      link_type: 'pull_request',
      external_id: '12',
      title: 'Linked pull request',
      state: 'open',
      repository_name: 'org/repo',
      external_url: 'https://example.test/pr/12',
    },
  ]);
  render(ItemSCMLinks, { itemId: 42, available: null });
  await waitFor(() => expect(itemSCMLinks.get).toHaveBeenCalledWith(42, expect.anything()));
  expect(await screen.findByText('Linked pull request')).toBeVisible();
});
