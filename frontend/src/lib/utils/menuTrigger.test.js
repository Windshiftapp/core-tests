import { afterEach, describe, expect, test } from 'vitest';
import { isMenuTriggerEvent } from './menuTrigger.js';

afterEach(() => {
  document.body.innerHTML = '';
});

describe('isMenuTriggerEvent', () => {
  test('matches the menu trigger and its descendants but not other targets', () => {
    document.body.innerHTML = `
      <button data-menu-trigger><span id="icon"></span></button>
      <button id="other"></button>
    `;

    expect(isMenuTriggerEvent({ target: document.querySelector('[data-menu-trigger]') })).toBe(true);
    expect(isMenuTriggerEvent({ target: document.getElementById('icon') })).toBe(true);
    expect(isMenuTriggerEvent({ target: document.getElementById('other') })).toBe(false);
    expect(isMenuTriggerEvent({ target: document.body })).toBe(false);
  });

  test('ignores a missing target', () => {
    expect(isMenuTriggerEvent({ target: null })).toBe(false);
  });
});
