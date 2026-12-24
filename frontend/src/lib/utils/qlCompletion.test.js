import { describe, expect, test } from 'vitest';
import { QLBuilder } from './ql.js';
import {
  applyQlSuggestion,
  buildQlSuggestions,
  completionValues,
  getQlCompletionContext,
  resolveQlCompletionField,
  resolveQlFilterRow,
  validateFilterRow,
} from './qlCompletion.js';

const catalog = {
  logical_operators: ['AND', 'OR'],
  fields: [
    {
      name: 'milestone',
      label: 'milestone',
      aliases: ['milestoneName'],
      value_type: 'string',
      operators: ['=', '!=', 'IN', 'NOT IN'],
      value_help: {
        source: 'milestones',
        value_field: 'name',
      },
    },
    {
      name: 'status',
      label: 'status',
      aliases: [],
      value_type: 'string',
      operators: ['=', '!='],
    },
    {
      name: 'cfid_5',
      label: 'Customer impact',
      aliases: ['cf_Customer impact'],
      value_type: 'string',
      operators: ['='],
    },
  ],
};

test.each([
  ['parent', 'parents', 'key', 'OPS-9'],
  ['team', 'teams', 'name', 'Support Crew'],
])('keeps saved %s IDs exact when refreshing the catalog and adding a name', (name, source, valueField, readable) => {
  const fields = [{
    name, value_type: 'string', operators: ['IN'],
    value_help: { source, value_field: valueField },
  }];
  const saved = { field: { id: name, type: 'number' }, operator: 'IN', values: ['7', 12] };
  const row = resolveQlFilterRow({ fields }, saved);
  expect(row.invalid).toBe(false);
  expect(QLBuilder.buildFieldCondition(row)).toBe(`\`${name}\` IN (7, 12)`);
  expect(QLBuilder.buildFieldCondition({ ...row, values: [...row.values, readable] }))
    .toBe(`\`${name}\` IN (7, 12, "${readable}")`);
  const legacy = resolveQlFilterRow({ fields }, { ...saved, values: [], value: '7, 12' });
  expect(legacy.invalid).toBe(false);
  expect(legacy.values).toEqual(['7', '12']);
  expect(QLBuilder.buildFieldCondition(legacy)).toBe(`\`${name}\` IN (7, 12)`);
});

describe('QL completion', () => {
  test('offers every matching field without changing the query', () => {
    const query = 'mile';
    const context = getQlCompletionContext(query, query.length, catalog);
    const suggestions = buildQlSuggestions(context, catalog);

    expect(context).toMatchObject({ kind: 'field', fragment: 'mile', start: 0, end: 4 });
    expect(suggestions.map((suggestion) => suggestion.value)).toEqual(['milestone']);
    expect(query).toBe('mile');
  });

  test('offers all milestone values after equals and inserts only the selected value', () => {
    const query = 'status = "Open" AND milestone = ';
    const context = getQlCompletionContext(query, query.length, catalog);
    const values = [
      { value: 'Q1', label: 'Q1' },
      { value: 'Q2', label: 'Q2' },
      { value: 'Launch', label: 'Launch' },
    ];
    const suggestions = buildQlSuggestions(context, catalog, values);

    expect(context).toMatchObject({ kind: 'value', fragment: '' });
    expect(suggestions.map((suggestion) => suggestion.value)).toEqual(['Q1', 'Q2', 'Launch']);

    const selected = applyQlSuggestion(query, context, suggestions[1]);
    expect(selected.query).toBe('status = "Open" AND milestone = "Q2"');
  });

  test('filters values inside an unfinished quoted literal', () => {
    const query = 'milestone = "la';
    const context = getQlCompletionContext(query, query.length, catalog);
    const suggestions = buildQlSuggestions(context, catalog, [
      { value: 'Launch', label: 'Launch' },
      { value: 'Q1', label: 'Q1' },
    ]);

    expect(context).toMatchObject({ kind: 'value', fragment: 'la' });
    expect(suggestions.map((suggestion) => suggestion.value)).toEqual(['Launch']);
    expect(applyQlSuggestion(query, context, suggestions[0]).query).toBe('milestone = "Launch"');
  });

  test('matches custom fields by their display label', () => {
    const query = 'impact';
    const context = getQlCompletionContext(query, query.length, catalog);
    const suggestions = buildQlSuggestions(context, catalog);

    expect(suggestions).toHaveLength(1);
    expect(suggestions[0]).toMatchObject({ value: 'cfid_5', label: 'Customer impact' });
  });

  test('normalizes centralized value-help rows', () => {
    const values = completionValues(
      [
        { value: 4, label: 'Q4' },
        { value: 5, label: 'Q5' },
      ],
      { value_field: 'id' }
    );

    expect(values).toEqual([
      { value: 4, label: 'Q4' },
      { value: 5, label: 'Q5' },
    ]);
  });
});


