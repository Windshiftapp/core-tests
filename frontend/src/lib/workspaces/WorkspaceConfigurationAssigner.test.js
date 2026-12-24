import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// WI-2056: the assigner must not re-issue the workspace assignment after the
// comprehensive migration already swapped it atomically, and it must surface
// analysis failures instead of opening an unexecutable migration fallback.

const mocks = vi.hoisted(() => ({
  getAll: vi.fn(),
  analyzeComprehensiveMigration: vi.fn(),
  executeComprehensiveMigration: vi.fn(),
  assignToWorkspace: vi.fn(),
  errorToast: vi.fn(),
}));

vi.mock('../api/configuration.js', () => ({
  configurationSets: {
    getAll: mocks.getAll,
    analyzeComprehensiveMigration: mocks.analyzeComprehensiveMigration,
    executeComprehensiveMigration: mocks.executeComprehensiveMigration,
    assignToWorkspace: mocks.assignToWorkspace,
  },
}));

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

vi.mock('../stores/permissions.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  return { isSystemAdmin: writable(true) };
});

vi.mock('../stores/toasts.svelte.js', () => ({ errorToast: mocks.errorToast }));

vi.mock('../pickers/ConfigurationSetPicker.svelte', async () => ({
  default: (await import('./ConfigurationSetPickerStub.svelte')).default,
}));

vi.mock('../pages/MigrationAssistant.svelte', async () => ({
  default: (await import('./MigrationAssistantStub.svelte')).default,
}));

const { default: WorkspaceConfigurationAssigner } = await import(
  './WorkspaceConfigurationAssigner.svelte'
);

const workspaceId = '5';
const sourceSet = { id: 1, name: 'Source', workspace_ids: [5] };
const targetSet = { id: 2, name: 'Target', workspace_ids: [] };

beforeEach(() => {
  vi.clearAllMocks();
  mocks.getAll.mockResolvedValue({ configuration_sets: [sourceSet, targetSet] });
});

afterEach(cleanup);

describe('WorkspaceConfigurationAssigner migration flow', () => {
  it('reloads state and notifies the parent without re-assigning after a successful migration', async () => {
    mocks.analyzeComprehensiveMigration.mockResolvedValue({
      requires_migration: true,
      old_config_set_id: 1,
      new_config_set_id: 2,
      affected_workspaces: [5],
    });
    const onconfigurationChanged = vi.fn();

    render(WorkspaceConfigurationAssigner, {
      props: { workspaceId, onconfigurationChanged },
    });

    await fireEvent.click(await screen.findByTestId('config-set-option-2'));
    await screen.findByTestId('migration-assistant');

    await fireEvent.click(screen.getByTestId('migration-assistant-success'));

    await waitFor(() =>
      expect(onconfigurationChanged).toHaveBeenCalledWith({
        oldConfigSet: sourceSet,
        newConfigSet: targetSet,
      })
    );
    expect(mocks.assignToWorkspace).not.toHaveBeenCalled();
    expect(screen.queryByTestId('migration-assistant')).toBeNull();
  });

  it('surfaces an analysis failure instead of opening the migration assistant', async () => {
    const analysisError = Object.assign(new Error('Not found'), { status: 404 });
    mocks.analyzeComprehensiveMigration.mockRejectedValue(analysisError);

    render(WorkspaceConfigurationAssigner, {
      props: { workspaceId, onconfigurationChanged: vi.fn() },
    });

    await fireEvent.click(await screen.findByTestId('config-set-option-2'));

    await waitFor(() => expect(mocks.errorToast).toHaveBeenCalledWith('dialogs.alerts.failedToUpdate'));
    expect(screen.queryByTestId('migration-assistant')).toBeNull();
    expect(mocks.assignToWorkspace).not.toHaveBeenCalled();
  });

  it('assigns directly when the target needs no migration', async () => {
    mocks.analyzeComprehensiveMigration.mockResolvedValue({
      requires_migration: false,
      old_config_set_id: 1,
      new_config_set_id: 2,
      affected_workspaces: [5],
    });
    mocks.assignToWorkspace.mockResolvedValue({});
    const onconfigurationChanged = vi.fn();

    render(WorkspaceConfigurationAssigner, {
      props: { workspaceId, onconfigurationChanged },
    });

    await fireEvent.click(await screen.findByTestId('config-set-option-2'));

    await waitFor(() => expect(mocks.assignToWorkspace).toHaveBeenCalledWith(5, 2));
    expect(onconfigurationChanged).toHaveBeenCalledWith({
      oldConfigSet: sourceSet,
      newConfigSet: targetSet,
    });
  });
});
