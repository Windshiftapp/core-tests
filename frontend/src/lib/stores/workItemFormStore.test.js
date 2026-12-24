import { get } from 'svelte/store';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { confirmDialog } from '../composables/useConfirm.js';
import { i18n } from './i18n.svelte.js';

const { itemTemplatesGetAll } = vi.hoisted(() => ({
  itemTemplatesGetAll: vi.fn(),
}));

vi.mock('../api/configuration.js', () => ({
  itemTemplates: { getAll: itemTemplatesGetAll },
}));

const { workItemFormStore } = await import('./workItemFormStore.svelte.js');

describe('workItemFormStore screen-field validation', () => {
  beforeAll(async () => {
    await i18n.setLocale('en');
  });

  it('ignores a template from the previous generation after reset and return to the same form scope', async () => {
    let finish;
    itemTemplatesGetAll.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    workItemFormStore.configSetLoadedForWorkspace = 2;
    const old = workItemFormStore.loadTemplatesForCurrentType();
    workItemFormStore.reset();
    workItemFormStore.formData.workspace_id = 2;
    workItemFormStore.formData.item_type_id = 5;
    workItemFormStore.configSetLoadedForWorkspace = 2;
    await workItemFormStore.loadTemplatesForCurrentType();
    finish([{ id: 7, mode: 'mandatory', description_body: 'Stale template' }]);
    await old;

    expect(workItemFormStore.formData.description).toBe('');
    expect(workItemFormStore.mandatoryTemplate).toBeNull();
    expect(workItemFormStore.templateOptions).toEqual([]);
    expect(workItemFormStore.templatesLoading).toBe(false);
  });

  beforeEach(() => {
    workItemFormStore.reset();
    workItemFormStore.selectedWorkspace = { id: 2 };
    workItemFormStore.formData.workspace_id = 2;
    workItemFormStore.formData.name = 'Test item';
    workItemFormStore.formData.item_type_id = 5;
    itemTemplatesGetAll.mockReset();
    itemTemplatesGetAll.mockResolvedValue([]);
  });

  it('defers template loading until the workspace config set is loaded', async () => {
    workItemFormStore.configSetLoadedForWorkspace = null;

    await workItemFormStore.loadTemplatesForCurrentType();
    expect(itemTemplatesGetAll).not.toHaveBeenCalled();

    workItemFormStore.configSetLoadedForWorkspace = 2;
    await workItemFormStore.loadTemplatesForCurrentType();
    expect(itemTemplatesGetAll).toHaveBeenCalledWith(
      2,
      { item_type_id: 5 },
      { signal: expect.any(AbortSignal) }
    );
  });

  it('protects a draft written before the first selection and ignores a stale confirmation', async () => {
    workItemFormStore.formData.description = 'Draft before choosing a template';
    workItemFormStore.templateOptions = [{ id: 9, name: 'Steps', description_body: 'Reproduce' }];
    const cancelled = workItemFormStore.applyTemplate(9);
    expect(get(confirmDialog).show).toBe(true);
    get(confirmDialog).onCancel();
    await cancelled;
    expect(workItemFormStore.selectedTemplateId).toBeNull();
    expect(workItemFormStore.formData.description).toBe('Draft before choosing a template');

    const stale = workItemFormStore.applyTemplate(9);
    workItemFormStore.resetForm();
    workItemFormStore.formData.description = 'New draft';
    get(confirmDialog).onConfirm();
    await stale;
    expect(workItemFormStore.selectedTemplateId).toBeNull();
    expect(workItemFormStore.formData.description).toBe('New draft');
  });

  it('validates required milestone against milestone_ids', () => {
    workItemFormStore.screenFields = [
      {
        field_type: 'system',
        field_identifier: 'milestone',
        is_required: true,
      },
    ];

    expect(workItemFormStore.validate()).toBe(false);
    expect(workItemFormStore.validationErrors).toEqual(['Milestone is required']);

    workItemFormStore.formData.milestone_ids = [10];

    expect(workItemFormStore.validate()).toBe(true);
  });

  it('resolves selected milestones when bound IDs are strings', () => {
    workItemFormStore.milestones = [
      { id: 10, name: '0.8.4' },
      { id: 11, name: '0.8.5' },
    ];
    workItemFormStore.formData.milestone_ids = ['10'];

    expect(workItemFormStore.selectedMilestones).toEqual([{ id: 10, name: '0.8.4' }]);
  });

  it('does not block create for auto-managed required system fields', () => {
    workItemFormStore.screenFields = [
      { field_type: 'system', field_identifier: 'status', is_required: true },
      {
        field_type: 'system',
        field_identifier: 'created_at',
        is_required: true,
      },
    ];

    expect(workItemFormStore.validate()).toBe(true);
  });

  it('validates required labels and includes them in the initial create payload', () => {
    workItemFormStore.screenFields = [
      { field_type: 'system', field_identifier: 'labels', is_required: true },
    ];

    expect(workItemFormStore.validate()).toBe(false);
    expect(workItemFormStore.validationErrors).toEqual(['Labels is required']);

    workItemFormStore.selectedLabels = [{ id: 5, name: 'UI' }];

    expect(workItemFormStore.validate()).toBe(true);
    expect(workItemFormStore.getFormData().label_ids).toEqual([5]);
  });

  it('treats an empty multiselect array as missing for a required field', () => {
    workItemFormStore.customFields = [{ id: 42, name: 'Regions', field_type: 'multiselect' }];
    workItemFormStore.screenFields = [
      { field_type: 'custom', field_identifier: '42', is_required: true },
    ];
    workItemFormStore.customFieldValues = { 42: [] };

    expect(workItemFormStore.validate()).toBe(false);
    expect(workItemFormStore.validationErrors).toEqual(['Regions is required']);

    workItemFormStore.customFieldValues = { 42: [7] };

    expect(workItemFormStore.validate()).toBe(true);
  });

  it('does not block create for a required linking custom field', () => {
    // Linking fields are never rendered, so they never reach customFields.
    workItemFormStore.customFields = [];
    workItemFormStore.screenFields = [
      { field_type: 'custom', field_identifier: '77', is_required: true },
    ];
    workItemFormStore.customFieldValues = { 77: '' };

    expect(workItemFormStore.validate()).toBe(true);
    expect(workItemFormStore.validationErrors).toEqual([]);
  });

  it('does not block on a required custom field whose definition is missing', () => {
    workItemFormStore.customFields = [];
    workItemFormStore.screenFields = [
      { field_type: 'custom', field_identifier: '99', is_required: true },
    ];
    workItemFormStore.customFieldValues = {};

    expect(workItemFormStore.validate()).toBe(true);
    expect(workItemFormStore.validationErrors).toEqual([]);
  });

  it('separates main-column long-form fields from the sidebar custom fields', () => {
    workItemFormStore.customFields = [
      { id: 1, name: 'Acceptance Criteria', field_type: 'richtext' },
      { id: 2, name: 'Testing Notes', field_type: 'textarea' },
      { id: 3, name: 'Risk', field_type: 'text' },
      { id: 4, name: 'Extra Notes', field_type: 'textarea' },
    ];
    workItemFormStore.screenFields = [
      { field_type: 'custom', field_identifier: '1', is_required: true, placement: 'main' },
      { field_type: 'custom', field_identifier: '2', placement: 'main' },
      { field_type: 'custom', field_identifier: '3', placement: 'sidebar' },
      { field_type: 'custom', field_identifier: '4', placement: 'sidebar' },
    ];

    // Main-column fields render under the description, always visible.
    expect(workItemFormStore.mainColumnCustomFields.map(({ field }) => field.id)).toEqual([1, 2]);
    // They are excluded from the optional and required sidebar sections.
    expect(workItemFormStore.nonRequiredCustomFields.map((field) => field.id)).toEqual([3, 4]);
    expect(workItemFormStore.requiredCustomFields.map((field) => field.id)).toEqual([]);

    // A required main-column field still blocks create.
    workItemFormStore.customFieldValues = { 1: '', 2: '', 3: '', 4: '' };
    expect(workItemFormStore.validate()).toBe(false);
    expect(workItemFormStore.validationErrors).toEqual(['Acceptance Criteria is required']);
  });

  it('submits newly renderable system fields in the create payload', () => {
    workItemFormStore.formData.iteration_id = 12;
    workItemFormStore.formData.project_id = 34;
    workItemFormStore.formData.story_points = '5.5';
    workItemFormStore.formData.estimate = '1d 2h 30m';
    workItemFormStore.formData.due_date = '2030-06-15';
    workItemFormStore.formData.start_date = '2030-06-01';
    workItemFormStore.formData.end_date = '2030-06-30';

    expect(workItemFormStore.getFormData()).toMatchObject({
      iteration_id: 12,
      project_id: 34,
      story_points: 5.5,
      estimate_minutes: 630,
      due_date: '2030-06-15T00:00:00.000Z',
      start_date: '2030-06-01T00:00:00.000Z',
      end_date: '2030-06-30T00:00:00.000Z',
    });
  });
});

