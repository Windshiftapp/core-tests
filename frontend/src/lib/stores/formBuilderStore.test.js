import { beforeEach, describe, expect, it, vi } from 'vitest';
import { requestTypes } from '../api/channels.js';

const { update } = vi.hoisted(() => ({ update: vi.fn() }));

vi.mock('../api/channels.js', () => ({
  requestTypes: {
        update,
      },
}));

const { formBuilderStore } = await import('./formBuilderStore.svelte.js');

describe('formBuilderStore save state', () => {
  beforeEach(() => {
    update.mockReset();
    update.mockResolvedValue({});
    formBuilderStore.reset();
    formBuilderStore.channelId = 3;
    formBuilderStore.showFieldEditor = true;
    formBuilderStore.editingForm = { id: 7, is_active: true };
    formBuilderStore.routingMeta = {
      name: 'Support',
      description: '',
      icon: 'FileText',
      color: '#14b8a6',
      workspace_id: 11,
      item_type_id: 4,
      title_template: '',
    };
    formBuilderStore.markBuilderSaved();
  });

  it('tracks routing edits and marks them saved after persistence', async () => {
    expect(formBuilderStore.hasUnsavedChanges).toBe(false);

    formBuilderStore.routingMeta.name = 'Customer support';
    expect(formBuilderStore.hasUnsavedChanges).toBe(true);

    await formBuilderStore.saveRoutingMetadata();

    expect(update).toHaveBeenCalledWith(3, 7, {
      name: 'Customer support',
      description: '',
      icon: 'FileText',
      color: '#14b8a6',
      item_type_id: 4,
      workspace_id: 11,
      title_template: '',
      is_active: true,
    });
    expect(formBuilderStore.hasUnsavedChanges).toBe(false);
  });

  it('persists the title template with routing metadata', async () => {
    formBuilderStore.routingMeta.title_template = 'Request from {{requester.name}}';

    await formBuilderStore.saveRoutingMetadata();

    expect(update).toHaveBeenCalledWith(
      3,
      7,
      expect.objectContaining({ title_template: 'Request from {{requester.name}}' })
    );
  });
});

describe('formBuilderStore title field', () => {
  beforeEach(() => {
    formBuilderStore.reset();
    formBuilderStore.editingForm = { id: 7 };
    formBuilderStore.formFields = [];
    formBuilderStore.routingMeta = {
      name: 'Support',
      description: '',
      icon: 'FileText',
      color: '#14b8a6',
      workspace_id: 11,
      item_type_id: 4,
      title_template: '',
    };
  });

  it('seeds a hidden title field when the form relies on a title template', () => {
    formBuilderStore.routingMeta.title_template = 'Request from {{requester.name}}';

    formBuilderStore.ensureTitleField();

    const title = formBuilderStore.titleField;
    expect(title?.field_identifier).toBe('title');
    expect(title?.is_hidden).toBe(true);
    expect(title?.is_required).toBe(true);
  });

  it('seeds a visible title field when no template is configured', () => {
    formBuilderStore.ensureTitleField();

    expect(formBuilderStore.titleField?.is_hidden).toBe(false);
  });

  it('keeps an existing title field untouched', () => {
    formBuilderStore.formFields = [
      { field_identifier: 'title', field_type: 'default', is_hidden: false, display_order: 0 },
    ];

    formBuilderStore.ensureTitleField();

    expect(formBuilderStore.formFields).toHaveLength(1);
  });

  it('blocks a hidden title without a default value', () => {
    formBuilderStore.formFields = [
      { field_identifier: 'title', field_type: 'default', is_hidden: true, display_order: 0 },
    ];

    expect(formBuilderStore.titleValidationError).toBeTruthy();

    formBuilderStore.routingMeta.title_template = 'Request';
    expect(formBuilderStore.titleValidationError).toBe('');
  });

  it('allows a visible title without a default value', () => {
    formBuilderStore.formFields = [
      { field_identifier: 'title', field_type: 'default', is_hidden: false, display_order: 0 },
    ];

    expect(formBuilderStore.titleValidationError).toBe('');
  });
});
