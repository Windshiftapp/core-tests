import { expect, it } from 'vitest';
import { getDisplayString, matchesShortcut } from './keyboardShortcuts.js';

it.each([{}, { key: null }, { key: 27 }, { key: '' }])(
  'ignores an incomplete shortcut %j for both matching and hints',
  (shortcut) => {
    expect(matchesShortcut(new KeyboardEvent('keydown', { key: 'Escape' }), shortcut)).toBe(false);
    expect(getDisplayString(shortcut)).toBe('');
  }
);

it('does not treat two absent keys as a match', () => {
  expect(matchesShortcut(new Event('keydown'), {})).toBe(false);
  expect(matchesShortcut(new KeyboardEvent('keydown'), { key: '' })).toBe(false);
});