describe('workItemFormStore defaults factory', () => {
  it('initializes from the same defaults factory that resetForm uses', () => {
    workItemFormStore.reset();
    workItemFormStore.availableItemTypes = [];
    const initial = JSON.parse(JSON.stringify(workItemFormStore.formData));

    workItemFormStore.formData.workspace_id = 1;
    workItemFormStore.formData.name = 'Changed';
    workItemFormStore.formData.label_names.push('UI');

    workItemFormStore.resetForm();

    expect(workItemFormStore.formData).toEqual(initial);
  });

  it('drops the previous workspace’s types until the next configuration resolves', () => {
    workItemFormStore.formData.workspace_id = 6;
    workItemFormStore.formData.item_type_id = 7;
    workItemFormStore.availableItemTypes = [{ id: 4 }, { id: 7 }];
    workItemFormStore.resetForm();

    expect(workItemFormStore.availableItemTypes).toEqual([]);
    expect(workItemFormStore.formData.item_type_id).toBeNull();
    expect(workItemFormStore.canSubmit).toBe(false);
  });

  it('keeps the initial item type unconditional when no types are loaded', () => {
    workItemFormStore.availableItemTypes = [];
    workItemFormStore.resetForm();

    expect(workItemFormStore.formData.item_type_id).toBeNull();
  });
});
