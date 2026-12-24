import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import en from '../locales/en/misc.js';

const { setup, scmProviders, workspaceSCM } = vi.hoisted(() => ({
  setup: {
    complete: vi.fn(),
    getWizardState: vi.fn(),
    updateWizardState: vi.fn(),
    createWizardWorkspace: vi.fn(),
  },
  scmProviders: {
    getProviderRepositories: vi.fn(),
    startGitHubAppManifest: vi.fn(),
    startGitHubAppInstall: vi.fn(),
  },
  workspaceSCM: {
    createConnection: vi.fn(),
    getConnections: vi.fn(),
    getLinkedRepos: vi.fn(),
    getWebhookConfig: vi.fn(),
    linkRepo: vi.fn(),
    rotateWebhookSecret: vi.fn(),
  },
}));

vi.mock('../api/admin.js', () => ({ setup }));
vi.mock('../api/scm.js', () => ({ scmProviders, workspaceSCM }));
vi.mock('../stores/brand.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  brandStore: { siteTitle: 'Windshift' },
}));
vi.mock('../stores/toasts.svelte.js', () => ({ surfaceError: vi.fn() }));
vi.mock('../stores/i18n.svelte.js', () => {
  const resolve = (key) => key.split('.').reduce((value, part) => value?.[part], en) ?? key;
  return {
    i18n: { locale: 'en', setLocale: vi.fn() },
    SUPPORTED_LOCALES: [{ code: 'en', name: 'English' }],
    t: (key, params = {}) =>
      String(resolve(key)).replace(/\{(\w+)\}/g, (_, name) => String(params[name] ?? '')),
  };
});

import WelcomeAssistant from './WelcomeAssistant.svelte';

function setWorkspaceStep(overrides = {}) {
  setup.getWizardState.mockResolvedValue({
    pending: true,
    step: 'workspace',
    repository_ids: [],
    repository_ids_set: true,
    github_provider: {
      id: 1,
      name: 'GitHub',
      installed: true,
      github_app_id: '123',
      html_url: 'https://github.com/apps/x',
    },
    ...overrides,
  });
}

async function renderWorkspaceStep() {
  render(WelcomeAssistant, { continuation: true, resumeStep: 5 });
  await screen.findByTestId('setup-workspace-heading');
  await fireEvent.input(document.querySelector('#workspace-name'), {
    target: { value: 'Platform' },
  });
  await fireEvent.input(document.querySelector('#workspace-key'), { target: { value: 'PLAT' } });
}

