import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { afterEach, expect, test, vi } from 'vitest';
import PortalModal from './PortalModal.svelte';

afterEach(() => {
  document.body.innerHTML = '';
});
const children = createRawSnippet(() => ({
  render: () => '<div><input data-testid="field" /><button>Last</button></div>',
}));

test('portal title names the dialog through an existing unique heading', async () => {
  render(PortalModal, { isOpen: true, title: 'Request help', children });
  expect(document.querySelector('[role="dialog"]')).toHaveAccessibleName('Request help');
});

test('title-less custom header accepts an explicit accessible label', () => {
  render(PortalModal, { isOpen: true, showHeader: false, ariaLabel: 'Report details', children });
  expect(document.querySelector('[role="dialog"]')).toHaveAccessibleName('Report details');
});

test('portal modal restores its trigger on Escape and closes once', async () => {
  const trigger = document.createElement('button');
  document.body.append(trigger);
  trigger.focus();
  const onClose = vi.fn();
  render(PortalModal, { isOpen: true, title: 'Request help', onClose, children });
  screen.getByTestId('field').focus();
  await fireEvent.keyDown(screen.getByTestId('field'), { key: 'Escape' });
  await waitFor(() => expect(trigger).toHaveFocus());
  expect(onClose).toHaveBeenCalledTimes(1);
});

test.each([false, true])(
  'portal surfaces use semantic colors, legacy dark flag=%s',
  (isDarkMode) => {
    render(PortalModal, { isOpen: true, title: 'Request help', isDarkMode, children });
    const dialog = document.querySelector('[role="dialog"]');
    expect(dialog.innerHTML).not.toMatch(/#1e293b|#ffffff|#334155|#f9fafb|#475569|#e5e7eb/);
    expect(dialog.innerHTML).toContain('bg-[var(--ds-surface-raised)]');
  }
);
