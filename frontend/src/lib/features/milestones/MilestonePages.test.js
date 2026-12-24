/** @vitest-environment jsdom */

import '@testing-library/jest-dom/vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, vi } from 'vitest';
import { test as it } from '../../../test-support/http.js';
import MilestonePages from './MilestonePages.svelte';

const mocks = vi.hoisted(() => ({
  errorToast: vi.fn(),
}));

vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));
vi.mock('../../stores/toasts.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  errorToast: mocks.errorToast,
}));

const page = { id: 42, title: 'Spec page' };
const pageLinksURL = '/api/v2/milestones/1/page-links';
let linkPage;
let searchPages;

async function openDialog(props = {}) {
  render(MilestonePages, { milestoneId: 1, workspaceId: 7, canEdit: true, ...props });
  const add = await screen.findByTestId('milestone-page-add');
  add.focus();
  await fireEvent.click(add);
  const dialog = await screen.findByTestId('milestone-page-link-modal');
  const input = within(dialog).getByTestId('milestone-page-picker');
  // Modal focuses the picker shortly after opening.
  await waitFor(() => expect(input).toHaveFocus());
  return { add, dialog, input };
}

async function choosePage(input) {
  await fireEvent.click(input);
  await fireEvent.input(input, { target: { value: 'Spec' } });
  const dropdown = await screen.findByTestId('picker-dropdown');
  await fireEvent.click(await within(dropdown).findByText('Spec page', {}, { timeout: 2000 }));
}

function expectDialogClosed() {
  return waitFor(() => expect(screen.queryByTestId('milestone-page-link-modal')).toBeNull());
}

