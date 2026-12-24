import { fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet, tick } from 'svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';

// Modal uses `use:portal` to move its DOM into document.body. The action
// is a thin DOM operation — keep the real one.

import { getDisplayString, getShortcut } from '../utils/keyboardShortcuts.js';
import Modal from './Modal.svelte';
import TimeCustomerModal from './TimeCustomerModal.svelte';
import ModalHint from './test-fixtures/ModalHint.svelte';
import ModalNaming from './test-fixtures/ModalNaming.svelte';

function childrenSnippet(text = 'MODAL-BODY') {
  return createRawSnippet(() => ({
    render: () =>
      `<div data-testid="modal-body"><input data-testid="first-input" /><button>X</button>${text}</div>`,
  }));
}

afterEach(() => {
  vi.useRealTimers();
  // The portal action moves modal nodes to document.body and only cleans
  // up on `destroy`. Between test renders any stragglers can stick — wipe
  // the body so each test starts clean.
  document.body.innerHTML = '';
});

test.each([
  'button',
  'a href="#secondary"',
  'select',
  'input type="checkbox"',
  'input role="combobox"',
  'div contenteditable="true"',
])('bare Enter preserves native activation on %s', async (tag) => {
  const onSubmit = vi.fn();
  const name = tag.split(' ')[0];
  render(Modal, {
    isOpen: true,
    onSubmit,
    children: createRawSnippet(() => ({
      render: () => `<div><${tag} data-testid="secondary"></${name}></div>`,
    })),
  });
  const event = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
  screen.getByTestId('secondary').dispatchEvent(event);
  await tick();
  expect(onSubmit).not.toHaveBeenCalled();
  expect(event.defaultPrevented).toBe(false);
});

test.each([false, true])('composition suppresses submission with modifier=%s', async (metaKey) => {
  const onSubmit = vi.fn();
  render(Modal, { isOpen: true, onSubmit, children: childrenSnippet() });
  await fireEvent.keyDown(screen.getByTestId('first-input'), {
    key: 'Enter',
    metaKey,
    isComposing: true,
  });
  expect(onSubmit).not.toHaveBeenCalled();
});

test('explicit accessible name reaches the dialog', () => {
  render(Modal, { isOpen: true, ariaLabel: 'Edit customer', children: childrenSnippet() });
  expect(document.querySelector('[role="dialog"]')).toHaveAccessibleName('Edit customer');
});

test.each(['textarea', 'editor'])(
  'lazy %s updates the submit hint and removal restores Enter',
  async (editor) => {
    render(ModalHint);
    expect(screen.getByTestId('submit-hint')).toHaveTextContent('↵');
    await fireEvent.click(screen.getByTestId(`add-${editor}`));
    await tick();
    expect(screen.getByTestId('submit-hint')).toHaveTextContent(
      getDisplayString(getShortcut('modal', 'submit'))
    );
    await fireEvent.click(screen.getByTestId('remove-editor'));
    await tick();
    expect(screen.getByTestId('submit-hint')).toHaveTextContent('↵');
  }
);

test.each([false, true])(
  'disabled submission cancels native form activation with modifier=%s',
  async (metaKey) => {
    const onSubmit = vi.fn();
    render(Modal, { isOpen: true, submitDisabled: true, onSubmit, children: childrenSnippet() });
    const event = new KeyboardEvent('keydown', {
      key: 'Enter',
      metaKey,
      bubbles: true,
      cancelable: true,
    });
    screen.getByTestId('first-input').dispatchEvent(event);
    await tick();
    expect(event.defaultPrevented).toBe(true);
    expect(onSubmit).not.toHaveBeenCalled();
  }
);

test('registered headers have unique associations across simultaneous dialogs', () => {
  render(ModalNaming, { title: 'First customer' });
  expect(document.querySelector('[role="dialog"]')).toHaveAccessibleName('First customer');
  render(ModalNaming, { title: 'Second customer' });
  const dialogs = [...document.querySelectorAll('[role="dialog"]')];
  expect(dialogs).toHaveLength(2);
  expect(document.getElementById(dialogs[0].getAttribute('aria-labelledby'))).toHaveTextContent(
    'First customer'
  );
  expect(dialogs[1]).toHaveAccessibleName('Second customer');
  expect(dialogs[0].getAttribute('aria-labelledby')).not.toBe(
    dialogs[1].getAttribute('aria-labelledby')
  );
});

