import { describe, expect, it } from 'vitest';
import {
  BOARD_ONLY_CARD_FIELDS,
  BUILTIN_FIELDS,
  CARD_SELECTABLE_FIELDS,
  LIST_COLUMN_FIELDS,
  LIST_ONLY_FIELDS,
  SYSTEM_FIELDS,
  fieldsWithCapability,
  getBuiltinField,
  getSystemFieldName,
} from './fieldConfig.js';
import {
  ALWAYS_VISIBLE_SYSTEM_FIELDS,
  CREATE_AUTO_MANAGED_SYSTEM_FIELDS,
  CREATE_RENDERABLE_SYSTEM_FIELDS,
  isCreateSystemFieldRenderable,
} from '../utils/screenFields.js';

const CAPABILITY_OPERATIONS = ['write', 'condition', 'updateTrigger', 'itemSource'];

function identifiers(fields) {
  return fields.map((field) => field.identifier);
}

describe('built-in field catalog identity', () => {
  it('keeps identifiers and aliases owned by exactly one field', () => {
    const owners = new Map();
    for (const field of BUILTIN_FIELDS) {
      for (const name of [field.identifier, ...(field.aliases || [])]) {
        expect(owners.has(name), `${name} is owned by ${owners.get(name)} and ${field.identifier}`).toBe(
          false
        );
        owners.set(name, field.identifier);
      }
    }
  });

  it('resolves stable identities and legacy picker ids through aliases', () => {
    expect(getBuiltinField('dueDate')?.identifier).toBe('due_date');
    expect(getBuiltinField('status_id')?.identifier).toBe('status');
    expect(getBuiltinField('creator_id')?.identifier).toBe('reporter');
    expect(getBuiltinField('estimate_minutes')?.identifier).toBe('estimate');
    expect(getSystemFieldName('estimate_minutes')).toBe('Estimate');
    expect(getSystemFieldName('dueDate')).toBe('Due Date');
  });

  it('gives every operation capability a backend wire name', () => {
    for (const field of BUILTIN_FIELDS) {
      for (const operation of CAPABILITY_OPERATIONS) {
        const capability = field.capabilities?.[operation];
        if (capability === undefined) continue;
        expect(capability.fieldName, `${field.identifier}.${operation}`).toMatch(/^[a-z_]+$/);
      }
    }
  });
});

describe('built-in field capabilities', () => {
  it('offers exactly the backend-supported set_field targets', () => {
    expect(new Set(identifiers(fieldsWithCapability('write')))).toEqual(
      new Set([
        'title',
        'description',
        'status',
        'priority',
        'assignee',
        'reporter',
        'milestone',
        'iteration',
        'project',
        'parent',
        'story_points',
        'estimate',
        'due_date',
        'start_date',
        'end_date',
      ])
    );
  });

  it('keeps read-only, computed, and list-only fields out of write capabilities', () => {
    const writeIdentifiers = new Set(identifiers(fieldsWithCapability('write')));
    for (const identifier of [
      'key',
      'created_at',
      'updated_at',
      'time_in_status',
      'sla',
      'labels',
      'item_type',
      'open_child_count',
      'open_descendant_count',
    ]) {
      expect(writeIdentifiers.has(identifier), `${identifier} must not be writable`).toBe(false);
    }
  });

  it('offers label changes but not status changes to item-updated triggers', () => {
    const triggerFields = new Set(identifiers(fieldsWithCapability('updateTrigger')));
    expect(triggerFields.has('labels')).toBe(true);
    expect(triggerFields.has('status')).toBe(false);
    expect(triggerFields.has('priority')).toBe(true);
  });

  it('offers condition aggregates that the executor resolves', () => {
    expect(new Set(identifiers(fieldsWithCapability('condition')))).toContain('open_child_count');
    expect(new Set(identifiers(fieldsWithCapability('condition')))).toContain(
      'open_descendant_count'
    );
  });

  it('keeps persisted screen, card, and list-column identifiers stable', () => {
    expect(new Set(identifiers(SYSTEM_FIELDS))).toEqual(
      new Set([
        'key',
        'title',
        'description',
        'status',
        'priority',
        'assignee',
        'team',
        'milestone',
        'iteration',
        'due_date',
        'start_date',
        'end_date',
        'labels',
        'created_at',
        'project',
        'parent',
        'time_in_status',
        'story_points',
        'estimate',
      ])
    );
    expect(new Set(identifiers(CARD_SELECTABLE_FIELDS))).toEqual(
      new Set([
        'status',
        'priority',
        'milestone',
        'iteration',
        'due_date',
        'start_date',
        'end_date',
        'labels',
        'created_at',
        'project',
        'parent',
        'time_in_status',
        'story_points',
        'estimate',
        'sla',
      ])
    );
    expect(new Set(identifiers(LIST_COLUMN_FIELDS))).toEqual(
      new Set([
        'key',
        'title',
        'status',
        'priority',
        'assignee',
        'milestone',
        'iteration',
        'due_date',
        'start_date',
        'end_date',
        'created_at',
        'labels',
        'project',
        'story_points',
        'estimate',
        'updated_at',
      ])
    );
  });

  it('preserves board-only and list-only projections', () => {
    expect(identifiers(BOARD_ONLY_CARD_FIELDS)).toEqual(['sla']);
    expect(identifiers(LIST_ONLY_FIELDS)).toEqual(['updated_at']);
    expect(identifiers(CARD_SELECTABLE_FIELDS)).toContain('sla');
    expect(identifiers(CARD_SELECTABLE_FIELDS)).not.toContain('updated_at');
    expect(identifiers(LIST_COLUMN_FIELDS)).toContain('updated_at');
    expect(identifiers(LIST_COLUMN_FIELDS)).not.toContain('sla');
    expect(identifiers(SYSTEM_FIELDS)).not.toContain('sla');
    expect(identifiers(SYSTEM_FIELDS)).not.toContain('updated_at');
  });

  it('derives screen capabilities from the same catalog', () => {
    expect(ALWAYS_VISIBLE_SYSTEM_FIELDS).toEqual(['title', 'description', 'status']);
    expect([...CREATE_RENDERABLE_SYSTEM_FIELDS]).toEqual(
      expect.arrayContaining(['title', 'description', 'estimate', 'labels'])
    );
    expect(CREATE_RENDERABLE_SYSTEM_FIELDS.has('key')).toBe(false);
    expect(CREATE_RENDERABLE_SYSTEM_FIELDS.has('created_at')).toBe(false);
    expect(isCreateSystemFieldRenderable('estimate_minutes')).toBe(true);
    expect([...CREATE_AUTO_MANAGED_SYSTEM_FIELDS]).toEqual(
      expect.arrayContaining(['key', 'status', 'created_at', 'parent', 'time_in_status'])
    );
  });
});
