import { expect, it } from 'vitest';
import { canUseDoubleSpaceShortcut } from './keyboardShortcuts.js';

it.each(['button', 'input', 'select', 'textarea', 'summary', 'a'])(
  'leaves Space on a native %s to its control',
  (tag) => {
    const control = document.createElement(tag);
    if (tag === 'a') control.setAttribute('href', '/example');
    const child = document.createElement('span');
    control.append(child);
    let eligible;
    child.addEventListener('keydown', (event) => (eligible = canUseDoubleSpaceShortcut(event)), {
      once: true,
    });
    child.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space', key: ' ' }));
    expect(eligible).toBe(false);
  }
);

it.each(['button', 'combobox', 'checkbox', 'tab', 'menuitem', 'dialog'])(
  'leaves Space inside the %s workflow alone',
  (role) => {
    const parent = document.createElement('div');
    parent.setAttribute('role', role);
    const child = document.createElement('span');
    parent.append(child);
    let eligible;
    child.addEventListener('keydown', (event) => (eligible = canUseDoubleSpaceShortcut(event)), {
      once: true,
    });
    child.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space', key: ' ' }));
    expect(eligible).toBe(false);
  }
);

it('still permits an unmodified Space on page content but rejects prevented, repeated or modified keys', () => {
  const target = document.createElement('div');
  const received = [];
  target.addEventListener('keydown', (event) => received.push(canUseDoubleSpaceShortcut(event)));
  target.dispatchEvent(new KeyboardEvent('keydown', { code: 'Space', key: ' ' }));
  for (const modifier of ['altKey', 'ctrlKey', 'metaKey', 'shiftKey', 'repeat']) {
    target.dispatchEvent(
      new KeyboardEvent('keydown', { code: 'Space', key: ' ', [modifier]: true })
    );
  }
  const prevented = new KeyboardEvent('keydown', { code: 'Space', key: ' ', cancelable: true });
  prevented.preventDefault();
  target.dispatchEvent(prevented);
  expect(received).toEqual([true, false, false, false, false, false, false]);
});
