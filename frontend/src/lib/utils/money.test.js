import { describe, expect, it } from 'vitest';
import {
  DEFAULT_CURRENCY,
  currencyOptions,
  currencySymbol,
  formatHourlyRate,
  formatMoney,
  resolveDisplayCurrency,
} from './money.js';

describe('formatMoney', () => {
  it('formats an amount in the requested currency and locale', () => {
    expect(formatMoney(1234.5, 'USD', 'en')).toBe('$1,234.50');
  });

  it('renders an abbreviation-only currency such as CHF', () => {
    expect(formatMoney(1234.5, 'CHF', 'en')).toBe('CHF\u00A01,234.50');
  });

  it('falls back to USD for a malformed code', () => {
    expect(formatMoney(100, 'US', 'en')).toBe('$100.00');
  });

  it('falls back to USD when no currency is provided', () => {
    expect(formatMoney(100, undefined, 'en')).toBe('$100.00');
  });

  it('renders non-finite input as zero', () => {
    expect(formatMoney(Number.NaN, 'USD', 'en')).toBe('$0.00');
  });
});

describe('formatHourlyRate', () => {
  it('appends the hourly suffix to the formatted amount', () => {
    expect(formatHourlyRate(120, 'CHF', 'en')).toBe('CHF\u00A0120.00/hr');
  });
});

describe('resolveDisplayCurrency', () => {
  it('prefers an explicit currency over the instance default', () => {
    expect(resolveDisplayCurrency('CHF', 'EUR')).toBe('CHF');
  });

  it('normalizes the explicit code casing', () => {
    expect(resolveDisplayCurrency('chf', 'EUR')).toBe('CHF');
  });

  it('falls back to the instance currency when the value is empty', () => {
    expect(resolveDisplayCurrency('', 'EUR')).toBe('EUR');
  });

  it('falls back to the instance currency for a malformed code', () => {
    expect(resolveDisplayCurrency('US', 'EUR')).toBe('EUR');
  });

  it('falls back to USD when the instance currency is also unusable', () => {
    expect(resolveDisplayCurrency(undefined, undefined)).toBe(DEFAULT_CURRENCY);
  });
});

describe('currencySymbol', () => {
  it('returns the glyph for a symbol currency', () => {
    expect(currencySymbol('USD', 'en')).toBe('$');
  });

  it('returns the abbreviation for a currency without a glyph', () => {
    expect(currencySymbol('CHF', 'en')).toBe('CHF');
  });

  it('returns the fallback abbreviation for a malformed code', () => {
    expect(currencySymbol('nope', 'en')).toBe('$');
  });
});

describe('currencyOptions', () => {
  it('offers CHF by code and keeps its localized name as a search keyword', () => {
    expect(currencyOptions('en')).toContainEqual({ value: 'CHF', label: 'CHF', keywords: 'Swiss Franc' });
  });

  it('includes the default currency', () => {
    expect(currencyOptions('en').map((option) => option.value)).toContain(DEFAULT_CURRENCY);
  });

  it('returns codes in sorted order', () => {
    const values = currencyOptions('en').map((option) => option.value);
    expect(values).toEqual([...values].sort((a, b) => a.localeCompare(b)));
  });
});
