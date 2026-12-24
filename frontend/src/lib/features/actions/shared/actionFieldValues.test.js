import { describe, expect, it } from 'vitest';
import { workspaceConditionOperators } from '../conditionOperators.js';
import { actionField, fieldReferenceLabel, fieldValueError } from './actionFieldValues.js';

const t = (key) => key;

describe('action field values', () => {
  it('distinguishes two assignees with the same full name and never resolves by label', () => {
    const items = ['pat', 'pat2'].map((username, id) => ({
      id: id + 1,
      first_name: 'Pat',
      last_name: 'Jones',
      username,
    }));
    const field = actionField({ field_name: 'parent.assignee_id' }, { users: { items, state: 'ready' } });
    expect(fieldReferenceLabel(field, 2, t)).toBe('Pat Jones (@pat2)');
    expect(fieldReferenceLabel(field, 3, t)).toContain('unavailableName');
    expect(workspaceConditionOperators(t, field).map((op) => op.value)).toEqual([
      'eq', 'ne', 'is_empty', 'is_not_empty',
    ]);
  });

  it('uses single-option membership for a multiselect and retains the saved legacy operator', () => {
    const field = actionField({ field_name: 'parent.custom_field_3' }, {
      customFields: { items: [{ customFieldId: 3, type: 'multiselect' }] },
    });
    const operators = workspaceConditionOperators(t, field);
    expect(operators.map((op) => op.value)).toEqual(['contains', 'not_contains', 'is_empty', 'is_not_empty']);
    expect(workspaceConditionOperators(t, field, 'eq').at(-1).value).toBe('eq');
    expect(fieldValueError({ operator: 'contains', value: '[1,2]' }, field, true, t)).toContain('invalidReference');
    expect(fieldValueError({ operator: 'is_empty', value: '' }, field, true, t)).toBe('');
    expect(fieldValueError({ value: '[1,2]' }, field, false, t)).toBe('');
  });

  it.each([
    ['priority_id', 'High', false],
    ['parent_id', 'LAB-1', false],
    ['parent_id', '14', true],
    ['assignee_id', '{{item.creator_id}}', true],
    ['assignee_id', '{{  }}', false],
    ['status_id', '', false],
    ['project_id', '', true],
    ['milestone_ids', '2, 12', true],
    ['milestone_ids', '[[1]]', false],
    ['due_date', '2026-02-29', false],
    ['due_date', 'null', true],
    ['due_date', '{{today+1d}}', true],
    ['title', 'High', true],
  ])('checks %s literal %s before save', (field_name, value, valid) => {
    const config = { field_name, value };
    expect(fieldValueError(config, actionField(config, {}), false, t) === '').toBe(valid);
  });
});
