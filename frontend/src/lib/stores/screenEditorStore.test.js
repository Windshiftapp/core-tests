import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/configuration.js', () => ({
  screens: { getFields: vi.fn(), updateFields: vi.fn() },
  customFields: { getAll: vi.fn() },
}));

import { customFields, screens } from '../api/configuration.js';
import { SCREEN_FIELD_HINT_MAX_LENGTH } from '../utils/customFieldTypes.js';

const { screenEditorStore } = await import('./screenEditorStore.svelte.js');

describe('screenEditorStore required-field constraints', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    screenEditorStore.reset();
    screens.getFields.mockResolvedValue([]);
    screens.updateFields.mockResolvedValue([]);
    customFields.getAll.mockResolvedValue([]);
  });

  it('prevents enabling required for system fields create cannot satisfy', () => {
    screenEditorStore.screenFields = [
      { field_type: 'system', field_identifier: 'status', is_required: false },
    ];

    screenEditorStore.toggleFieldRequired(0);

    expect(screenEditorStore.screenFields[0].is_required).toBe(false);
  });

  it('allows clearing legacy invalid required flags', () => {
    screenEditorStore.screenFields = [
      { field_type: 'system', field_identifier: 'status', is_required: true },
    ];

    screenEditorStore.toggleFieldRequired(0);

    expect(screenEditorStore.screenFields[0].is_required).toBe(false);
  });

  it('allows required custom fields and renderable system fields', () => {
    screenEditorStore.screenFields = [
      { field_type: 'custom', field_identifier: '7', is_required: false },
      { field_type: 'system', field_identifier: 'story_points', is_required: false },
    ];

    screenEditorStore.toggleFieldRequired(0);
    screenEditorStore.toggleFieldRequired(1);

    expect(screenEditorStore.screenFields.map((field) => field.is_required)).toEqual([true, true]);
  });

  it('prevents enabling required for linking custom fields', () => {
    screenEditorStore.customFields = [{ id: 7, name: 'Blocks', field_type: 'linking' }];
    screenEditorStore.screenFields = [
      { field_type: 'custom', field_identifier: '7', is_required: false },
    ];

    screenEditorStore.toggleFieldRequired(0);

    expect(screenEditorStore.screenFields[0].is_required).toBe(false);
  });

  it('allows clearing a legacy required flag on a linking custom field', () => {
    screenEditorStore.customFields = [{ id: 7, name: 'Blocks', field_type: 'linking' }];
    screenEditorStore.screenFields = [
      { field_type: 'custom', field_identifier: '7', is_required: true },
    ];

    screenEditorStore.toggleFieldRequired(0);

    expect(screenEditorStore.screenFields[0].is_required).toBe(false);
  });

  it('auto-adds always-visible title, description, and status fields', async () => {
    screens.getFields.mockResolvedValue([
      { field_type: 'system', field_identifier: 'title', display_order: 0, is_required: true },
      { field_type: 'system', field_identifier: 'status', display_order: 1, is_required: false },
    ]);

    await screenEditorStore.startEditFields({ id: 12 });

    expect(screenEditorStore.screenFields.map((field) => field.field_identifier)).toEqual([
      'title',
      'description',
      'status',
    ]);
  });

  it('normalizes locked field required flags so status stays auto-managed on create', async () => {
    screens.getFields.mockResolvedValue([
      { field_type: 'system', field_identifier: 'title', display_order: 0, is_required: false },
      {
        field_type: 'system',
        field_identifier: 'description',
        display_order: 1,
        is_required: true,
      },
      { field_type: 'system', field_identifier: 'status', display_order: 2, is_required: true },
    ]);

    await screenEditorStore.startEditFields({ id: 12 });

    expect(screenEditorStore.screenFields.map((field) => field.is_required)).toEqual([
      true,
      false,
      false,
    ]);
  });

  it('prevents removing always-visible system fields', () => {
    screenEditorStore.screenFields = [
      { field_type: 'system', field_identifier: 'description', display_order: 0 },
      { field_type: 'system', field_identifier: 'priority', display_order: 1 },
    ];

    screenEditorStore.removeField(0);
    expect(screenEditorStore.screenFields.map((field) => field.field_identifier)).toEqual([
      'description',
      'priority',
    ]);

    screenEditorStore.removeField(1);
    expect(screenEditorStore.screenFields.map((field) => field.field_identifier)).toEqual([
      'description',
    ]);
  });

  it('excludes always-visible fields from the available field list', () => {
    const identifiers = screenEditorStore.availableFieldsFiltered
      .filter((field) => field.type === 'system')
      .map((field) => field.identifier);

    expect(identifiers).not.toContain('title');
    expect(identifiers).not.toContain('description');
    expect(identifiers).not.toContain('status');
  });
});

