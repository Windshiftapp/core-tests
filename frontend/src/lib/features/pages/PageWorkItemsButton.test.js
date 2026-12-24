import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { links } from '../../api/configuration.js';
import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
import PageWorkItemsButton from './PageWorkItemsButton.svelte';

vi.mock('../../api/configuration.js', () => ({
  links: { search: vi.fn(), create: vi.fn(), delete: vi.fn() },
}));

const page = { workspaceId: 2, pageId: 3, pageLinkTypeId: 12 };
const link = {
  id: 4,
  source_type: 'item',
  source_id: 5,
  source_title: 'Linked item',
  source_workspace_id: 2,
  target_type: 'page',
  target_id: 3,
};

afterEach(() => {
  cleanup();
  workspacePermissions.clear();
  vi.clearAllMocks();
});

test('editing a page does not allow changing links owned by read-only items', async () => {
  workspacePermissions.permissions = new Map([
    [1, new Set(['item.view', 'item.edit'])],
    [2, new Set(['item.view'])],
  ]);
  render(PageWorkItemsButton, { ...page, canEditPage: true, pageLinks: [link] });
  await fireEvent.click(screen.getByTestId('page-work-items-trigger'));
  expect(await screen.findByText('Linked item')).toBeVisible();
  expect(screen.queryByTestId('page-work-items-unlink')).toBeNull();
  expect(screen.queryByTestId('page-work-items-add')).toBeNull();
});

test.each([false, true])('page-originated links follow page edit access: %s', async (canEditPage) => {
  workspacePermissions.permissions = new Map([[2, new Set(['item.view', 'item.edit'])]]);
  const outgoing = {
    id: 4,
    source_type: 'page',
    source_id: page.pageId,
    target_type: 'item',
    target_id: 5,
    target_workspace_id: 2,
    target_title: 'Linked item',
  };
  render(PageWorkItemsButton, { ...page, canEditPage, pageLinks: [outgoing] });
  await fireEvent.click(screen.getByTestId('page-work-items-trigger'));
  expect(await screen.findByText('Linked item')).toBeVisible();
  const unlink = screen.queryByTestId('page-work-items-unlink');
  expect(Boolean(unlink)).toBe(canEditPage);
  if (canEditPage) {
    await fireEvent.click(unlink);
    expect(links.delete).toHaveBeenCalledExactlyOnceWith(outgoing.id);
  }
});

test('keyboard selection links only an editable item in the page workspace', async () => {
  workspacePermissions.permissions = new Map([
    [1, new Set(['item.view'])],
    [2, new Set(['item.view', 'item.edit'])],
    [3, new Set(['item.view', 'item.edit'])],
  ]);
  links.search.mockResolvedValue([
    { id: 7, workspace_id: 1, title: 'Read-only item' },
    { id: 6, workspace_id: 3, title: 'Editable in another workspace' },
    { id: 5, workspace_id: 2, title: 'Editable item' },
  ]);
  links.create.mockResolvedValue(link);
  render(PageWorkItemsButton, { ...page, pageLinks: [link] });
  await fireEvent.click(screen.getByTestId('page-work-items-trigger'));
  expect(await screen.findByTestId('page-work-items-unlink')).toBeVisible();
  await fireEvent.click(screen.getByTestId('page-work-items-add'));
  const search = screen.getByTestId('page-work-items-add-search');
  await fireEvent.input(search, { target: { value: 'item' } });
  expect(await screen.findByTestId('page-work-items-add-result')).toHaveAttribute('data-item-id', '5');
  await fireEvent.keyDown(search, { key: 'Enter' });
  expect(links.create).toHaveBeenCalledExactlyOnceWith({
    link_type_id: 12,
    source_type: 'item',
    source_id: 5,
    target_type: 'page',
    target_id: 3,
  });
});
