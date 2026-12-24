import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { fetchAPI } from '../api/core.js';
import { errorToast } from '../stores/toasts.svelte.js';
import WorkspaceSCMSettings from './WorkspaceSCMSettings.svelte';

vi.mock('../api/core.js', async (importOriginal) => ({
  ...(await importOriginal()),
  fetchAPI: vi.fn(),
}));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key, i18n: { getLocale: () => 'en' } }));
vi.mock('../stores/toasts.svelte.js', () => ({ successToast: vi.fn(), errorToast: vi.fn() }));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const provider = { id: 3, name: 'Forgejo', provider_type: 'gitea', auth_method: 'pat' };
const connection = { id: 12, provider_name: provider.name, provider_type: provider.provider_type };

it('sets a workspace token for Issue Sync even when the provider PAT authenticates browsing', async () => {
  fetchAPI
    .mockResolvedValueOnce([{ ...provider, is_connected: true }])
    .mockResolvedValueOnce([
      {
        ...connection,
        auth_status: { auth_method: 'pat', has_provider_pat: true, is_authenticated: true },
      },
      { id: 13, provider_name: 'OAuth', auth_status: { auth_method: 'oauth' } },
      { id: 14, provider_name: 'App', auth_status: { auth_method: 'github_app' } },
    ])
    .mockResolvedValueOnce({ status: 'ok' });
  render(WorkspaceSCMSettings, { workspaceId: 7 });

  await screen.findByTestId('scm-connection-12');
  expect(screen.queryByTestId('scm-workspace-token-13')).toBeNull();
  expect(screen.queryByTestId('scm-workspace-token-14')).toBeNull();
  const edit = screen.getByTestId('scm-workspace-token-12');
  expect(edit.textContent).toContain('scmSettings.setWorkspaceToken');
  await fireEvent.click(edit);
  const input = screen.getByTestId('scm-workspace-token-input');
  expect(input.type).toBe('password');
  await fireEvent.input(input, { target: { value: '   ' } });
  expect(screen.getByTestId('dialog-confirm').disabled).toBe(true);
  await fireEvent.input(input, { target: { value: ' workspace-secret ' } });
  await fireEvent.click(screen.getByTestId('dialog-confirm'));

  expect(fetchAPI).toHaveBeenLastCalledWith('/workspaces/7/scm-connections/12/auth/pat', {
    method: 'POST',
    body: JSON.stringify({ personal_access_token: 'workspace-secret' }),
  });
  await waitFor(() => expect(edit.textContent).toContain('scmSettings.replaceWorkspaceToken'));
  expect(screen.queryByTestId('scm-workspace-token-input')).toBeNull();
  await fireEvent.click(edit);
  expect(screen.getByTestId('scm-workspace-token-input').value).toBe('');
});

it('offers a token immediately after connecting and handles a denied save without marking it set', async () => {
  fetchAPI
    .mockResolvedValueOnce([provider])
    .mockResolvedValueOnce([])
    .mockResolvedValueOnce(connection)
    .mockRejectedValueOnce(Object.assign(new Error('Forbidden'), { status: 403 }));
  render(WorkspaceSCMSettings, { workspaceId: 7 });
  await fireEvent.click(await screen.findByTestId('scm-connect-3'));
  const edit = await screen.findByTestId('scm-workspace-token-12');
  await fireEvent.click(edit);
  const input = screen.getByTestId('scm-workspace-token-input');
  await fireEvent.input(input, { target: { value: 'denied-secret' } });
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  await waitFor(() => expect(errorToast).toHaveBeenCalledWith('scmSettings.workspaceTokenFailed'));
  expect(edit.textContent).toContain('scmSettings.setWorkspaceToken');
  await fireEvent.click(screen.getByTestId('dialog-cancel'));
  await fireEvent.click(edit);
  expect(screen.getByTestId('scm-workspace-token-input').value).toBe('');
});
