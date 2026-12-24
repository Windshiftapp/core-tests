import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

vi.mock('../../api/integrations.js', () => ({
  userIntegrations: {
    getAvailableProviders: vi.fn(),
    getConnections: vi.fn(),
  },
  itemIntegrationLinks: {
    get: vi.fn(),
    refresh: vi.fn(),
    delete: vi.fn(),
  },
}));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../stores/toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  successToast: vi.fn(),
  errorToast: vi.fn(),
}));
vi.mock('../../composables/useConfirm.js', () => ({ confirm: vi.fn() }));

import { itemIntegrationLinks, userIntegrations } from '../../api/integrations.js';
import ItemIntegrationLinks from './ItemIntegrationLinks.svelte';

beforeEach(() => {
  vi.clearAllMocks();
  userIntegrations.getAvailableProviders.mockResolvedValue([]);
  userIntegrations.getConnections.mockResolvedValue([]);
  itemIntegrationLinks.get.mockResolvedValue([]);
});

afterEach(() => cleanup());

it('skips connection and link reads when no linkable provider exists', async () => {
  render(ItemIntegrationLinks, { itemId: 42 });
  await waitFor(() => expect(userIntegrations.getAvailableProviders).toHaveBeenCalled());
  await Promise.resolve();
  expect(userIntegrations.getConnections).not.toHaveBeenCalled();
  expect(itemIntegrationLinks.get).not.toHaveBeenCalled();
});

it('keeps existing links visible after the user connection disconnects', async () => {
  userIntegrations.getAvailableProviders.mockResolvedValue([
    { id: 'provider-1', provider_type: 'notion' },
  ]);
  userIntegrations.getConnections.mockResolvedValue([]);
  itemIntegrationLinks.get.mockResolvedValue([
    {
      id: 'link-1',
      title: 'Architecture page',
      external_url: 'https://example.test/page',
      provider_type: 'notion',
    },
  ]);
  render(ItemIntegrationLinks, { itemId: 42 });
  await waitFor(() => expect(itemIntegrationLinks.get).toHaveBeenCalledWith(42, expect.anything()));
  expect(await screen.findByText('Architecture page')).toBeVisible();
  expect(screen.getByText('integrations.connect')).toBeVisible();
});

it.each([true, null])(
  'loads Todoist links without a linkable provider when presence is %s',
  async (hasExistingLinks) => {
    itemIntegrationLinks.get.mockResolvedValue([
      {
        id: 'todoist-link',
        title: 'Linked Todoist task',
        external_url: 'https://example.test/task/123',
        provider_type: 'todoist',
      },
    ]);
    render(ItemIntegrationLinks, { itemId: 42, hasExistingLinks });
    expect(await screen.findByText('Linked Todoist task')).toBeVisible();
    expect(itemIntegrationLinks.get).toHaveBeenCalledWith(42, expect.anything());
  }
);
