import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';

const { execute, analyze, invalidateWorkspaceConfiguration } = vi.hoisted(() => ({
  execute: vi.fn(),
  analyze: vi.fn(),
  invalidateWorkspaceConfiguration: vi.fn(),
}));
vi.mock('../api/configuration.js', () => ({
  configurationSets: {
    executeComprehensiveMigration: execute,
    analyzeComprehensiveMigration: analyze,
  },
}));
vi.mock('../api/workflows.js', () => ({
  workflows: { get: vi.fn(async () => ({ transitions: [] })) },
}));
vi.mock('../stores/referenceDataInvalidation.js', () => ({ invalidateWorkspaceConfiguration }));

import MigrationAssistant from './MigrationAssistant.svelte';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.clearAllTimers();
  vi.useRealTimers();
});

test.each(['analyzed', 'preloaded'])(
  '%s combined wizard preserves source type IDs when types merge',
  async (mode) => {
    execute.mockResolvedValue({ success: true });
    const analysis = {
      old_config_set_id: 7,
      new_config_set_id: 8,
      affected_workspaces: [42],
      requires_migration: true,
      total_affected_items: 2,
      custom_field_migrations: [
        { field_id: 4, field_name: 'Existing', action: 'keep', item_count: 1 },
        {
          field_id: 5,
          field_name: 'Legacy default',
          action: 'add_default',
          requires_default: true,
        },
      ],
      item_type_migrations: [1, 2].map((id) => ({
        current_item_type_id: id,
        current_item_type_name: `Source ${id}`,
        suggested_item_type_id: 3,
        suggested_item_type_name: 'Target',
        requires_migration: true,
        item_count: 1,
        available_targets: [{ id: 3, name: 'Target' }],
      })),
      status_migrations: [1, 2].map((id) => ({
        current_status: 'Old',
        current_status_id: 10,
        item_type_id: id,
        suggested_status_id: 20 + id,
        requires_migration: true,
        item_count: 1,
      })),
    };
    analyze.mockResolvedValue(analysis);
    render(MigrationAssistant, {
      props: {
        isVisible: true,
        comprehensive: true,
        workspaceId: 42,
        targetConfigurationSet: { id: 8 },
        preloadedAnalysis: mode === 'preloaded' ? analysis : null,
      },
    });
    await waitFor(() => expect(screen.getByTestId('dialog-confirm')).toBeEnabled());
    await fireEvent.click(screen.getByTestId('migration-tab-fields'));
    expect(screen.getByText('Existing')).toBeInTheDocument();
    expect(screen.queryByPlaceholderText('Enter default value...')).not.toBeInTheDocument();
    await fireEvent.click(screen.getByTestId('migration-tab-status'));
    expect(screen.getByTestId('migration-tab-status')).toHaveAttribute('aria-selected', 'true');
    if (mode === 'preloaded') expect(analyze).not.toHaveBeenCalled();
    else expect(analyze).toHaveBeenCalledExactlyOnceWith(8, 42);
    vi.useFakeTimers();
    await fireEvent.click(screen.getByTestId('dialog-confirm'));
    expect(execute).toHaveBeenCalledExactlyOnceWith({
      old_configuration_set_id: 7,
      new_configuration_set_id: 8,
      workspace_ids: [42],
      attach_after_migration: true,
      item_type_mappings: [
        { from_item_type_id: 1, to_item_type_id: 3 },
        { from_item_type_id: 2, to_item_type_id: 3 },
      ],
      status_mappings: [1, 2].map((id) => ({
        from_status: 'Old',
        from_status_id: 10,
        item_type_id: id,
        to_status_id: 20 + id,
        item_count: 1,
      })),
      priority_mappings: [],
    });
  }
);

test('migration success invalidates each affected workspace', async () => {
  execute.mockResolvedValue({ success: true });
  const analysis = {
    old_config_set_id: 7,
    new_config_set_id: 8,
    affected_workspaces: [42, 43],
    requires_migration: true,
    total_affected_items: 0,
    item_type_migrations: [],
    status_migrations: [],
  };
  render(MigrationAssistant, {
    props: {
      isVisible: true,
      comprehensive: true,
      workspaceId: 42,
      targetConfigurationSet: { id: 8 },
      preloadedAnalysis: analysis,
    },
  });
  await waitFor(() => expect(screen.getByTestId('dialog-confirm')).toBeEnabled());
  vi.useFakeTimers();
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  await vi.advanceTimersByTimeAsync(0);

  expect(invalidateWorkspaceConfiguration).toHaveBeenCalledWith(42);
  expect(invalidateWorkspaceConfiguration).toHaveBeenCalledWith(43);
});
