import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { items } from '../../api/items.js';
import { statusCategories } from '../../api/workflows.js';
import { workspaces } from '../../api/workspaces.js';

vi.mock('../../api/items.js', () => ({
  items: {
    create: vi.fn(),
    getAll: vi.fn(),
    transition: vi.fn(),
  },
}));

vi.mock('../../api/workflows.js', () => ({
  statusCategories: { getAll: vi.fn() },
}));

vi.mock('../../api/workspaces.js', () => ({
  workspaces: { getStatuses: vi.fn() },
}));

const permissions = vi.hoisted(() => ({ canDelete: vi.fn(() => false) }));

vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 7 } },
}));

vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: permissions,
}));

vi.mock('../../stores/toasts.svelte.js', () => ({ surfaceError: vi.fn(), errorToast: vi.fn() }));

vi.mock('@lucide/svelte', () => ({
  Check: vi.fn(() => null),
  ChevronDown: vi.fn(() => null),
  ChevronRight: vi.fn(() => null),
  Plus: vi.fn(() => null),
  Trash2: vi.fn(() => null),
  X: vi.fn(() => null),
}));

vi.mock('./WorkItemRow.svelte', async () => ({
  default: (await import('./TodoWorkItemRowStub.svelte')).default,
}));
vi.mock('../../dialogs/DeleteItemDialog.svelte', () => ({ default: function MockComponent() {} }));
vi.mock('./ItemDetail.svelte', () => ({ default: function MockComponent() {} }));
vi.mock('../personal/PersonalTaskDetail.svelte', () => ({ default: function MockComponent() {} }));
vi.mock('../../components/Checkbox.svelte', () => ({ default: function MockComponent() {} }));
vi.mock('../../components/EmptyState.svelte', () => ({ default: function MockComponent() {} }));

const { i18n } = await import('../../stores/i18n.svelte.js');
const { default: TodoList } = await import('./TodoList.svelte');