test('dynamic headers update their existing accessible association', async () => {
  const view = render(ModalNaming, { title: 'Create customer' });
  const dialog = document.querySelector('[role="dialog"]');
  const id = dialog.getAttribute('aria-labelledby');
  await view.rerender({ title: 'Edit customer' });
  expect(dialog).toHaveAccessibleName('Edit customer');
  expect(dialog).toHaveAttribute('aria-labelledby', id);
});

test.each([
  [
    { explicitId: 'explicit-name', explicitHeadingId: 'explicit-name', explicitLabel: 'Label' },
    'Explicit heading',
  ],
  [{ explicitLabel: 'Label' }, 'Label'],
  [{ explicitId: 'missing-title' }, 'Edit customer'],
])('naming precedence and dangling-reference fallback: %j', (props, name) => {
  render(ModalNaming, props);
  expect(document.querySelector('[role="dialog"]')).toHaveAccessibleName(name);
});

test('inline mode has no dialog, isolation or fixed overlay', () => {
  render(Modal, { isOpen: true, inline: true, children: childrenSnippet() });
  expect(document.querySelector('[role="dialog"]')).toBeNull();
  expect(document.querySelector('[inert]')).toBeNull();
  expect(screen.getByTestId('modal-body').parentElement).not.toHaveClass('fixed');
});

test('noBackdrop retains dialog semantics, IDs, and the direct panel shape', () => {
  render(Modal, {
    isOpen: true,
    noBackdrop: true,
    dataTestid: 'invisible-dialog',
    zIndexClass: 'z-[600] !items-center !pt-0 setup-modal',
    children: childrenSnippet(),
  });
  const dialog = screen.getByTestId('invisible-dialog');
  expect(dialog).toHaveAttribute('role', 'dialog');
  expect(dialog.style.backgroundColor).toBe('rgba(0, 0, 0, 0)');
  expect(dialog.style.zIndex).toBe('');
  expect(dialog).toHaveClass('setup-modal', 'z-[600]', '!items-center', '!pt-0');
  expect(dialog.firstElementChild).toContainElement(screen.getByTestId('modal-body'));
});

test('autoFocus=false focuses only the container without scrolling', async () => {
  vi.useFakeTimers();
  render(Modal, { isOpen: true, autoFocus: false, children: childrenSnippet() });
  const dialog = document.querySelector('[role="dialog"]');
  const focus = vi.spyOn(dialog, 'focus');
  await vi.advanceTimersByTimeAsync(100);
  expect(dialog).toHaveFocus();
  expect(focus).toHaveBeenCalledWith({ preventScroll: true });
});

test('a child opened before delayed autofocus keeps ownership', async () => {
  vi.useFakeTimers();
  render(Modal, { isOpen: true, dataTestid: 'parent-dialog', children: childrenSnippet() });
  render(Modal, {
    isOpen: true,
    zIndexClass: 'z-70',
    dataTestid: 'child-dialog',
    children: childrenSnippet('CHILD'),
  });
  const child = screen.getByTestId('child-dialog');
  // jsdom has no Tailwind layout; real computed stacking is covered in Playwright.
  child.style.zIndex = '70';
  const input = child.querySelector('input');
  input.focus();
  await vi.advanceTimersByTimeAsync(100);
  expect(input).toHaveFocus();
});

test('Escape during child autofocus delay dismisses the child from its inactive parent root', async () => {
  const parentClose = vi.fn();
  const childClose = vi.fn();
  render(Modal, {
    isOpen: true,
    dataTestid: 'parent-dialog',
    onclose: parentClose,
    children: childrenSnippet(),
  });
  const parent = screen.getByTestId('parent-dialog');
  parent.querySelector('input').focus();
  render(Modal, {
    isOpen: true,
    dataTestid: 'child-dialog',
    onclose: childClose,
    children: childrenSnippet(),
  });
  await fireEvent.keyDown(parent.querySelector('input'), { key: 'Escape' });
  expect(childClose).toHaveBeenCalledTimes(1);
  expect(parentClose).not.toHaveBeenCalled();
  expect(screen.queryByTestId('child-dialog')).not.toBeInTheDocument();
  expect(parent).not.toHaveAttribute('inert');
});

