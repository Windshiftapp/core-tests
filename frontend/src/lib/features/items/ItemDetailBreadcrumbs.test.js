import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import ItemDetailBreadcrumbs from './ItemDetailBreadcrumbs.svelte';

afterEach(cleanup);

it('keeps the current type visible but only offers replacements compatible with the parent', async () => {
  const parent = { id: 1, name: 'Initiative', hierarchy_level: 0 };
  const current = { id: 2, name: 'Legacy', hierarchy_level: 2 };
  const replacement = { id: 3, name: 'Epic', hierarchy_level: 1 };
  const subtask = { id: 4, name: 'Subtask', hierarchy_level: -1 };
  const onitemtypechange = vi.fn();
  render(ItemDetailBreadcrumbs, {
    workspace: { id: 1, key: 'DEV' },
    workspaceId: 1,
    item: { id: 10, workspace_item_number: 10, item_type_id: current.id, parent_id: 9 },
    parentHierarchy: [{ id: 9, workspace_item_number: 9, title: 'Parent', itemType: parent }],
    currentItemType: current,
    itemTypes: [parent, current, replacement, subtask],
    canEdit: true,
    onitemtypechange,
  });

  await fireEvent.click(screen.getByTestId('item-type-change-trigger'));
  expect(screen.getByTestId(`item-type-option-${current.id}`)).toBeDisabled();
  expect(screen.getByTestId(`item-type-option-${subtask.id}`)).toBeEnabled();
  expect(screen.queryByTestId(`item-type-option-${parent.id}`)).toBeNull();
  await fireEvent.click(screen.getByTestId(`item-type-option-${replacement.id}`));
  expect(onitemtypechange).toHaveBeenCalledWith(replacement);
});