describe('MilestonePages link dialog', () => {
  beforeEach(({ http }) => {
    mocks.errorToast.mockReset();
    http.json('GET', pageLinksURL, { data: [] });
    searchPages = http.json('GET', '/api/v2/workspaces/7/pages/search?q=Spec&limit=20', {
      data: { results: [page] },
    });
    linkPage = http.json(
      'POST',
      pageLinksURL,
      {
        data: {
          id: 9,
          page_id: 42,
          page_title: 'Spec page',
          workspace_id: 7,
        },
      },
      { status: 201 }
    );
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('opens a modal dialog from "+ Add" instead of an inline picker', async () => {
    const { add, dialog } = await openDialog();

    expect(add).toHaveAttribute('aria-haspopup', 'dialog');
    expect(dialog).toHaveAttribute('role', 'dialog');
    expect(dialog).toHaveAttribute('aria-modal', 'true');
    expect(within(dialog).getByRole('heading', { name: 'items.addPage' })).toBeInTheDocument();
    expect(within(dialog).getByTestId('milestone-page-link-cancel')).toHaveTextContent(
      'common.cancel'
    );
    const confirm = within(dialog).getByTestId('milestone-page-link-confirm');
    expect(confirm).toHaveTextContent('items.addPage');
    expect(confirm).toBeDisabled();
    // The picker lives in the dialog, not inline in the header card.
    expect(
      within(screen.getByTestId('milestone-pages')).queryByTestId('milestone-page-picker')
    ).toBeNull();
  });

  it('searches pages in the milestone workspace only', async () => {
    const { input } = await openDialog();
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: 'Spec' } });

    await waitFor(() => expect(searchPages).toHaveBeenCalledOnce());
    await waitFor(() =>
      expect(screen.getByTestId('picker-dropdown')).toHaveTextContent('Spec page')
    );
  });

  it('links the chosen page, closes and lists it', async ({ http }) => {
    const { add, dialog, input } = await openDialog();
    await choosePage(input);

    const confirm = within(dialog).getByTestId('milestone-page-link-confirm');
    await waitFor(() => expect(confirm).toBeEnabled());
    await fireEvent.click(confirm);

    await waitFor(() => expect(linkPage).toHaveBeenCalledOnce());
    const request = http.requests.find((request) => request.method === 'POST');
    await expect(request.json()).resolves.toEqual({ page_id: 42 });
    await expectDialogClosed();
    const rows = screen.getAllByTestId('milestone-page-row');
    expect(rows).toHaveLength(1);
    expect(rows[0]).toHaveTextContent('Spec page');
    expect(add).toHaveFocus();
  });

  it.for([
    [409, 'conflict', 'Page is already linked to this milestone'],
    [403, 'forbidden', 'Workspace access denied'],
  ])('keeps the dialog open when linking returns %i', async ([status, code, message], { http }) => {
    http.json('POST', pageLinksURL, { error: { code, message } }, { status });
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { dialog, input } = await openDialog();
    await choosePage(input);

    const confirm = within(dialog).getByTestId('milestone-page-link-confirm');
    await waitFor(() => expect(confirm).toBeEnabled());
    await fireEvent.click(confirm);

    await waitFor(() =>
      expect(mocks.errorToast).toHaveBeenCalledWith(message, 'errors.failedToUpdate')
    );
    expect(errors).toHaveBeenCalledExactlyOnceWith(
      'Failed to link page to milestone:',
      expect.objectContaining({ status, code, message })
    );
    expect(screen.getByTestId('milestone-page-link-modal')).toBeInTheDocument();
    expect(screen.queryAllByTestId('milestone-page-row')).toHaveLength(0);
  });

  it('rejects a page that is already linked', async ({ http }) => {
    http.json('GET', pageLinksURL, {
      data: [{ id: 9, page_id: 42, page_title: 'Spec page', workspace_id: 7 }],
    });
    const { dialog, input } = await openDialog();
    await choosePage(input);

    expect(await within(dialog).findByTestId('milestone-page-already-linked')).toHaveTextContent(
      'pickers.alreadyLinked'
    );
    const confirm = within(dialog).getByTestId('milestone-page-link-confirm');
    expect(confirm).toBeDisabled();
    await fireEvent.click(confirm);
    expect(linkPage).not.toHaveBeenCalled();
  });

  it('closes on Cancel without linking and refocuses "+ Add"', async () => {
    const { add, dialog, input } = await openDialog();
    await choosePage(input);

    await fireEvent.click(within(dialog).getByTestId('milestone-page-link-cancel'));

    await expectDialogClosed();
    expect(linkPage).not.toHaveBeenCalled();
    expect(add).toHaveFocus();
  });

  it('closes on Escape from the search box and refocuses "+ Add"', async () => {
    const { add, input } = await openDialog();

    await fireEvent.keyDown(input, { key: 'Escape' });

    await expectDialogClosed();
    expect(linkPage).not.toHaveBeenCalled();
    expect(add).toHaveFocus();
  });

  it('closes only the dropdown on the first Escape, then the dialog', async () => {
    const { add, input } = await openDialog();
    await fireEvent.click(input);
    await waitFor(() => expect(screen.getByTestId('picker-dropdown')).toBeInTheDocument());

    await fireEvent.keyDown(input, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('picker-dropdown')).toBeNull());
    expect(screen.getByTestId('milestone-page-link-modal')).toBeInTheDocument();

    await fireEvent.keyDown(input, { key: 'Escape' });
    await expectDialogClosed();
    expect(add).toHaveFocus();
  });

  it('closes on a click outside and refocuses "+ Add"', async () => {
    const { add, dialog } = await openDialog();

    // The Modal backdrop is the dialog element itself.
    await fireEvent.click(dialog);

    await expectDialogClosed();
    expect(linkPage).not.toHaveBeenCalled();
    expect(add).toHaveFocus();
  });

  it('opens a fresh dialog after closing', async () => {
    const { dialog, input } = await openDialog();
    await choosePage(input);
    await fireEvent.click(within(dialog).getByTestId('milestone-page-link-cancel'));
    await expectDialogClosed();

    await fireEvent.click(screen.getByTestId('milestone-page-add'));
    const reopened = await screen.findByTestId('milestone-page-link-modal');
    expect(within(reopened).getByTestId('milestone-page-link-confirm')).toBeDisabled();
  });

  it('gives viewers no "+ Add" and no remove buttons', async ({ http }) => {
    http.json('GET', pageLinksURL, {
      data: [{ id: 9, page_id: 42, page_title: 'Spec page', workspace_id: 7 }],
    });
    render(MilestonePages, { milestoneId: 1, workspaceId: 7, canEdit: false });

    expect(await screen.findByTestId('milestone-page-row')).toBeInTheDocument();
    expect(screen.queryByTestId('milestone-page-add')).toBeNull();
    expect(screen.queryByTestId('milestone-page-unlink')).toBeNull();
    expect(screen.queryByTestId('milestone-page-link-modal')).toBeNull();
  });
});
