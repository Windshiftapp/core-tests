import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  update: vi.fn(),
  updateConfig: vi.fn(),
  toggle: vi.fn(),
  getAll: vi.fn(),
  intakesList: vi.fn(),
  intakesCreate: vi.fn(),
  intakesUpdate: vi.fn(),
  intakesDelete: vi.fn(),
  workspacesLoad: vi.fn(),
  errorToast: vi.fn(),
  successToast: vi.fn(),
  surfaceError: vi.fn(),
}));

function readable(value) {
  return {
    subscribe(run) {
      run(value);
      return () => {};
    },
  };
}

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../stores/permissions.svelte.js', () => ({ isSystemAdmin: readable(true) }));
vi.mock('../stores/channelCategories.js', () => ({ channelCategoriesStore: readable([]) }));
vi.mock('../stores/toasts.svelte.js', () => ({
  surfaceError: mocks.surfaceError,
  errorToast: mocks.errorToast,
  successToast: mocks.successToast,
}));
vi.mock('../stores/workspaces.svelte.js', () => ({
  workspacesStore: { load: mocks.workspacesLoad },
}));
vi.mock('../api/channels.js', () => ({
  channels: {
        update: mocks.update,
        updateConfig: mocks.updateConfig,
        toggle: mocks.toggle,
        getAll: mocks.getAll,
      },
  channelIntakes: {
        list: mocks.intakesList,
        create: mocks.intakesCreate,
        update: mocks.intakesUpdate,
        delete: mocks.intakesDelete,
      },
}));

import ChannelConfigModal from './ChannelConfigModal.svelte';
import { channelIntakes, channels } from '../api/channels.js';

const EMAIL_CHANNEL = {
  id: 5,
  name: 'Windshift Intake',
  type: 'email',
  direction: 'inbound',
  status: 'disabled',
  config: {
    email_auth_method: 'basic',
    imap_host: 'mail.windshift.dev',
    imap_port: 993,
    imap_encryption: 'ssl',
    imap_username: 'intake@windshift.dev',
  },
};

describe('ChannelConfigModal', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.update.mockResolvedValue({});
    mocks.updateConfig.mockResolvedValue({});
    mocks.getAll.mockResolvedValue([]);
    mocks.intakesList.mockResolvedValue([]);
    mocks.workspacesLoad.mockResolvedValue([]);
  });

  it.each([
    ['collections', [7], 'workspaces', []],
    ['workspaces', [7], 'workspaces', [7]],
    ['all', [], 'all', undefined],
  ])('saves %s webhook scope without expanding delivery', async (scope, ids, expected, selected) => {
    const channel = {
      id: 6,
      name: 'Outbound events',
      type: 'webhook',
      direction: 'outbound',
      status: 'disabled',
      config: {
        webhook_url: 'https://example.org/events',
        webhook_scope_type: scope,
        webhook_workspace_ids: ids,
      },
    };
    render(ChannelConfigModal, {
      props: { isOpen: true, channel, onClose: vi.fn(), onSave: vi.fn() },
    });

    const options = await screen.findAllByRole('radio');
    expect(options.filter((option) => option.checked).map((option) => option.value)).toEqual([
      expected,
    ]);
    await fireEvent.click(screen.getByTestId('dialog-confirm'));
    await waitFor(() => expect(mocks.updateConfig).toHaveBeenCalledTimes(1));
    const [, config] = mocks.updateConfig.mock.calls[0];
    expect(config.webhook_scope_type).toBe(expected);
    expect(config.webhook_workspace_ids).toEqual(selected);
    expect(config).not.toHaveProperty('webhook_collection_ids');
  });

  it('surfaces the server error when enabling an email channel without an intake', async () => {
    const error =
      'Email channel has no intake: add at least one intake (folder and target) before enabling';
    mocks.toggle.mockRejectedValue(new Error(error));

    render(ChannelConfigModal, {
      props: { isOpen: true, channel: EMAIL_CHANNEL, onClose: vi.fn(), onSave: vi.fn() },
    });

    await screen.findByTestId('channel-intake-list');

    const toggle = screen.getByRole('switch');
    await fireEvent.click(toggle);
    await fireEvent.click(screen.getByTestId('dialog-confirm'));

    expect(mocks.toggle).toHaveBeenCalledWith(EMAIL_CHANNEL.id);
    await waitFor(() =>
      expect(mocks.surfaceError).toHaveBeenCalledWith(
        expect.any(Error),
        expect.objectContaining({ message: `channel.failedToSave: ${error}` })
      )
    );
    expect(mocks.successToast).not.toHaveBeenCalled();
  });
});
