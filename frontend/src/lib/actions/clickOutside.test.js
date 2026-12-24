import { afterEach, describe, expect, it, vi } from 'vitest';
import { clickOutside } from './clickOutside.js';

afterEach(() => {
  document.body.replaceChildren();
});

describe('clickOutside', () => {
  it('keeps a click inside when its handler replaces the clicked element', () => {
    const node = document.createElement('div');
    const trigger = document.createElement('button');
    node.append(trigger);
    document.body.append(node);
    const listener = vi.fn();
    node.addEventListener('clickOutside', listener);
    trigger.addEventListener('click', () => trigger.remove());
    const action = clickOutside(node, { capture: false });
    try {
      trigger.click();
      expect(listener).not.toHaveBeenCalled();
      document.body.click();
      expect(listener).toHaveBeenCalledOnce();
    } finally {
      action.destroy();
    }
  });

  it.each(['aria-controls', 'aria-owns'])('keeps %s popups inside but dismisses for unrelated portals', (attribute) => {
    const node = document.createElement('div');
    const trigger = document.createElement('button');
    trigger.setAttribute(attribute, 'calendar secondary-popup');
    node.append(trigger);
    const popup = document.createElement('div');
    popup.id = 'calendar';
    const day = document.createElement('button');
    popup.append(day);
    const unrelated = document.createElement('button');
    document.body.append(node, popup, unrelated);
    const listener = vi.fn();
    node.addEventListener('clickOutside', listener);
    const action = clickOutside(node);
    try {
      day.click();
      expect(listener).not.toHaveBeenCalled();
      unrelated.click();
      expect(listener).toHaveBeenCalledOnce();
      popup.remove();
      document.body.click();
      expect(listener).toHaveBeenCalledTimes(2);
    } finally {
      action.destroy();
    }
  });

  it('dispatches only for outside clicks and removes its listener', () => {
    const node = document.createElement('div');
    const child = document.createElement('button');
    node.appendChild(child);
    document.body.appendChild(node);
    const listener = vi.fn();
    node.addEventListener('clickOutside', listener);
    const action = clickOutside(node);

    child.click();
    expect(listener).not.toHaveBeenCalled();
    document.body.click();
    expect(listener).toHaveBeenCalledOnce();

    action.destroy();
    document.body.click();
    expect(listener).toHaveBeenCalledOnce();
  });
});
