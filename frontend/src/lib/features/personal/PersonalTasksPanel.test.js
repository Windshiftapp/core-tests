import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { cleanup } from '@testing-library/svelte';
import PersonalTasksPanel from './PersonalTasksPanel.svelte';

vi.mock('../../api/items.js', () => ({
  items: {
    getPersonalTasks: vi.fn(async () => [{ id: 17, title: 'Finished task', status_id: 3 }]),
  },
}));
vi.mock('../../stores/workspaces.svelte.js', () => ({
  workspacesStore: {
    subscribe(run) {
      run({ personalWorkspace: { id: 10 } });
      return () => {};
    },
    loadPersonalWorkspace: vi.fn(),
  },
}));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.clearAllMocks();
});

it('exposes an independent disclosure and preserves expansion during add/filter actions', async () => {
  render(PersonalTasksPanel, { itemId: 42, workspaceId: 9 });
  const disclosure = screen.getByRole('button', { name: 'personal.personalTasks' });
  await waitFor(() => expect(disclosure).toHaveAttribute('aria-expanded', 'true'));
  const content = document.getElementById(disclosure.getAttribute('aria-controls'));
  expect(content).toBeVisible();
  await fireEvent.click(screen.getByTestId('personal-tasks-filter-completed'));
  expect(disclosure).toHaveAttribute('aria-expanded', 'true');
  expect(screen.getByText('Finished task')).toBeVisible();
  await fireEvent.click(screen.getByTestId('personal-tasks-add'));
  expect(disclosure).toHaveAttribute('aria-expanded', 'true');
  expect(screen.getByTestId('personal-tasks-title')).toHaveFocus();
  await fireEvent.click(disclosure);
  expect(disclosure).toHaveAttribute('aria-expanded', 'false');
  expect(content).not.toBeVisible();
});

it('defers loading when the summary reports no personal tasks until expanded', async () => {
  render(PersonalTasksPanel, { itemId: 42, workspaceId: 9, hasPersonalTasks: false });
  const disclosure = screen.getByTestId('personal-tasks-disclosure');
  await Promise.resolve();
  expect(disclosure).toHaveAttribute('aria-expanded', 'false');
  await fireEvent.click(disclosure);
  await waitFor(() => expect(disclosure).toHaveAttribute('aria-expanded', 'true'));
});

it('auto-expands and loads when the summary reports personal tasks', async () => {
  const { items } = await import('../../api/items.js');
  items.getPersonalTasks.mockResolvedValueOnce([{ id: 7, title: 'Open task', status_id: 1 }]);
  render(PersonalTasksPanel, { itemId: 42, workspaceId: 9, hasPersonalTasks: true });
  const disclosure = screen.getByTestId('personal-tasks-disclosure');
  await waitFor(() => expect(disclosure).toHaveAttribute('aria-expanded', 'true'));
  expect(await screen.findByText('Open task')).toBeVisible();
});

it('ignores a late response after switching items', async () => {
  const { items } = await import('../../api/items.js');
  const first = Promise.resolve([{ id: 1, title: 'Old item task', status_id: 1 }]);
  const second = Promise.resolve([{ id: 2, title: 'New item task', status_id: 1 }]);
  items.getPersonalTasks.mockReturnValueOnce(first).mockReturnValueOnce(second);
  const { rerender } = render(PersonalTasksPanel, { itemId: 42, workspaceId: 9, hasPersonalTasks: true });
  await rerender({ itemId: 43, workspaceId: 9, hasPersonalTasks: true });
  expect(await screen.findByText('New item task')).toBeVisible();
  expect(screen.queryByText('Old item task')).not.toBeInTheDocument();
});
