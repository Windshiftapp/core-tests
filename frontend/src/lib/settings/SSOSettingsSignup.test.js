import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import en from '../locales/en/admin.js';

const { ssoStore } = vi.hoisted(() => ({
  ssoStore: {
    loadProviders: vi.fn(),
    createProvider: vi.fn(),
    subscribe: vi.fn(),
  },
}));

vi.mock('../stores/sso.svelte.js', () => ({ ssoStore }));
vi.mock('../stores/capabilities.svelte.js', () => ({
  capabilitiesStore: { has: () => false },
}));
vi.mock('../api/portal.js', () => ({
  customerOrganisations: { getAll: async () => [] },
}));
vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key.split('.').reduce((value, part) => value?.[part], en) ?? key,
  translateError: (error) => error?.message ?? String(error),
}));

import SSOSettings from './SSOSettings.svelte';

describe('GitHub account creation', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ssoStore.loadProviders.mockResolvedValue(undefined);
    ssoStore.createProvider.mockResolvedValue(undefined);
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [] });
      return () => {};
    });
  });
  afterEach(cleanup);

  it.each(['internal', 'customer'])(
    'creates a %s provider without an organisation',
    async (accountType) => {
      render(SSOSettings);
      await fireEvent.click(await screen.findByTestId('sso-add-provider'));
      await fireEvent.click(document.querySelector('#sso-provider-type'));
      await fireEvent.click(await screen.findByText('GitHub'));
      const dialog = screen.getByRole('dialog');
      await fireEvent.input(dialog.querySelector('#name'), {
        target: { value: 'GitHub signup' },
      });
      await fireEvent.input(dialog.querySelector('#client_id'), {
        target: { value: 'client' },
      });
      await fireEvent.input(dialog.querySelector('#client_secret'), {
        target: { value: 'secret' },
      });
      if (accountType === 'customer') {
        await fireEvent.click(dialog.querySelector('#sso-account-type'));
        await fireEvent.click(await screen.findByText('Portal-only customers'));
        expect(within(dialog).getByText('Customer organisation (optional)')).toBeInTheDocument();
        expect(
          within(dialog).getByText(en.settings.sso.customerAccountCreationHelp)
        ).toBeInTheDocument();
      } else {
        expect(
          within(dialog).getByText(en.settings.sso.autoProvisionUsersDesc)
        ).toBeInTheDocument();
      }
      expect(within(dialog).getByText('Allow account creation')).toBeInTheDocument();
      await fireEvent.click(within(dialog).getByTestId('sso-provider-signup'));
      await fireEvent.click(
        within(dialog).getByRole('button', {
          name: en.settings.sso.createProvider,
        })
      );
      await waitFor(() => expect(ssoStore.createProvider).toHaveBeenCalledOnce());
      expect(ssoStore.createProvider).toHaveBeenCalledWith({
        slug: 'github',
        name: 'GitHub signup',
        provider_type: 'github',
        enabled: true,
        is_default: true,
        client_id: 'client',
        client_secret: 'secret',
        auto_provision_users: true,
        github_organization: '',
        account_type: accountType,
        customer_organisation_id: accountType === 'customer' ? null : undefined,
      });
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    }
  );
});