describe('TodoList completed-task history filter', () => {
  beforeAll(async () => {
    await i18n.setLocale('en');
  });

  afterEach(() => cleanup());

  beforeEach(() => {
    vi.resetAllMocks();
    localStorage.clear();
    permissions.canDelete.mockReset().mockReturnValue(false);
    items.getAll.mockResolvedValue({ data: [] });
    statusCategories.getAll.mockResolvedValue([]);
    workspaces.getStatuses.mockResolvedValue([]);
  });

  it('gates the assigned-row delete button on item.delete', async () => {
    items.getAll.mockImplementation(async (filters) =>
      filters.workspace_id
        ? { data: [] }
        : { data: [{ id: 301, workspace_id: 43, title: 'Assigned' }] }
    );

    permissions.canDelete.mockImplementation((workspaceId) => workspaceId === 42);
    render(TodoList, { props: { workspaceId: 42 } });
    await screen.findByTestId('todo-assigned-row');
    expect(screen.queryByTestId('todo-assigned-delete-301')).not.toBeInTheDocument();

    cleanup();
    permissions.canDelete.mockImplementation((workspaceId) => workspaceId === 43);
    render(TodoList, { props: { workspaceId: 42 } });
    expect(await screen.findByTestId('todo-assigned-delete-301')).toBeInTheDocument();
  });

  it('shows and opens personal and assigned tasks beyond the first page', async () => {
    const onopen = vi.fn();
    const personal = Array.from({ length: 101 }, (_, index) => ({
      id: index + 1,
      workspace_id: 42,
      title: `Personal ${index + 1}`,
    }));
    const assigned = Array.from({ length: 101 }, (_, index) => ({
      id: index + 201,
      workspace_id: 43,
      title: `Assigned ${index + 1}`,
    }));
    items.getAll.mockImplementation(async (filters) => {
      const page = filters.page || 1;
      const rows = filters.workspace_id ? personal : assigned;
      return {
        data: rows.slice((page - 1) * 100, page * 100),
        pagination: { page, total_pages: 2 },
      };
    });

    render(TodoList, { props: { workspaceId: 42, onopen } });

    await waitFor(() => expect(screen.getAllByTestId('todo-personal-row')).toHaveLength(101));
    expect(screen.getAllByTestId('todo-assigned-row')).toHaveLength(101);
    await fireEvent.click(screen.getAllByTestId('todo-personal-row')[100]);
    expect(onopen).toHaveBeenLastCalledWith(101);
    await fireEvent.click(screen.getAllByTestId('todo-assigned-row')[100]);
    expect(onopen).toHaveBeenLastCalledWith(301);
  });

  it('keeps the latest history filter when an older response arrives late', async () => {
    let resolvePersonal;
    let resolveAssigned;
    items.getAll.mockImplementation(
      (filters) =>
        new Promise((resolve) => {
          if (filters.workspace_id) resolvePersonal = resolve;
          else resolveAssigned = resolve;
        })
    );
    render(TodoList, { props: { workspaceId: 42 } });
    await waitFor(() => expect(items.getAll).toHaveBeenCalledTimes(2));
    await act(async () => {
      resolvePersonal({ data: [] });
      resolveAssigned({ data: [] });
    });

    await fireEvent.click(await screen.findByTestId('done-range-all'));
    const oldPersonal = resolvePersonal;
    const oldAssigned = resolveAssigned;
    await fireEvent.click(screen.getByTestId('done-range-none'));
    await act(async () => {
      resolvePersonal({ data: [{ id: 1, title: 'Open personal', workspace_id: 42 }] });
      resolveAssigned({ data: [{ id: 2, title: 'Open assigned', workspace_id: 43 }] });
    });
    await act(async () => {
      oldPersonal({ data: [{ id: 3, title: 'Old completed personal', workspace_id: 42 }] });
      oldAssigned({ data: [{ id: 4, title: 'Old completed assigned', workspace_id: 43 }] });
    });

    expect(screen.getByTestId('todo-personal-row')).toHaveTextContent('Open personal');
    expect(screen.getByTestId('todo-assigned-row')).toHaveTextContent('Open assigned');
  });

  it('explains that the range only limits completed task history', async () => {
    render(TodoList, { props: { workspaceId: 42 } });

    // The header label also appears on the phone's collapsed toggle; scope
    // the bar's copy to the filter container.
    const filter = await screen.findByTestId('todo-done-filter');
    expect(within(filter).getByText('Completed task history')).toBeInTheDocument();
    expect(within(filter).getByText('Open tasks are always shown.')).toBeInTheDocument();
    expect(within(filter).getByText('Last 7 days')).toBeInTheDocument();
    expect(within(filter).getByText('Last 30 days')).toBeInTheDocument();
    expect(within(filter).getByText('Last 90 days')).toBeInTheDocument();
    expect(within(filter).getByLabelText('Show tasks completed since date')).toBeInTheDocument();
    expect(within(filter).getByTestId('done-range-none')).toBeInTheDocument();
    // The phone surface reaches the same controls through the toggle.
    expect(screen.getByTestId('todo-filter-toggle')).toBeInTheDocument();
  });

  it('hides completed history immediately when None is selected and persists the choice', async () => {
    render(TodoList, { props: { workspaceId: 42 } });
    await screen.findByTestId('todo-done-filter');

    items.getAll.mockClear();
    await fireEvent.click(screen.getByTestId('done-range-none'));

    // completed_since must exclude every completed item while leaving the
    // open-task side of the query untouched, so it has to be in the future.
    const requestedAt = Date.now();
    expect(items.getAll).toHaveBeenCalled();
    for (const call of items.getAll.mock.calls) {
      expect(call[0].completed_since).toBeTruthy();
      expect(new Date(call[0].completed_since).getTime()).toBeGreaterThan(requestedAt);
    }

    expect(JSON.parse(localStorage.getItem('todo-done-range-42'))).toEqual({
      range: 'none',
      customDate: '',
    });
  });

  it('restores the None selection from localStorage on remount', async () => {
    localStorage.setItem('todo-done-range-42', JSON.stringify({ range: 'none', customDate: '' }));

    render(TodoList, { props: { workspaceId: 42 } });
    await screen.findByTestId('todo-done-filter');

    expect(items.getAll).toHaveBeenCalledTimes(2); // personal + assigned loads
    for (const call of items.getAll.mock.calls) {
      expect(new Date(call[0].completed_since).getTime()).toBeGreaterThan(Date.now());
    }
  });
});
