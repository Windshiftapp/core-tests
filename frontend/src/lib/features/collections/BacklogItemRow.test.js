import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../items/WorkItemRow.svelte', () => import('./BacklogWorkItemRowStub.svelte'));
vi.mock('./BacklogItemActions.svelte', () => import('./EmptyBacklogChild.svelte'));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { canEdit: (id) => id === 20 },
}));

import BacklogRowContextHarness from './BacklogRowContextHarness.svelte';

function baseProps(overrides = {}) {
  return {
    item: { id: 7, title: 'Alpha', workspace_id: 20 },
    sectionId: 'unassigned',
    workspace: null,
    itemTypes: [],
    statuses: [],
    statusCategories: [],
    styles: {},
    dragState: new Map(),
    deferred: false,
    ...overrides,
  };
}

afterEach(cleanup);

function selectionFor(ids = []) {
  return {
    selectionMode: ids.length > 0,
    selectedIds: [...ids],
    selectedIdSet: new Set(ids),
    handleSelectionClick: vi.fn(),
  };
}

function renderRow({ selection = selectionFor(), ...props } = {}) {
  return render(BacklogRowContextHarness, {
    props: {
      selection,
      rowProps: baseProps({ dragKey: `row-${props.item?.id ?? 7}`, ...props }),
    },
  });
}

describe('BacklogItemRow selection', () => {
  it('shows the drag handle and opens the item outside selection mode', async () => {
    const onOpenItem = vi.fn();
    renderRow({ onOpenItem });

    expect(screen.getByTestId('backlog-drag-7')).toBeInTheDocument();
    expect(screen.queryByTestId('backlog-row-select-7')).not.toBeInTheDocument();

    await fireEvent.click(screen.getByTestId('backlog-row-7'));

    expect(onOpenItem).toHaveBeenCalledWith(7, expect.anything());
  });

  it('replaces the drag handle with a checkbox in selection mode', () => {
    const selection = selectionFor([7]);
    renderRow({ selection });

    expect(screen.getByTestId('backlog-row-select-7')).toHaveAttribute('aria-pressed', 'true');
    expect(screen.queryByTestId('backlog-drag-7')).not.toBeInTheDocument();

    const row = screen.getByTestId('backlog-item');
    expect(row).toHaveAttribute('data-selection-mode', 'true');
    expect(row).toHaveAttribute('data-selected', 'true');
  });

  it('toggles selection through the shared selection instance', async () => {
    const selection = selectionFor([9]);
    const onOpenItem = vi.fn();
    renderRow({ selection, onOpenItem });

    await fireEvent.click(screen.getByTestId('backlog-row-7'));

    expect(selection.handleSelectionClick).toHaveBeenCalledWith(7, expect.anything(), 'row-7');
    expect(onOpenItem).not.toHaveBeenCalled();
  });

  it('extends the selection through the mounted view range action on shift-click', async () => {
    const selection = selectionFor();
    const onOpenItem = vi.fn();
    renderRow({ selection, onOpenItem });

    await fireEvent.click(screen.getByTestId('backlog-row-7'), { shiftKey: true });

    expect(selection.handleSelectionClick).toHaveBeenCalledWith(7, expect.objectContaining({ shiftKey: true }), 'row-7');
    expect(onOpenItem).not.toHaveBeenCalled();
  });

  it('selects from the checkbox without opening the item', async () => {
    const selection = selectionFor([9]);
    const onOpenItem = vi.fn();
    renderRow({ selection, onOpenItem });

    await fireEvent.click(screen.getByTestId('backlog-row-select-7'));

    expect(selection.handleSelectionClick).toHaveBeenCalledWith(7, expect.anything(), 'row-7');
    expect(onOpenItem).not.toHaveBeenCalled();
  });

  it('keeps each backlog context on its own selection instance', async () => {
    const first = selectionFor([9]);
    const second = selectionFor([9]);
    renderRow({ selection: first, item: { id: 7, title: 'Alpha' } });
    renderRow({ selection: second, item: { id: 8, title: 'Beta' } });

    await fireEvent.click(screen.getByTestId('backlog-row-select-7'));

    expect(first.handleSelectionClick).toHaveBeenCalledWith(7, expect.anything(), 'row-7');
    expect(second.handleSelectionClick).not.toHaveBeenCalled();
  });
});