describe('screenEditorStore field hints', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    screenEditorStore.reset();
    screens.getFields.mockResolvedValue([]);
    screens.updateFields.mockResolvedValue([]);
    customFields.getAll.mockResolvedValue([]);
  });

  it('offers hints only for the description and free-text custom fields', () => {
    screenEditorStore.customFields = [
      { id: 1, field_type: 'text' },
      { id: 2, field_type: 'select' },
      { id: 3, field_type: 'richtext' },
    ];

    expect(
      screenEditorStore.canFieldHaveHint({ field_type: 'system', field_identifier: 'description' })
    ).toBe(true);
    expect(
      screenEditorStore.canFieldHaveHint({ field_type: 'system', field_identifier: 'title' })
    ).toBe(false);
    expect(
      screenEditorStore.canFieldHaveHint({ field_type: 'custom', field_identifier: '1' })
    ).toBe(true);
    expect(
      screenEditorStore.canFieldHaveHint({ field_type: 'custom', field_identifier: '3' })
    ).toBe(true);
    expect(
      screenEditorStore.canFieldHaveHint({ field_type: 'custom', field_identifier: '2' })
    ).toBe(false);
    // A missing definition cannot prove eligibility.
    expect(
      screenEditorStore.canFieldHaveHint({ field_type: 'custom', field_identifier: '99' })
    ).toBe(false);
  });

  it('stores a trimmed hint and keeps line breaks', () => {
    screenEditorStore.customFields = [{ id: 1, field_type: 'textarea' }];
    screenEditorStore.screenFields = [{ field_type: 'custom', field_identifier: '1' }];

    screenEditorStore.setFieldHint(0, '  Step one\r\nStep two  ');

    expect(screenEditorStore.screenFields[0].hint).toBe('Step one\nStep two');
  });

  it('caps a hint at the server limit without splitting code points', () => {
    screenEditorStore.customFields = [{ id: 1, field_type: 'text' }];
    screenEditorStore.screenFields = [{ field_type: 'custom', field_identifier: '1' }];

    screenEditorStore.setFieldHint(0, '😀'.repeat(300));

    const hint = screenEditorStore.screenFields[0].hint;
    expect(Array.from(hint)).toHaveLength(SCREEN_FIELD_HINT_MAX_LENGTH);
    expect(hint).toBe('😀'.repeat(SCREEN_FIELD_HINT_MAX_LENGTH));
  });

  it('refuses a new hint on an ineligible field but still allows clearing one', () => {
    screenEditorStore.customFields = [{ id: 2, field_type: 'select' }];
    screenEditorStore.screenFields = [
      { field_type: 'custom', field_identifier: '2', hint: 'Legacy hint' },
      { field_type: 'system', field_identifier: 'title', hint: 'Title hint' },
    ];

    screenEditorStore.setFieldHint(0, 'New hint');
    expect(screenEditorStore.screenFields[0].hint).toBe('Legacy hint');

    screenEditorStore.setFieldHint(0, '   ');
    expect(screenEditorStore.screenFields[0].hint).toBe('');

    screenEditorStore.setFieldHint(1, '');
    expect(screenEditorStore.screenFields[1].hint).toBe('');
  });
});
