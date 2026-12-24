import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { ssoStore } = vi.hoisted(() => ({
  ssoStore: {
    loadProviders: vi.fn(),
    createProvider: vi.fn(),
    updateProvider: vi.fn(),
    deleteProvider: vi.fn(),
    testProvider: vi.fn(),
    subscribe: vi.fn(),
  },
}));

vi.mock('../stores/sso.svelte.js', () => ({
  ssoStore,
}));

vi.mock('../api/portal.js', () => ({
  customerOrganisations: { getAll: vi.fn(async () => [{ id: 9, name: 'Customer organisation' }]) },
}));

vi.mock('../stores/capabilities.svelte.js', () => ({
  capabilitiesStore: {
    has: vi.fn(() => false),
  },
}));

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key,
  translateError: (error) => error?.message ?? String(error),
}));

import SSOSettings from './SSOSettings.svelte';

describe('SSOSettings GitHub providers', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ssoStore.loadProviders.mockResolvedValue(undefined);
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [] });
      return () => {};
    });
  });

  it('submits an optional target organisation for customer-only GitHub signup', async () => {
    ssoStore.createProvider.mockResolvedValue(undefined);
    render(SSOSettings);
    await fireEvent.click(await screen.findByTestId('sso-add-provider'));
    await fireEvent.click(document.querySelector('#sso-provider-type'));
    await fireEvent.click(await screen.findByText('GitHub'));
    await fireEvent.input(document.querySelector('#client_id'), { target: { value: 'client' } });
    await fireEvent.input(document.querySelector('#client_secret'), {
      target: { value: 'secret' },
    });
    await fireEvent.click(document.querySelector('#sso-account-type'));
    await fireEvent.click(await screen.findByText('Portal-only customers'));
    document.querySelector('#sso-customer-organisation').focus();
    await fireEvent.click(document.querySelector('#sso-customer-organisation'));
    await fireEvent.click(await screen.findByTestId('sso-customer-organisation-option-9'));
    await fireEvent.click(screen.getByTestId('sso-provider-signup'));
    await fireEvent.click(screen.getByTestId('sso-provider-save'));
    await waitFor(() => expect(ssoStore.createProvider).toHaveBeenCalledOnce());
    expect(ssoStore.createProvider.mock.calls[0][0]).toEqual({
      slug: 'github',
      name: 'GitHub',
      provider_type: 'github',
      enabled: true,
      is_default: true,
      client_id: 'client',
      client_secret: 'secret',
      auto_provision_users: true,
      github_organization: '',
      account_type: 'customer',
      customer_organisation_id: 9,
    });
  });

  it('creates GitHub with signup and organization settings without OIDC-specific fields', async () => {
    ssoStore.createProvider.mockResolvedValue(undefined);
    render(SSOSettings);
    await fireEvent.click(await screen.findByTestId('sso-add-provider'));
    await fireEvent.click(document.querySelector('#sso-provider-type'));
    await fireEvent.click(await screen.findByText('GitHub'));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByTestId('sso-callback-url')).toHaveTextContent(
      '/api/sso/callback/github'
    );
    expect(dialog.querySelector('#issuer_url')).not.toBeInTheDocument();
    expect(dialog.querySelector('#scopes')).not.toBeInTheDocument();
    expect(dialog.querySelector('#attr_email')).not.toBeInTheDocument();
    expect(
      within(dialog).queryByText('settings.sso.trustIdpEmailVerification')
    ).not.toBeInTheDocument();
    await fireEvent.input(dialog.querySelector('#client_id'), {
      target: { value: 'github-client' },
    });
    await fireEvent.input(dialog.querySelector('#client_secret'), {
      target: { value: 'github-secret' },
    });
    await fireEvent.input(dialog.querySelector('#github_organization'), {
      target: { value: 'Windshiftapp' },
    });
    await fireEvent.click(within(dialog).getByTestId('sso-provider-signup'));
    await fireEvent.click(within(dialog).getByTestId('sso-provider-save'));
    await waitFor(() =>
      expect(ssoStore.createProvider).toHaveBeenCalledExactlyOnceWith({
        slug: 'github',
        name: 'GitHub',
        provider_type: 'github',
        enabled: true,
        is_default: true,
        client_id: 'github-client',
        client_secret: 'github-secret',
        auto_provision_users: true,
        github_organization: 'Windshiftapp',
        account_type: 'internal',
        customer_organisation_id: undefined,
      })
    );
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });

  it.each([
    [' Windshiftapp ', 'Windshiftapp'],
    ['   ', ''],
  ])('trims optional organization input %j before validation', async (input, expected) => {
    ssoStore.createProvider.mockResolvedValue(undefined);
    render(SSOSettings);
    await fireEvent.click(await screen.findByTestId('sso-add-provider'));
    await fireEvent.click(document.querySelector('#sso-provider-type'));
    await fireEvent.click(await screen.findByText('GitHub'));
    const dialog = screen.getByRole('dialog');
    await fireEvent.input(dialog.querySelector('#client_id'), { target: { value: 'client' } });
    await fireEvent.input(dialog.querySelector('#client_secret'), { target: { value: 'secret' } });
    await fireEvent.input(dialog.querySelector('#github_organization'), {
      target: { value: input },
    });
    await fireEvent.click(within(dialog).getByTestId('sso-provider-save'));
    expect(
      within(dialog).queryByText('settings.sso.githubOrganizationInvalid')
    ).not.toBeInTheDocument();
    await waitFor(() => expect(ssoStore.createProvider).toHaveBeenCalledOnce());
    expect(ssoStore.createProvider.mock.calls[0][0].github_organization).toBe(expected);
  });

  it('shows the add-provider shortcut hint', async () => {
    render(SSOSettings);
    const trigger = await screen.findByTestId('sso-add-provider');
    expect(trigger.querySelector('kbd')).toHaveTextContent('A');
  });

  it('lists GitHub beside OIDC and edits signup and organization independently', async () => {
    const github = {
      id: 2,
      slug: 'github',
      name: 'GitHub',
      provider_type: 'github',
      enabled: true,
      is_default: false,
      client_id: 'github-client',
      has_client_secret: true,
      auto_provision_users: true,
      github_organization: 'Windshiftapp',
    };
    const oidc = {
      id: 1,
      slug: 'oidc',
      name: 'Company SSO',
      provider_type: 'oidc',
      issuer_url: 'https://idp.example.com',
    };
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [oidc, github] });
      return () => {};
    });
    ssoStore.updateProvider.mockResolvedValue(undefined);
    render(SSOSettings);
    expect(await screen.findByTestId('sso-provider-oidc')).toHaveTextContent('Company SSO');
    expect(screen.getByTestId('sso-provider-github')).toHaveTextContent('Windshiftapp');
    await fireEvent.click(screen.getByTestId('sso-edit-github'));
    const dialog = screen.getByRole('dialog');
    expect(dialog.querySelector('#github_organization')).toHaveValue('Windshiftapp');
    expect(dialog.querySelector('#client_secret')).toHaveValue('');
    expect(within(dialog).queryByText('settings.sso.testConnection')).not.toBeInTheDocument();
    await fireEvent.input(dialog.querySelector('#github_organization'), { target: { value: '' } });
    await fireEvent.click(within(dialog).getByTestId('sso-provider-signup'));
    await fireEvent.click(within(dialog).getByTestId('sso-provider-save'));
    await waitFor(() =>
      expect(ssoStore.updateProvider).toHaveBeenCalledExactlyOnceWith(2, {
        slug: 'github',
        name: 'GitHub',
        provider_type: 'github',
        enabled: true,
        is_default: false,
        client_id: 'github-client',
        client_secret: '',
        auto_provision_users: false,
        github_organization: '',
        account_type: 'internal',
        customer_organisation_id: undefined,
      })
    );
  });

  it('rejects an organization URL without submitting the form', async () => {
    render(SSOSettings);
    await fireEvent.click(await screen.findByTestId('sso-add-provider'));
    await fireEvent.click(document.querySelector('#sso-provider-type'));
    await fireEvent.click(await screen.findByText('GitHub'));
    const dialog = screen.getByRole('dialog');
    await fireEvent.input(dialog.querySelector('#client_id'), { target: { value: 'client' } });
    await fireEvent.input(dialog.querySelector('#client_secret'), { target: { value: 'secret' } });
    await fireEvent.input(dialog.querySelector('#github_organization'), {
      target: { value: 'https://github.com/Windshiftapp' },
    });
    await fireEvent.click(within(dialog).getByTestId('sso-provider-save'));
    expect(within(dialog).getByText('settings.sso.githubOrganizationInvalid')).toBeInTheDocument();
    expect(ssoStore.createProvider).not.toHaveBeenCalled();
  });

  it('preserves the add-provider keyboard shortcut without opening another modal', async () => {
    render(SSOSettings);
    await screen.findByTestId('sso-add-provider');
    await fireEvent.keyDown(document.body, { key: 'a', code: 'KeyA' });
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    await fireEvent.keyDown(document.body, { key: 'a', code: 'KeyA' });
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });
});

