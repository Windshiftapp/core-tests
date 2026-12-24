import { describe, expect, test } from 'vitest';
import { customFieldPlaceholder, defaultCustomFieldValue, moneyFieldAmount, supportsMainColumnPlacement, supportsScreenHint } from './customFieldTypes.js';

describe('defaultCustomFieldValue', () => {
  test('array-valued types start as an empty array', () => {
    expect(defaultCustomFieldValue('multiselect')).toEqual([]);
    expect(defaultCustomFieldValue('multi_user')).toEqual([]);
    expect(defaultCustomFieldValue('multi_milestone')).toEqual([]);
  });

  test('scalar types start empty', () => {
    expect(defaultCustomFieldValue('milestone')).toBe('');
    expect(defaultCustomFieldValue('text')).toBe('');
    expect(defaultCustomFieldValue('money')).toBe('');
  });
});

describe('moneyFieldAmount', () => {
  test('reads the amount from a stored money object', () => {
    expect(moneyFieldAmount({ amount: 12.5, currency: 'CHF' })).toBe(12.5);
  });

  test('coerces a numeric string amount', () => {
    expect(moneyFieldAmount({ amount: '12.5', currency: 'CHF' })).toBe(12.5);
  });

  test('returns empty for a missing or non-numeric amount', () => {
    expect(moneyFieldAmount(null)).toBe('');
    expect(moneyFieldAmount('')).toBe('');
    expect(moneyFieldAmount({ currency: 'CHF' })).toBe('');
    expect(moneyFieldAmount({ amount: '', currency: 'CHF' })).toBe('');
    expect(moneyFieldAmount({ amount: 'abc', currency: 'CHF' })).toBe('');
  });
});

describe('supportsScreenHint', () => {
  test('only free-text custom field types can show a screen hint', () => {
    expect(supportsScreenHint('text')).toBe(true);
    expect(supportsScreenHint('textarea')).toBe(true);
    expect(supportsScreenHint('richtext')).toBe(true);
    expect(supportsScreenHint('select')).toBe(false);
    expect(supportsScreenHint('number')).toBe(false);
    expect(supportsScreenHint(undefined)).toBe(false);
  });
});

describe('customFieldPlaceholder', () => {
  const fallback = 'Enter risk';

  test('uses the screen hint for free-text types', () => {
    expect(customFieldPlaceholder({ field_type: 'text' }, '  Risk guidance  ', fallback)).toBe(
      'Risk guidance'
    );
    expect(customFieldPlaceholder({ field_type: 'richtext' }, 'Line one\nLine two', fallback)).toBe(
      'Line one\nLine two'
    );
  });

  test('falls back when the screen sets no hint', () => {
    expect(customFieldPlaceholder({ field_type: 'text' }, '', fallback)).toBe(fallback);
    expect(customFieldPlaceholder({ field_type: 'textarea' }, '   ', fallback)).toBe(fallback);
    expect(customFieldPlaceholder({ field_type: 'text' }, undefined, fallback)).toBe(fallback);
  });

  test('ignores hints on types without a free-text input', () => {
    expect(customFieldPlaceholder({ field_type: 'select' }, 'Pick one', fallback)).toBe(fallback);
    expect(customFieldPlaceholder({ field_type: 'number' }, 'Amount', fallback)).toBe(fallback);
    expect(customFieldPlaceholder(null, 'Orphan hint', fallback)).toBe(fallback);
  });
});

describe('supportsMainColumnPlacement', () => {
  test('treats every free-text type as main-column eligible', () => {
    expect(supportsMainColumnPlacement('text')).toBe(true);
    expect(supportsMainColumnPlacement('textarea')).toBe(true);
    expect(supportsMainColumnPlacement('richtext')).toBe(true);
    expect(supportsMainColumnPlacement('select')).toBe(false);
    expect(supportsMainColumnPlacement('number')).toBe(false);
    expect(supportsMainColumnPlacement('money')).toBe(false);
  });
});
