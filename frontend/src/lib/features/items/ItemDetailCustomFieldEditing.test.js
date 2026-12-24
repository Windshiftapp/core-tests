import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { approvals } from '../../api/approvals.js';
import {
  itemIntegrationLinks,
  userIntegrations,
  zammadConnections,
  zammadTickets,
} from '../../api/integrations.js';
import { items } from '../../api/items.js';
import { itemSCMLinks } from '../../api/scm.js';
import { workspacesStore } from '../../stores/workspaces.svelte.js';

vi.mock('../sla/slaState.js', () => ({ getItemSLA: vi.fn(async () => []) }));
vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: {
    canEdit: () => true,
    canCreate: () => true,
    canDelete: () => true,
    canAdminWorkspace: () => true,
    hasPermission: () => true,
  },
}));

const { itemDetailStore } = await import('../../stores/itemDetailStore.svelte.js');
const { default: ItemDetailFieldRegions } = await import('./ItemDetailFieldRegions.svelte');
const { default: ItemDetailMainFieldEditor } = await import('./ItemDetailMainFieldEditor.svelte');

const item = {
  id: 42,
  workspace_id: 9,
  custom_field_values: { 1: 'sidebar value', 2: 'main value' },
};
const screenFields = [
  {
    field_type: 'custom',
    field_identifier: '1',
    placement: 'sidebar',
    is_required: false,
    hint: '',
  },
  {
    field_type: 'custom',
    field_identifier: '2',
    placement: 'main',
    is_required: false,
    hint: '',
  },
];
const customFieldDefinitions = [
  { id: 1, name: 'Sidebar field', field_type: 'text', options: '', description: '' },
  { id: 2, name: 'Main field', field_type: 'text', options: '', description: '' },
];

function renderFields() {
  return render(ItemDetailFieldRegions, {
    props: {
      item,
      workspace: { id: 9 },
      workspaceScreenFields: screenFields,
      customFieldDefinitions,
      onsaveField: vi.fn(),
    },
  });
}

beforeEach(() => {
  itemDetailStore.reset();
  itemDetailStore.item = item;
  itemDetailStore.workspace = { id: 9 };
  itemDetailStore.customFieldDefinitions = customFieldDefinitions;
  itemDetailStore.workspaceScreenFields = screenFields;

  vi.spyOn(approvals, 'forItem').mockResolvedValue([]);
  vi.spyOn(itemSCMLinks, 'getConnectionStatus').mockResolvedValue({ has_repositories: false });
  vi.spyOn(userIntegrations, 'getAvailableProviders').mockResolvedValue([]);
  vi.spyOn(itemIntegrationLinks, 'get').mockResolvedValue([]);
  vi.spyOn(zammadConnections, 'forWorkspace').mockResolvedValue([]);
  vi.spyOn(zammadTickets, 'forItem').mockResolvedValue([]);
  vi.spyOn(workspacesStore, 'loadPersonalWorkspace').mockResolvedValue(null);
  vi.spyOn(workspacesStore, 'subscribe').mockImplementation((run) => {
    run({ personalWorkspace: { id: 10 } });
    return () => {};
  });
  vi.spyOn(items, 'getPersonalTasks').mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  itemDetailStore.reset();
});

describe('item detail custom-field editor ownership', () => {
  it('blocks an over-limit main-column draft and saves the corrected text', async () => {
    const onsave = vi.fn();
    render(ItemDetailMainFieldEditor, {
      props: {
        field: { id: 2, name: 'Notes', field_type: 'textarea', options: { max_length: 3 } },
        onsave,
      },
    });
    const input = screen.getByTestId('item-main-custom-field-input-2');
    const save = screen.getByTestId('item-main-custom-field-save-2');
    await fireEvent.input(input, { target: { value: 'a\n😀x' } });
    expect(save).toBeDisabled();
    expect(screen.getByRole('alert')).toHaveTextContent('validation.maxLength');
    await fireEvent.input(input, { target: { value: 'a\n😀' } });
    expect(save).toBeEnabled();
    await fireEvent.click(save);
    expect(onsave).toHaveBeenCalledExactlyOnceWith('a\n😀');
  });

  it('ends sidebar edits on an outside click while a main-column draft stays open', async () => {
    renderFields();

    await fireEvent.click(screen.getByTestId('item-main-custom-field-edit-2'));
    await fireEvent.click(screen.getByTestId('item-custom-field-edit-1'));
    expect(screen.getByTestId('custom-field-input-1')).toBeVisible();
    expect(screen.getByTestId('item-main-custom-field-input-2')).toBeVisible();

    await fireEvent.click(document.body);

    expect(screen.queryByTestId('custom-field-input-1')).not.toBeInTheDocument();
    expect(screen.getByTestId('item-main-custom-field-input-2')).toBeVisible();
    expect(itemDetailStore.editing.customFields.owners[1]).toBeUndefined();
    expect(itemDetailStore.editing.customFields.owners[2]).toBe('main');
  });

  it('keeps the main-column draft when a sidebar edit starts afterwards', async () => {
    renderFields();

    await fireEvent.click(screen.getByTestId('item-main-custom-field-edit-2'));
    await fireEvent.click(screen.getByTestId('item-custom-field-edit-1'));

    expect(screen.getByTestId('item-main-custom-field-input-2')).toBeVisible();
    expect(screen.getByTestId('custom-field-input-1')).toBeVisible();
    expect(itemDetailStore.editing.customFields.owners).toEqual({ 1: 'sidebar', 2: 'main' });
  });
});
