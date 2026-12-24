import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  approve: vi.fn(),
  deny: vi.fn(),
  capabilities: vi.fn(),
  loadCatalog: vi.fn(),
}));

vi.mock('../router.js', async () => {
  const route = writable({ query: {} });
  return { currentRoute: route, __setRouteQuery: (query) => route.set({ query }) };
});

vi.mock('../api/users.js', () => ({
  cliAuth: {
    approve: mocks.approve,
    deny: mocks.deny,
    capabilities: mocks.capabilities,
  },
}));

vi.mock('../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { full_name: 'Test User', email: 'test@example.com' } },
}));

vi.mock('../stores/scopeCatalog.svelte.js', () => ({
  scopeCatalogStore: { catalog: [], load: mocks.loadCatalog },
}));

import { __setRouteQuery } from '../router.js';
import CliAuthorize from './CliAuthorize.svelte';

const originalLocation = window.location;

function setQuery(query) {
  __setRouteQuery({
    callback: 'http://127.0.0.1:49321/callback',
    state: 'state-token',
    agent_name: 'ws-cli-testhost',
    hostname: 'testhost',
    scope: 'users:read',
    ...query,
  });
}

async function renderConsent() {
  mocks.capabilities.mockResolvedValue({ auto_onboarding_enabled: true });
  mocks.approve.mockResolvedValue({ code: 'one-time-code', state: 'state-token' });
  render(CliAuthorize);
  await waitFor(() => screen.getByTestId('consent-page'));
}

describe('CliAuthorize approval payload', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    // The component redirects through window.location.replace after approval.
    Object.defineProperty(window, 'location', {
      configurable: true,
      writable: true,
      value: { replace: vi.fn(), origin: 'http://localhost', search: '' },
    });
  });

  afterEach(() => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      writable: true,
      value: originalLocation,
    });
  });

  it('asks the server to replace the machine token for a refresh flow', async () => {
    setQuery({ refresh: '1' });
    await renderConsent();

    await fireEvent.click(screen.getByTestId('consent-allow'));

    await waitFor(() => expect(mocks.approve).toHaveBeenCalledTimes(1));
    expect(mocks.approve).toHaveBeenCalledWith(
      expect.objectContaining({
        agent_name: 'ws-cli-testhost',
        scopes: ['users:read'],
        replace_existing: true,
      })
    );
    await waitFor(() =>
      expect(window.location.replace).toHaveBeenCalledWith(
        'http://127.0.0.1:49321/callback?code=one-time-code&state=state-token&result=ok'
      )
    );
  });

  it('leaves an ordinary onboarding approval additive', async () => {
    setQuery({});
    await renderConsent();

    await fireEvent.click(screen.getByTestId('consent-allow'));

    await waitFor(() => expect(mocks.approve).toHaveBeenCalledTimes(1));
    expect(mocks.approve).toHaveBeenCalledWith(expect.objectContaining({ replace_existing: false }));
  });
});