describe('WelcomeAssistant continuation', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setup.getWizardState.mockReset();
    scmProviders.getProviderRepositories.mockReset();
    setup.updateWizardState.mockResolvedValue({ success: true });
    workspaceSCM.createConnection.mockResolvedValue({ id: 1 });
    workspaceSCM.getLinkedRepos.mockResolvedValue([]);
    workspaceSCM.getWebhookConfig.mockResolvedValue({ configured: false });
    workspaceSCM.linkRepo.mockResolvedValue({ id: 1 });
    workspaceSCM.rotateWebhookSecret.mockResolvedValue({ configured: true });
    setup.createWizardWorkspace.mockResolvedValue({ id: 9 });
  });
  afterEach(cleanup);

  it('uses the state passed by the app and blocks finish when saved repositories cannot be loaded', async () => {
    const initialState = {
      pending: true,
      step: 'workspace',
      repository_ids: ['42'],
      repository_ids_set: true,
      github_provider: {
        id: 1,
        name: 'GitHub',
        installed: true,
        github_app_id: '123',
        html_url: 'https://github.com/apps/x',
      },
    };
    setup.getWizardState.mockRejectedValue(new Error('second read failed'));
    scmProviders.getProviderRepositories.mockRejectedValue(new Error('listing failed'));

    render(WelcomeAssistant, {
      continuation: true,
      resumeStep: 5,
      initialWizardState: initialState,
    });
    await screen.findByTestId('setup-workspace-heading');
    await waitFor(() =>
      expect(screen.getByTestId('setup-unresolved-repositories')).toBeInTheDocument()
    );
    await fireEvent.input(document.querySelector('#workspace-name'), {
      target: { value: 'Platform' },
    });
    await fireEvent.input(document.querySelector('#workspace-key'), { target: { value: 'PLAT' } });
    await fireEvent.click(screen.getByTestId('setup-complete'));

    expect(setup.createWizardWorkspace).not.toHaveBeenCalled();
    expect(setup.getWizardState).not.toHaveBeenCalled();
    expect(setup.updateWizardState).not.toHaveBeenCalledWith('done', expect.anything());
  });

  it('blocks finish when the wizard state itself cannot be loaded', async () => {
    setup.getWizardState.mockRejectedValue(new Error('state failed'));
    scmProviders.getProviderRepositories.mockResolvedValue({ repositories: [] });

    render(WelcomeAssistant, { continuation: true, resumeStep: 5 });
    await screen.findByTestId('setup-state-load-failed');
    await fireEvent.input(document.querySelector('#workspace-name'), {
      target: { value: 'Platform' },
    });
    await fireEvent.input(document.querySelector('#workspace-key'), { target: { value: 'PLAT' } });
    await fireEvent.click(screen.getByTestId('setup-complete'));

    expect(setup.createWizardWorkspace).not.toHaveBeenCalled();
    expect(setup.updateWizardState).not.toHaveBeenCalledWith('done', expect.anything());
  });

  it('loads a second page and persists a repository selected from it', async () => {
    setup.getWizardState.mockResolvedValue({
      pending: true,
      step: 'source_control',
      repository_ids: [],
      repository_ids_set: true,
      github_provider: {
        id: 1,
        name: 'GitHub',
        installed: true,
        github_app_id: '123',
        html_url: 'https://github.com/apps/x',
      },
    });
    const firstPage = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      name: `repo-${index + 1}`,
      full_name: `acme/repo-${index + 1}`,
      default_branch: 'main',
      url: `https://github.com/acme/repo-${index + 1}`,
    }));
    const secondPage = [
      {
        id: 101,
        name: 'repo-101',
        full_name: 'acme/repo-101',
        default_branch: 'main',
        url: 'https://github.com/acme/repo-101',
      },
    ];
    scmProviders.getProviderRepositories
      .mockResolvedValueOnce({ repositories: firstPage })
      .mockResolvedValueOnce({ repositories: secondPage });

    render(WelcomeAssistant, { continuation: true, resumeStep: 4 });
    await screen.findByTestId('setup-source-control-heading');
    await waitFor(() => expect(scmProviders.getProviderRepositories).toHaveBeenCalled());
    await screen.findByText('acme/repo-1');
    await waitFor(() => expect(screen.getByTestId('setup-load-more-repos')).toBeInTheDocument());
    await fireEvent.click(screen.getByTestId('setup-load-more-repos'));
    const repoLabel = (await screen.findByText('acme/repo-101')).closest('label');
    await fireEvent.click(within(repoLabel).getByRole('checkbox'));
    await fireEvent.click(screen.getByTestId('setup-next'));

    await waitFor(() => expect(setup.updateWizardState).toHaveBeenCalledWith('workspace', ['101']));
  });

  it('finishes without attaching repositories to an unrelated duplicate workspace', async () => {
    setWorkspaceStep({
      repository_ids: ['42'],
      github_provider: {
        id: 1,
        name: 'GitHub',
        installed: true,
        github_app_id: '123',
        html_url: 'https://github.com/apps/x',
      },
    });
    scmProviders.getProviderRepositories.mockResolvedValue({
      repositories: [
        {
          id: 42,
          name: 'repo-42',
          full_name: 'acme/repo-42',
          default_branch: 'main',
          url: 'https://github.com/acme/repo-42',
        },
      ],
    });
    setup.createWizardWorkspace.mockRejectedValue(new Error('workspace key already exists'));

    await renderWorkspaceStep();
    await fireEvent.click(screen.getByTestId('setup-complete'));

    await waitFor(() => expect(setup.createWizardWorkspace).toHaveBeenCalled());
    expect(workspaceSCM.linkRepo).not.toHaveBeenCalled();
    expect(setup.updateWizardState).not.toHaveBeenCalledWith('done');
  });

  it('registers a missing hook for an already-linked repository on resume', async () => {
    setWorkspaceStep({
      workspace_id: 9,
      repository_ids: ['42'],
      github_provider: {
        id: 1,
        name: 'GitHub',
        installed: true,
        github_app_id: '123',
        html_url: 'https://github.com/apps/x',
      },
    });
    scmProviders.getProviderRepositories.mockResolvedValue({
      repositories: [
        {
          id: 42,
          name: 'repo-42',
          full_name: 'acme/repo-42',
          default_branch: 'main',
          url: 'https://github.com/acme/repo-42',
        },
      ],
    });
    workspaceSCM.getLinkedRepos.mockResolvedValue([{ id: 55, repository_external_id: '42' }]);
    workspaceSCM.getWebhookConfig.mockResolvedValue({ configured: false, managed: true });

    await renderWorkspaceStep();
    await fireEvent.click(screen.getByTestId('setup-complete'));

    await waitFor(() => expect(workspaceSCM.rotateWebhookSecret).toHaveBeenCalledWith(55));
    expect(workspaceSCM.linkRepo).not.toHaveBeenCalled();
  });

  it('keeps a working hook for an already-linked repository on resume', async () => {
    setWorkspaceStep({
      workspace_id: 9,
      repository_ids: ['42'],
      github_provider: {
        id: 1,
        name: 'GitHub',
        installed: true,
        github_app_id: '123',
        html_url: 'https://github.com/apps/x',
      },
    });
    scmProviders.getProviderRepositories.mockResolvedValue({
      repositories: [
        {
          id: 42,
          name: 'repo-42',
          full_name: 'acme/repo-42',
          default_branch: 'main',
          url: 'https://github.com/acme/repo-42',
        },
      ],
    });
    workspaceSCM.getLinkedRepos.mockResolvedValue([{ id: 55, repository_external_id: '42' }]);
    workspaceSCM.getWebhookConfig.mockResolvedValue({ configured: true, pending_cleanup: false });

    await renderWorkspaceStep();
    await fireEvent.click(screen.getByTestId('setup-complete'));

    await waitFor(() => expect(workspaceSCM.getWebhookConfig).toHaveBeenCalledWith(55));
    expect(workspaceSCM.rotateWebhookSecret).not.toHaveBeenCalled();
  });

  it('keeps setup pending when an already-linked error has no matching link', async () => {
    setWorkspaceStep({
      repository_ids: ['42'],
      github_provider: {
        id: 1,
        name: 'GitHub',
        installed: true,
        github_app_id: '123',
        html_url: 'https://github.com/apps/x',
      },
    });
    scmProviders.getProviderRepositories.mockResolvedValue({
      repositories: [
        {
          id: 42,
          name: 'repo-42',
          full_name: 'acme/repo-42',
          default_branch: 'main',
          url: 'https://github.com/acme/repo-42',
        },
      ],
    });
    workspaceSCM.getLinkedRepos.mockResolvedValue([]);
    workspaceSCM.linkRepo.mockRejectedValue(
      new Error('Failed to link repository. It may already be linked.')
    );

    await renderWorkspaceStep();
    await fireEvent.click(screen.getByTestId('setup-complete'));

    await waitFor(() => expect(workspaceSCM.linkRepo).toHaveBeenCalled());
    expect(setup.updateWizardState).not.toHaveBeenCalledWith('done');
    expect(workspaceSCM.rotateWebhookSecret).not.toHaveBeenCalled();
  });

  it('does not run the primary action when Enter activates Skip', async () => {
    setWorkspaceStep();
    scmProviders.getProviderRepositories.mockResolvedValue({ repositories: [] });

    await renderWorkspaceStep();
    const skip = screen.getByRole('button', { name: en.setup.skipForNow });
    skip.focus();
    await fireEvent.keyDown(skip, { key: 'Enter' });

    expect(setup.createWizardWorkspace).not.toHaveBeenCalled();
  });
});