describe('SSOSettings provider submission errors', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ssoStore.loadProviders.mockResolvedValue(undefined);
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [] });
      return () => {};
    });
  });

  it('shows a create failure inside the open provider modal', async () => {
    const providerError = 'OIDC discovery failed. Verify the issuer URL.';
    ssoStore.createProvider.mockRejectedValue(new Error(providerError));

    render(SSOSettings);

    const addButtons = await screen.findAllByRole('button', {
      name: 'settings.sso.addProvider',
    });
    await fireEvent.click(addButtons[0]);

    const dialog = screen.getByRole('dialog');
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.displayName/), {
      target: { value: 'Entra' },
    });
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.issuerUrl/), {
      target: { value: 'https://login.example.test/tenant' },
    });
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.clientId/), {
      target: { value: 'client-id' },
    });
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.clientSecret/), {
      target: { value: 'client-secret' },
    });
    await fireEvent.click(
      within(dialog).getByRole('button', { name: 'settings.sso.createProvider' })
    );

    await waitFor(() => {
      expect(ssoStore.createProvider).toHaveBeenCalledOnce();
      expect(within(dialog).getByText(providerError)).toBeInTheDocument();
    });
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('shows an update failure inside the open provider modal', async () => {
    const provider = {
      id: 7,
      name: 'Entra',
      slug: 'entra',
      provider_type: 'oidc',
      enabled: true,
      is_default: true,
      issuer_url: 'https://login.example.test/tenant',
      client_id: 'client-id',
      auto_provision_users: false,
      require_verified_email: true,
    };
    const providerError = 'Failed to connect to OIDC provider.';
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [provider] });
      return () => {};
    });
    ssoStore.updateProvider.mockRejectedValue(new Error(providerError));

    render(SSOSettings);

    await fireEvent.click(await screen.findByRole('button', { name: 'common.edit' }));
    const dialog = screen.getByRole('dialog');
    await fireEvent.click(within(dialog).getByRole('button', { name: 'common.saveChanges' }));

    await waitFor(() => {
      expect(ssoStore.updateProvider).toHaveBeenCalledOnce();
      expect(within(dialog).getByText(providerError)).toBeInTheDocument();
    });
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });
});

