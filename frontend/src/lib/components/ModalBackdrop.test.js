import { fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet, tick } from 'svelte';
import { afterEach, expect, test, vi } from 'vitest';
import ModalBackdrop from './ModalBackdrop.svelte';

const children = createRawSnippet(() => ({
  render: () =>
    '<div><button data-testid="first">First</button><button data-testid="last">Last</button></div>',
}));

afterEach(() => {
  document.body.innerHTML = '';
});

test.each(['click', 'escape'])('%s dismisses exactly once', async (gesture) => {
  const onclose = vi.fn();
  render(ModalBackdrop, { show: true, children, onclose });
  const dialog = document.querySelector('[role="dialog"]');
  if (gesture === 'click') await fireEvent.click(dialog);
  else await fireEvent.keyDown(dialog, { key: 'Escape' });
  expect(onclose).toHaveBeenCalledTimes(1);
  expect(dialog).not.toBeInTheDocument();
});

test.each(['click', 'escape'])('%s respects dismissal opt-out', async (gesture) => {
  const onclose = vi.fn();
  render(ModalBackdrop, {
    show: true,
    children,
    onclose,
    closeOnClick: false,
    closeOnEscape: false,
  });
  const dialog = document.querySelector('[role="dialog"]');
  if (gesture === 'click') await fireEvent.click(dialog);
  else await fireEvent.keyDown(dialog, { key: 'Escape' });
  expect(onclose).not.toHaveBeenCalled();
  expect(dialog).toBeInTheDocument();
});

test('handled Escape vetoes built-in close', async () => {
  const onclose = vi.fn();
  render(ModalBackdrop, {
    show: true,
    children,
    onclose,
    onKeydown: (event) => event.preventDefault(),
  });
  await fireEvent.keyDown(screen.getByTestId('first'), { key: 'Escape' });
  expect(onclose).not.toHaveBeenCalled();
});

test('unmount restores trigger without scrolling', async () => {
  const trigger = document.createElement('button');
  document.body.append(trigger);
  trigger.focus();
  const focus = vi.spyOn(trigger, 'focus');
  const view = render(ModalBackdrop, { show: true, children });
  await tick();
  view.unmount();
  await tick();
  expect(trigger).toHaveFocus();
  expect(focus).toHaveBeenLastCalledWith({ preventScroll: true });
});

test('initialFocus=false focuses only the container', async () => {
  render(ModalBackdrop, { show: true, children, initialFocus: false });
  await tick();
  expect(document.querySelector('[role="dialog"]')).toHaveFocus();
});

test('isolates new background content and restores previous aria state', async () => {
  const background = document.createElement('main');
  background.setAttribute('aria-hidden', 'false');
  document.body.append(background);
  const view = render(ModalBackdrop, { show: true, children, portal: true });
  await tick();
  expect(background).toHaveAttribute('inert');
  expect(background).toHaveAttribute('aria-hidden', 'true');
  const late = document.createElement('button');
  background.append(late);
  await tick();
  expect(late.closest('[inert]')).toBe(background);
  view.unmount();
  await tick();
  expect(background).not.toHaveAttribute('inert');
  expect(background).toHaveAttribute('aria-hidden', 'false');
});

test.each([false, true])('Tab wraps inside the primitive, backwards=%s', async (shiftKey) => {
  render(ModalBackdrop, { show: true, children });
  const start = screen.getByTestId(shiftKey ? 'first' : 'last');
  const end = screen.getByTestId(shiftKey ? 'last' : 'first');
  start.focus();
  await fireEvent.keyDown(start, { key: 'Tab', shiftKey });
  expect(end).toHaveFocus();
});

test('a dialog without controls keeps Tab on its container', async () => {
  render(ModalBackdrop, { show: true, ariaLabel: 'Loading' });
  const dialog = document.querySelector('[role="dialog"]');
  await fireEvent.keyDown(dialog, { key: 'Tab' });
  expect(dialog).toHaveFocus();
});

test('preferred initial focus skips hidden and disabled ancestors', async () => {
  render(ModalBackdrop, {
    show: true,
    initialFocus: '#hidden-field',
    children: createRawSnippet(() => ({
      render: () =>
        '<div><div hidden><input id="hidden-field" /></div><fieldset disabled><input /></fieldset><input data-testid="eligible" /></div>',
    })),
  });
  await tick();
  expect(screen.getByTestId('eligible')).toHaveFocus();
});

test('initial selector wins over the first control', async () => {
  render(ModalBackdrop, { show: true, initialFocus: '[data-testid="last"]', children });
  await tick();
  expect(screen.getByTestId('last')).toHaveFocus();
});

test('portal and additive presentation props reach the dialog root', () => {
  render(ModalBackdrop, {
    show: true,
    portal: true,
    class: 'custom-overlay',
    dataTestid: 'overlay',
    zIndex: null,
    ariaLabel: 'Preview',
    children,
  });
  const dialog = screen.getByTestId('overlay');
  expect(dialog.parentElement).toBe(document.body);
  expect(dialog).toHaveClass('custom-overlay');
  expect(dialog.style.zIndex).toBe('');
  expect(dialog).toHaveAccessibleName('Preview');
});

test('onBackdropClick runs before primitive dismissal', async () => {
  const order = [];
  render(ModalBackdrop, {
    show: true,
    children,
    onBackdropClick: () => order.push('backdrop'),
    onclose: () => order.push('close'),
  });
  await fireEvent.click(document.querySelector('[role="dialog"]'));
  expect(order).toEqual(['backdrop', 'close']);
});

test('external focus policy still traps and restores after a persistent close', async () => {
  const trigger = document.createElement('button');
  document.body.append(trigger);
  trigger.focus();
  const view = render(ModalBackdrop, { show: true, focusOnOpen: false, children });
  await tick();
  expect(trigger).toHaveFocus();
  const last = screen.getByTestId('last');
  last.focus();
  await fireEvent.keyDown(last, { key: 'Tab' });
  expect(screen.getByTestId('first')).toHaveFocus();
  await view.rerender({ show: false });
  await tick();
  expect(trigger).toHaveFocus();
  expect(trigger).not.toHaveAttribute('inert');
});