describe('saved filter row resolution', () => {
  const resolutionCatalog = {
    fields: [
      {
        name: 'status',
        label: 'status',
        aliases: ['status_id'],
        value_type: 'string',
        operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      },
      {
        name: 'cfid_42',
        label: 'Status',
        aliases: ['cf_Status', 'custom.Status'],
        field_type: 'select',
        value_type: 'string',
        operators: ['=', '!=', 'IN', 'NOT IN'],
      },
      {
        name: 'requestType',
        label: 'requestType',
        aliases: ['request_type'],
        value_type: 'string',
        operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      },
      {
        name: 'assignee',
        label: 'assignee',
        aliases: ['assignee_id'],
        value_type: 'number',
        operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
        value_help: { source: 'users', value_field: 'id' },
      },
    ],
  };

  test('resolves an explicit custom-field id before a matching display label', () => {
    const resolved = resolveQlCompletionField(resolutionCatalog, {
      id: 'cfid_42',
      customFieldId: 42,
      name: 'Status',
      type: 'enum',
    });

    expect(resolved.id).toBe('cfid_42');
    expect(resolved.isCustom).toBe(true);
  });

  test('uses aliases before a display label', () => {
    const resolved = resolveQlCompletionField(resolutionCatalog, {
      id: 'cf_Status',
      name: 'Status',
      type: 'enum',
    });

    expect(resolved.id).toBe('cfid_42');
  });

  test('keeps an unsupported saved operator for an explicit repair', () => {
    const resolved = resolveQlFilterRow(resolutionCatalog, {
      field: {
        id: 'requestType',
        name: 'Request Type',
        type: 'text',
        completion: { operators: ['=', '!=', '~'] },
      },
      operator: '~',
      value: 'Support',
      values: [],
    });

    expect(resolved.field.completion.operators).not.toContain('~');
    expect(resolved.operator).toBe('~');
    expect(resolved.invalid).toBe(true);
    expect(resolved.invalidReason).toBe('operator_unsupported');
  });

  test('does not substitute a different field when an explicit id is missing', () => {
    const withoutCustomField = {
      fields: resolutionCatalog.fields.filter((field) => field.name !== 'cfid_42'),
    };
    const resolved = resolveQlFilterRow(withoutCustomField, {
      field: { id: 'cfid_42', customFieldId: 42, name: 'Status', type: 'enum' },
      operator: '=',
      value: 'Ready',
      values: [],
    });

    expect(resolved.field.id).toBe('cfid_42');
    expect(resolved.fieldUnavailable).toBe(true);
    expect(resolved.invalid).toBe(true);
    expect(resolved.invalidReason).toBe('field_unavailable');
  });

  test('keeps user rows on the picker type for named values', () => {
    const resolved = resolveQlCompletionField(resolutionCatalog, {
      id: 'assignee',
      name: 'Assignee',
      type: 'user',
    });

    expect(resolved.type).toBe('user');
    expect(resolved.valueType).toBe('number');
  });
});