test('Cmd+Enter handled by a rich-text editor still submits once', async () => {
  const onSubmit = vi.fn();
  render(Modal, { isOpen: true, onSubmit, children: childrenSnippet() });
  const input = screen.getByTestId('first-input');
  input.addEventListener('keydown', (event) => event.preventDefault());
  await fireEvent.keyDown(input, { key: 'Enter', metaKey: true });
  expect(onSubmit).toHaveBeenCalledTimes(1);
});

test('closing restores focus and releases background isolation', async () => {
  const trigger = document.createElement('button');
  document.body.append(trigger);
  trigger.focus();
  render(Modal, { isOpen: true, children: childrenSnippet() });
  screen.getByTestId('first-input').focus();
  expect(trigger).toHaveAttribute('inert');
  await fireEvent.keyDown(screen.getByTestId('first-input'), { key: 'Escape' });
  await tick();
  expect(trigger).toHaveFocus();
  expect(trigger).not.toHaveAttribute('inert');
});

test('Escape returns focus to main content when the dialog has no focused opener', async () => {
  const skipLink = document.createElement('a');
  skipLink.href = '#app-main';
  const main = document.createElement('div');
  main.id = 'app-main';
  main.tabIndex = -1;
  document.body.append(skipLink, main);

  render(Modal, { isOpen: true, children: childrenSnippet() });
  const input = screen.getByTestId('first-input');
  input.focus();
  await fireEvent.keyDown(input, { key: 'Escape' });
  expect(input).not.toBeInTheDocument();
  expect(main).toHaveFocus();
});

test('delayed autofocus preserves a field the user already focused', async () => {
  vi.useFakeTimers();
  render(Modal, {
    props: {
      isOpen: true,
      children: createRawSnippet(() => ({
        render: () => '<div><input /><textarea data-testid="description"></textarea></div>',
      })),
    },
  });
  const description = screen.getByTestId('description');
  description.focus();
  await vi.advanceTimersByTimeAsync(100);
  expect(description).toHaveFocus();
});

test('customer dialog renders custom field editors for unset values', () => {
  render(TimeCustomerModal, {
    props: {
      isOpen: true,
      customerOrgFields: [{ id: 21, name: 'region', label: 'Region', field_type: 'text' }],
    },
  });

  expect(screen.getByTestId('custom-field-input-21')).toHaveValue('');
});

test('customer dialog preserves description focus after opening', async () => {
  vi.useFakeTimers();
  render(TimeCustomerModal, { props: { isOpen: true } });
  const description = document.querySelector('textarea');
  description.focus();
  await vi.advanceTimersByTimeAsync(120);
  expect(description).toHaveFocus();
});

describe('Modal — open/closed visibility', () => {
  test('renders nothing when isOpen=false', () => {
    render(Modal, {
      props: {
        isOpen: false,
        children: childrenSnippet(),
      },
    });
    expect(screen.queryByTestId('modal-body')).not.toBeInTheDocument();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  test('renders the dialog backdrop and content when isOpen=true', () => {
    render(Modal, {
      props: {
        isOpen: true,
        children: childrenSnippet(),
      },
    });
    expect(screen.getByTestId('modal-body')).toBeInTheDocument();
    const dialog = document.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog?.getAttribute('aria-modal')).toBe('true');
  });
});

describe('Modal — backdrop click dismissal', () => {
  test('clicking the backdrop calls onclose', async () => {
    const onclose = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        onclose,
        children: childrenSnippet(),
      },
    });

    const backdrop = document.querySelector('[role="dialog"]');
    await fireEvent.click(backdrop);
    expect(onclose).toHaveBeenCalledTimes(1);
  });

  test('clicking inside the modal content does NOT close', async () => {
    const onclose = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        onclose,
        children: childrenSnippet(),
      },
    });

    const body = screen.getByTestId('modal-body');
    await fireEvent.click(body);
    expect(onclose).not.toHaveBeenCalled();
  });

  test('preventClose blocks backdrop dismissal', async () => {
    const onclose = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        preventClose: true,
        onclose,
        children: childrenSnippet(),
      },
    });

    const backdrop = document.querySelector('[role="dialog"]');
    await fireEvent.click(backdrop);
    expect(onclose).not.toHaveBeenCalled();
  });

  test('closeOnBackdropClick=false blocks backdrop dismissal', async () => {
    const onclose = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        closeOnBackdropClick: false,
        onclose,
        children: childrenSnippet(),
      },
    });

    const backdrop = document.querySelector('[role="dialog"]');
    await fireEvent.click(backdrop);
    expect(onclose).not.toHaveBeenCalled();
  });
});

