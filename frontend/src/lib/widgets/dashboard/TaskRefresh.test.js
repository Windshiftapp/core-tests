import { render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import { items } from '../../api/items.js';
import AssignedToMeWidget from './AssignedToMeWidget.svelte';
import PersonalTasksWidget from './PersonalTasksWidget.svelte';

vi.mock('../../api/items.js', () => ({ items: { getAll: vi.fn() } }));
vi.mock('../../stores/auth.svelte.js', async () => {
  const { readable } = await import('svelte/store');
  return { authStore: readable({ currentUser: { id: 7 } }) };
});
vi.mock('../../stores/workspaces.svelte.js', async () => {
  const { readable } = await import('svelte/store');
  return { workspacesStore: readable({ personalWorkspace: { id: 10 } }) };
});
vi.mock('../../stores/itemModalStore.svelte.js', () => ({ itemModalStore: { open: vi.fn() } }));

it.each([
  ['assigned tasks', AssignedToMeWidget],
  ['personal tasks', PersonalTasksWidget],
])('refreshes mounted %s once per change burst', async (_, Widget) => {
  const task = { id: 42, workspace_id: 10, workspace_key: 'ABC', workspace_item_number: 1 };
  items.getAll.mockReset()
    .mockResolvedValueOnce({ data: [{ ...task, title: 'Original' }] })
    .mockResolvedValue({ data: [{ ...task, title: 'Edited' }] });
  render(Widget);
  expect(await screen.findByTestId('dashboard-task-row-42')).toHaveTextContent('Original');
  window.dispatchEvent(new CustomEvent('refresh-work-items'));
  window.dispatchEvent(new CustomEvent('refresh-work-items'));
  expect(await screen.findByText('Edited')).toBeVisible();
  expect(items.getAll).toHaveBeenCalledTimes(2);
});