describe('SSOSettings attribute mapping', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ssoStore.loadProviders.mockResolvedValue(undefined);
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [] });
      return () => {};
    });
  });

  it('loads an existing mapping into the fields and serializes edits on save', async () => {
    const provider = {
      id: 8,
      name: 'Entra',
      slug: 'entra',
      provider_type: 'oidc',
      enabled: true,
      is_default: true,
      issuer_url: 'https://login.example.test/tenant',
      client_id: 'client-id',
      auto_provision_users: false,
      require_verified_email: true,
      attribute_mapping: JSON.stringify({ given_name: 'first_name', family_name: 'last_name' }),
    };
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [provider] });
      return () => {};
    });
    ssoStore.updateProvider.mockResolvedValue(undefined);

    render(SSOSettings);

    await fireEvent.click(await screen.findByRole('button', { name: 'common.edit' }));
    const dialog = screen.getByRole('dialog');

    expect(within(dialog).getByLabelText('settings.sso.attributeGivenName')).toHaveValue(
      'first_name'
    );
    expect(within(dialog).getByLabelText('settings.sso.attributeFamilyName')).toHaveValue(
      'last_name'
    );
    expect(within(dialog).getByLabelText('settings.sso.attributeEmail')).toHaveValue('');

    await fireEvent.input(within(dialog).getByLabelText('settings.sso.attributeEmail'), {
      target: { value: 'mail' },
    });
    await fireEvent.click(within(dialog).getByRole('button', { name: 'common.saveChanges' }));

    await waitFor(() => expect(ssoStore.updateProvider).toHaveBeenCalledOnce());
    const [id, payload] = ssoStore.updateProvider.mock.calls[0];
    expect(id).toBe(8);
    expect(JSON.parse(payload.attribute_mapping)).toEqual({
      email: 'mail',
      given_name: 'first_name',
      family_name: 'last_name',
    });
  });

  it('trims and omits blank mapping fields when creating a provider', async () => {
    ssoStore.createProvider.mockResolvedValue(undefined);

    render(SSOSettings);

    const addButtons = await screen.findAllByRole('button', {
      name: 'settings.sso.addProvider',
    });
    await fireEvent.click(addButtons[0]);
    const dialog = screen.getByRole('dialog');

    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.displayName/), {
      target: { value: 'Entra' },
    });
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.issuerUrl/), {
      target: { value: 'https://login.example.test/tenant' },
    });
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.clientId/), {
      target: { value: 'client-id' },
    });
    await fireEvent.input(within(dialog).getByLabelText(/settings\.sso\.clientSecret/), {
      target: { value: 'client-secret' },
    });
    await fireEvent.input(within(dialog).getByLabelText('settings.sso.attributeGivenName'), {
      target: { value: '  first_name  ' },
    });
    await fireEvent.click(
      within(dialog).getByRole('button', { name: 'settings.sso.createProvider' })
    );

    await waitFor(() => expect(ssoStore.createProvider).toHaveBeenCalledOnce());
    const payload = ssoStore.createProvider.mock.calls[0][0];
    expect(JSON.parse(payload.attribute_mapping)).toEqual({ given_name: 'first_name' });
  });

  it('sends an empty mapping object so clearing the fields persists', async () => {
    const provider = {
      id: 9,
      name: 'Entra',
      slug: 'entra',
      provider_type: 'oidc',
      enabled: true,
      is_default: true,
      issuer_url: 'https://login.example.test/tenant',
      client_id: 'client-id',
      auto_provision_users: false,
      require_verified_email: true,
      attribute_mapping: JSON.stringify({ given_name: 'first_name' }),
    };
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [provider] });
      return () => {};
    });
    ssoStore.updateProvider.mockResolvedValue(undefined);

    render(SSOSettings);

    await fireEvent.click(await screen.findByRole('button', { name: 'common.edit' }));
    const dialog = screen.getByRole('dialog');
    await fireEvent.input(within(dialog).getByLabelText('settings.sso.attributeGivenName'), {
      target: { value: '' },
    });
    await fireEvent.click(within(dialog).getByRole('button', { name: 'common.saveChanges' }));

    await waitFor(() => expect(ssoStore.updateProvider).toHaveBeenCalledOnce());
    const [, payload] = ssoStore.updateProvider.mock.calls[0];
    expect(payload.attribute_mapping).toBe('{}');
  });
});