describe('filter row validation', () => {
  const projectCatalog = {
    fields: [
      {
        name: 'projectId',
        label: 'Project ID',
        aliases: ['project_id'],
        value_type: 'number',
        operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
        value_help: { source: 'projects', value_field: 'id' },
      },
      {
        name: 'cfid_73',
        label: 'Risk',
        aliases: ['cf_Risk', 'custom.Risk'],
        field_type: 'text',
        value_type: 'string',
        operators: ['=', '!='],
      },
    ],
  };

  test('marks a field with no operand incomplete so it blocks apply', () => {
    const row = validateFilterRow({
      field: { id: 'title', type: 'text', completion: { operators: ['=', '!='] } },
      operator: '=',
      value: '',
      values: [],
    });

    expect(row.validationState).toBe('incomplete');
    expect(row.invalid).toBe(true);
    expect(row.invalidReason).toBe('value_required');
  });

  test('requires repair when restoring a row would change the operand meaning', () => {
    const row = resolveQlFilterRow(projectCatalog, {
      field: { id: 'projectId', name: 'Project ID', type: 'enum' },
      operator: '=',
      value: '7',
      values: [],
    });

    expect(row.field.valueType).toBe('number');
    expect(row.value).toBe('7');
    expect(row.invalid).toBe(true);
    expect(row.invalidReason).toBe('value_type_changed');
  });

  test('does not resolve a deleted custom field to another field with the same name', () => {
    const row = resolveQlFilterRow(projectCatalog, {
      field: { id: 'cf_Risk', customFieldId: 42, name: 'Risk', type: 'select' },
      operator: '=',
      value: 'high',
      values: [],
    });

    expect(row.field.id).toBe('cf_Risk');
    expect(row.fieldUnavailable).toBe(true);
    expect(row.invalid).toBe(true);
    expect(row.invalidReason).toBe('field_unavailable');
  });

  test('marks rows pending while the catalog is unavailable', () => {
    const row = resolveQlFilterRow(null, {
      field: { id: 'requestType' },
      operator: '~',
      value: 'Support',
      values: [],
    });

    expect(row.validationState).toBe('pending');
    expect(row.invalid).toBe(true);
  });

  test('keeps an outstanding meaning change across repeated resolution', () => {
    const first = resolveQlFilterRow(projectCatalog, {
      field: { id: 'projectId', name: 'Project ID', type: 'enum' },
      operator: '=',
      value: '7',
      values: [],
    });
    expect(first.invalidReason).toBe('value_type_changed');

    // Re-resolving the already-resolved row must not compare the new descriptor
    // with itself and clear the repair before the user replaces the operand.
    const second = resolveQlFilterRow(projectCatalog, first);
    expect(second.invalid).toBe(true);
    expect(second.invalidReason).toBe('value_type_changed');
  });

  test('keeps a row pending after an operand edit when the catalog is stale', () => {
    const pending = resolveQlFilterRow(null, {
      field: { id: 'requestType', type: 'text', completion: { operators: ['=', '!=', '~'] } },
      operator: '~',
      value: 'Support',
      values: [],
    });
    expect(pending.validationState).toBe('pending');

    // An operand edit preserves fieldStale, so the row stays pending until a
    // current catalog confirms the saved operator.
    const edited = validateFilterRow({ ...pending, value: 'Sales', invalidReason: null });
    expect(edited.validationState).toBe('pending');
    expect(edited.invalid).toBe(true);
  });

  test('preserves a meaning change through a pending catalog pass', () => {
    const online = resolveQlFilterRow(projectCatalog, {
      field: { id: 'projectId', name: 'Project ID', type: 'enum' },
      operator: '=',
      value: '7',
      values: [],
    });
    expect(online.invalidReason).toBe('value_type_changed');

    // Catalog unavailable: the row goes pending but must remember the repair.
    const offline = resolveQlFilterRow(null, online);
    expect(offline.validationState).toBe('pending');

    // Back online: the outstanding meaning change is still there.
    const restored = resolveQlFilterRow(projectCatalog, offline);
    expect(restored.invalid).toBe(true);
    expect(restored.invalidReason).toBe('value_type_changed');
  });

  test('does not flag an operand-free null check as a meaning change', () => {
    const row = resolveQlFilterRow(projectCatalog, {
      field: { id: 'projectId', name: 'Project ID', type: 'enum' },
      operator: 'IS NULL',
      value: '',
      values: [],
    });

    expect(row.invalid).toBe(false);
    expect(row.invalidReason).toBeNull();
  });

  test('treats a comma-only IN draft as missing an operand', () => {
    const row = validateFilterRow({
      field: { id: 'assignee', type: 'user', completion: { operators: ['IN'] } },
      operator: 'IN',
      value: ' , ',
      values: [],
    });

    expect(row.invalid).toBe(true);
    expect(row.invalidReason).toBe('value_required');
  });
});