describe('Modal — keyboard handling', () => {
  test('Escape closes the modal', async () => {
    const onclose = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        onclose,
        children: childrenSnippet(),
      },
    });

    const backdrop = document.querySelector('[role="dialog"]');
    await fireEvent.keyDown(backdrop, { key: 'Escape' });
    expect(onclose).toHaveBeenCalledTimes(1);
  });

  test('Escape is suppressed when preventClose is set', async () => {
    const onclose = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        preventClose: true,
        onclose,
        children: childrenSnippet(),
      },
    });

    const backdrop = document.querySelector('[role="dialog"]');
    await fireEvent.keyDown(backdrop, { key: 'Escape' });
    expect(onclose).not.toHaveBeenCalled();
  });

  test('Cmd/Ctrl+Enter fires onSubmit when supplied', async () => {
    const onSubmit = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        onSubmit,
        children: childrenSnippet(),
      },
    });

    const backdrop = document.querySelector('[role="dialog"]');
    // ctrl or meta — keyboardShortcuts treats `modifierKey: true` as
    // either Ctrl or Cmd; cover both.
    await fireEvent.keyDown(backdrop, { key: 'Enter', metaKey: true });
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  test('plain Enter submits when focus is NOT in a textarea', async () => {
    const onSubmit = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        onSubmit,
        children: childrenSnippet(),
      },
    });

    const input = screen.getByTestId('first-input');
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });

  test('plain Enter inside a textarea does NOT submit (lets newline through)', async () => {
    const onSubmit = vi.fn();
    // Custom children with a textarea instead of an input.
    const snippet = createRawSnippet(() => ({
      render: () => `<div><textarea data-testid="ta"></textarea></div>`,
    }));
    render(Modal, {
      props: {
        isOpen: true,
        onSubmit,
        children: snippet,
      },
    });

    const textarea = screen.getByTestId('ta');
    await fireEvent.keyDown(textarea, { key: 'Enter' });
    expect(onSubmit).not.toHaveBeenCalled();
  });

  test('submitDisabled blocks both Enter and Cmd+Enter submission', async () => {
    const onSubmit = vi.fn();
    render(Modal, {
      props: {
        isOpen: true,
        onSubmit,
        submitDisabled: true,
        children: childrenSnippet(),
      },
    });

    const input = screen.getByTestId('first-input');
    await fireEvent.keyDown(input, { key: 'Enter' });
    await fireEvent.keyDown(input, { key: 'Enter', metaKey: true });
    expect(onSubmit).not.toHaveBeenCalled();
  });

  test('Enter is a no-op when onSubmit is not provided', async () => {
    // No assertion target here — just ensure no error is thrown and the
    // modal stays open. Regression guard for the "missing onSubmit" path.
    render(Modal, {
      props: {
        isOpen: true,
        children: childrenSnippet(),
      },
    });

    const input = screen.getByTestId('first-input');
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.getByTestId('modal-body')).toBeInTheDocument();
  });
});

describe('Modal — maxWidth prop', () => {
  test('applies the supplied tailwind max-width class', () => {
    render(Modal, {
      props: {
        isOpen: true,
        maxWidth: 'max-w-2xl',
        children: childrenSnippet(),
      },
    });

    const modalContent = document.querySelector('[role="dialog"] > div');
    expect(modalContent?.className).toContain('max-w-2xl');
  });

  test('defaults to max-w-lg when not provided', () => {
    render(Modal, {
      props: {
        isOpen: true,
        children: childrenSnippet(),
      },
    });
    const modalContent = document.querySelector('[role="dialog"] > div');
    expect(modalContent?.className).toContain('max-w-lg');
  });

  test('uses the compact modal corner radius', () => {
    render(Modal, {
      props: {
        isOpen: true,
        children: childrenSnippet(),
      },
    });

    const modalContent = document.querySelector('[role="dialog"] > div');
    expect(modalContent?.className).toContain('rounded-lg');
    expect(modalContent?.className).not.toContain('rounded-xl');
  });
});
