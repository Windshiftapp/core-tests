import { describe, expect, it } from 'vitest';
import {
  formatListAggregate,
  indexGroupReferences,
  listAggregateColumns,
  listGroupDisplay,
  listGroupOptions,
  serializeListGroupField,
} from './listGrouping.js';

const definitions = [
  { id: 11, name: 'Customer', field_type: 'select', options: { next_id: 2, items: [{ id: 1, label: 'Alice' }] } },
  { id: 12, name: 'Owner', field_type: 'user' },
  { id: 13, name: 'Components', field_type: 'asset', options: '{"multi":true}' },
  { id: 14, name: 'Component', field_type: 'asset' },
  { id: 15, name: 'Blocked', field_type: 'boolean' },
  { id: 16, name: 'Cost', field_type: 'money' },
  { id: 17, name: 'Milestone', field_type: 'milestone' },
  { id: 18, name: 'Members', field_type: 'multi_user' },
  { id: 19, name: 'Count', field_type: 'number' },
];

function display(option, key, item = {}, label = '') {
  const field = listGroupOptions(definitions).find((entry) => entry.value === option).field;
  return listGroupDisplay({ key, items: [item], label }, field, {
    catalogs: {
      assignee: new Map([[3, { id: 3, first_name: 'Ada', last_name: 'Lovelace' }]]),
      status: indexGroupReferences([{ id: 1, display_name: 'Open', color: 'green' }]),
    },
    definitions: indexGroupReferences(definitions),
    labels: { noValue: 'No value', yes: 'Yes', no: 'No' },
    assetLabel: (id) => id === '8' ? 'Bearing' : '',
  });
}

describe('list group headers', () => {
  it('offers supported fields with stable preference and API keys', () => {
    const options = listGroupOptions(definitions);
    expect(options.map(({field}) => serializeListGroupField(field))).toEqual([
      'system:status', 'system:priority', 'system:assignee', 'system:iteration',
      'system:project', 'system:item_type', 'custom:11', 'custom:12', 'custom:14',
      'custom:15', 'custom:17',
    ]);
    expect(serializeListGroupField(null)).toBe('');
  });

  it('uses the server key, localized catalogs and the first row as a fallback', () => {
    expect(display('system:status', '1')).toEqual({ label: 'Open', color: 'green' });
    expect(display('system:assignee', '3').label).toBe('Ada Lovelace');
    expect(display('system:assignee', '4', { assignee_name: 'Grace Hopper' }).label).toBe('Grace Hopper');
    expect(display('system:assignee', 'none')).toEqual({ label: 'No value', noValue: true });
    expect(display('custom:11', '1').label).toBe('Alice');
    expect(display('custom:12', '3').label).toBe('Ada Lovelace');
    expect(display('custom:15', 'false').label).toBe('No');
    expect(display('custom:17', '2', {}, 'Launch').label).toBe('Launch');
  });

  it.each([8, {id: 8}, [8]])('resolves the display label of asset %j', (asset) => {
    expect(display('custom:14', '8', { custom_field_values: { 14: asset } }).label).toBe('Bearing');
  });
});

describe('list summaries', () => {
  it('requests only the visible sum columns in their grid positions', () => {
    const columns = ['key', 'story_points', 'title', 'estimate', '11', '16', '19'].map((id) => ({
      field_type: Number(id) ? 'custom' : 'system', field_identifier: id,
    }));
    expect(listAggregateColumns(columns, definitions).map(({ index, fieldIdentifier, kind }) =>
      [index, fieldIdentifier, kind])).toEqual([
      [1, 'story_points', 'number'], [3, 'estimate', 'duration'],
      [5, '16', 'money'], [6, '19', 'number'],
    ]);
  });

  it('distinguishes zero from missing values and preserves decimal strings', () => {
    const formatter = new Intl.NumberFormat('en', {maximumFractionDigits: 20});
    const number = (amount) => formatListAggregate('number', [{ amount }], 'en', formatter);
    expect(number('0')).toBe('0');
    expect(number('0.0000000000001')).toBe('0.0000000000001');
    expect(number('1234567.0000001')).toBe('1,234,567.0000001');
    expect(formatListAggregate('number', undefined, 'en', formatter)).toBe('-');
    expect(formatListAggregate('duration', [{amount:'540'}], 'en', formatter)).toBe('1d 1h');
    expect(formatListAggregate('money', [
      {currency:'EUR', amount:'12.34'}, {currency:'USD', amount:'1'},
    ], 'en', formatter)).toBe('€12.34 + $1.00');
  });
});