describe('SSOSettings server base URL awareness', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ssoStore.loadProviders.mockResolvedValue(undefined);
    ssoStore.subscribe.mockImplementation((subscriber) => {
      subscriber({ adminProviders: [] });
      return () => {};
    });
  });

  afterEach(() => {
    delete window.__WINDSHIFT_BASE_URL__;
    delete window.__WINDSHIFT_BASE_URL_CONFIGURED__;
  });

  it('shows the server callback URL without a warning when BASE_URL is configured', async () => {
    window.__WINDSHIFT_BASE_URL__ = 'https://windshift.example.test';
    window.__WINDSHIFT_BASE_URL_CONFIGURED__ = true;

    render(SSOSettings);

    expect(screen.queryByTestId('sso-base-url-warning')).not.toBeInTheDocument();

    const addButtons = await screen.findAllByRole('button', {
      name: 'settings.sso.addProvider',
    });
    await fireEvent.click(addButtons[0]);
    const dialog = screen.getByRole('dialog');

    expect(within(dialog).getByTestId('sso-callback-url')).toHaveTextContent(
      'https://windshift.example.test/api/sso/callback/slug'
    );
    expect(within(dialog).queryByTestId('sso-callback-url-warning')).not.toBeInTheDocument();
  });

  it('warns and shows the fallback callback URL when BASE_URL is not configured', async () => {
    window.__WINDSHIFT_BASE_URL__ = 'http://localhost:8080';
    window.__WINDSHIFT_BASE_URL_CONFIGURED__ = false;

    render(SSOSettings);

    expect(screen.getByTestId('sso-base-url-warning')).toBeInTheDocument();

    const addButtons = await screen.findAllByRole('button', {
      name: 'settings.sso.addProvider',
    });
    await fireEvent.click(addButtons[0]);
    const dialog = screen.getByRole('dialog');

    expect(within(dialog).getByTestId('sso-callback-url-warning')).toBeInTheDocument();
    expect(within(dialog).getByTestId('sso-callback-url')).toHaveTextContent(
      'http://localhost:8080/api/sso/callback/slug'
    );
  });
});
