import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { expect, test, vi } from 'vitest';

vi.mock('./ExcalidrawEditor.svelte', () => import('./test-fixtures/DiagramEditor.svelte'));
vi.mock('../editors/mermaidConversion.js', () => ({ convertMermaidToExcalidraw: vi.fn() }));

import Modal from '../dialogs/Modal.svelte';
import PageDiagramModal from '../features/pages/PageDiagramModal.svelte';
import DiagramModal from './DiagramModal.svelte';

test.each([
  ['item', DiagramModal, { itemId: 1, diagram: { name: 'Architecture' } }],
  [
    'page',
    PageDiagramModal,
    { open: true, workspaceId: 1, pageId: 1, initialName: 'Architecture' },
  ],
])('%s diagram editor suspends and restores its parent modal', async (_name, Component, props) => {
  render(Modal, {
    isOpen: true,
    dataTestid: 'diagram-parent',
    ariaLabel: 'Parent',
    children: createRawSnippet(() => ({
      render: () => '<div><input data-testid="diagram-trigger" /></div>',
    })),
  });
  const trigger = screen.getByTestId('diagram-trigger');
  trigger.focus();
  const view = render(Component, props);
  await waitFor(() => expect(screen.getByRole('dialog')).toHaveAccessibleName('Architecture'));
  const editor = screen.getByTestId('diagram-editor-control');
  editor.focus();
  await fireEvent.keyDown(editor, { key: 'Tab' });
  expect(document.querySelector('input[placeholder]')).toHaveFocus();
  expect(screen.getByTestId('diagram-parent')).toHaveAttribute('inert');
  view.unmount();
  await waitFor(() => expect(trigger).toHaveFocus());
  expect(screen.getByTestId('diagram-parent')).not.toHaveAttribute('inert');
});
