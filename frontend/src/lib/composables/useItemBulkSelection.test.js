import { cleanup, render, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const {
  bulkUpdate,
  bulkTransition,
  bulkPatch,
  bulkSetLabels,
  getAssignableUsers,
  canEdit,
  successToast,
  warningToast,
} = vi.hoisted(() => ({
  bulkUpdate: vi.fn(),
  bulkTransition: vi.fn(),
  bulkPatch: vi.fn(),
  bulkSetLabels: vi.fn(),
  getAssignableUsers: vi.fn(),
  canEdit: vi.fn(() => true),
  successToast: vi.fn(),
  warningToast: vi.fn(),
}));

vi.mock('../api/items.js', () => ({ items: { bulkUpdate, bulkTransition, bulkPatch } }));
vi.mock('../api/misc.js', () => ({ labels: { bulkSetLabels } }));
vi.mock('../api/users.js', () => ({ getAssignableUsers }));
vi.mock('../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { canEdit },
}));
vi.mock('../stores/toasts.svelte.js', () => ({ successToast, warningToast }));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

import ItemBulkSelectionHarness from './ItemBulkSelectionHarness.svelte';

async function renderHarness(props = {}) {
  let selection;
  const result = render(ItemBulkSelectionHarness, {
    props: {
      onready: (next) => {
        selection = next;
      },
      ...props,
    },
  });
  await waitFor(() => expect(selection).toBeDefined());
  return { selection, ...result };
}

beforeEach(() => {
  canEdit.mockReturnValue(true);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('useItemBulkSelection', () => {
  it('toggles items and opens selection mode on first select', async () => {
    const { selection } = await renderHarness({ items: [{ id: 1 }, { id: 2 }] });

    expect(selection.selectionMode).toBe(false);
    expect(selection.selectedCount).toBe(0);

    selection.toggleSelected(1);
    await waitFor(() => expect([...selection.selectedIdSet]).toEqual([1]));
    expect(selection.selectionMode).toBe(true);

    selection.toggleSelected(1);
    await waitFor(() => expect(selection.selectedCount).toBe(0));
  });

  it('uses the last clicked item as the anchor for a shift-click range', async () => {
    const { selection } = await renderHarness({
      items: [{ id: 1 }, { id: 2 }, { id: 3 }, { id: 4 }],
    });
    selection.handleSelectionClick(2, { shiftKey: false });
    selection.handleSelectionClick(4, { shiftKey: true });

    await waitFor(() => expect(selection.selectedIdSet).toEqual(new Set([2, 3, 4])));
  });

  it('exits selection mode and clears the set', async () => {
    const { selection } = await renderHarness({ items: [{ id: 1 }] });
    selection.toggleSelected(1);
    await waitFor(() => expect(selection.selectedCount).toBe(1));

    selection.exitSelectionMode();

    await waitFor(() => expect(selection.selectionMode).toBe(false));
    expect(selection.selectedCount).toBe(0);
  });

  it('keeps only items that are still loaded and requires edit rights for all', async () => {
    canEdit.mockImplementation((workspaceId) => workspaceId === 1);
    const { selection, rerender } = await renderHarness({
      items: [
        { id: 1, workspace_id: 1 },
        { id: 2, workspace_id: 2 },
      ],
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    await waitFor(() => expect(selection.selectedCount).toBe(2));
    expect(selection.selectedItemsEditable).toBe(false);

    await rerender({
      items: [{ id: 2, workspace_id: 2 }],
      onready: () => {},
    });
    await waitFor(() => expect([...selection.selectedIdSet]).toEqual([2]));
  });

  it('bulk updates the selection, clears it, and reloads', async () => {
    bulkUpdate.mockResolvedValue({ updated_count: 2 });
    const reload = vi.fn();
    const { selection } = await renderHarness({
      items: [
        { id: 1, workspace_id: 1 },
        { id: 2, workspace_id: 1 },
      ],
      reload,
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    await selection.bulkUpdateFields({ priority_id: 5 });

    expect(bulkUpdate).toHaveBeenCalledWith([1, 2], { priority_id: 5 });
    expect(successToast).toHaveBeenCalledWith('collections.bulkUpdateSuccess');
    expect(selection.selectedCount).toBe(0);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('transitions the selection to a status and reports failures', async () => {
    bulkTransition.mockResolvedValue({ transitioned_count: 1, failed_count: 1 });
    const reload = vi.fn();
    const { selection } = await renderHarness({
      items: [
        { id: 1, workspace_id: 1 },
        { id: 2, workspace_id: 1 },
      ],
      reload,
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    await selection.bulkMoveToStatus(9);

    expect(bulkTransition).toHaveBeenCalledWith([1, 2], 9);
    expect(warningToast).toHaveBeenCalledWith('collections.bulkStatusPartial');
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('applies only the label delta common to the selection', async () => {
    bulkSetLabels.mockResolvedValue({ updated_count: 2, failed_count: 0 });
    const { selection } = await renderHarness({
      items: [
        { id: 1, workspace_id: 1, labels: [{ id: 10, name: 'Alpha' }] },
        {
          id: 2,
          workspace_id: 1,
          labels: [
            { id: 10, name: 'Alpha' },
            { id: 11, name: 'Beta' },
          ],
        },
      ],
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    selection.openBulkLabelsModal();

    await waitFor(() => expect(selection.bulkLabelNames).toEqual(['Alpha']));
    expect(selection.bulkLabelsModalOpen).toBe(true);

    // Drop the shared label and add a new one for the whole selection.
    selection.bulkLabelIds = [11];
    await selection.applyBulkLabels();

    expect(bulkSetLabels).toHaveBeenCalledWith([1, 2], { add: [11], remove: [10] });
    expect(selection.selectedCount).toBe(0);
  });

  it('applies only the milestone delta common to the selection', async () => {
    bulkPatch.mockResolvedValue({ updated_count: 2 });
    const reload = vi.fn();
    const { selection } = await renderHarness({
      items: [
        { id: 1, workspace_id: 1, milestones: [{ id: 10, name: 'Alpha' }] },
        {
          id: 2,
          workspace_id: 1,
          milestones: [
            { id: 10, name: 'Alpha' },
            { id: 11, name: 'Beta' },
          ],
        },
      ],
      reload,
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    await waitFor(() => expect(selection.selectedCount).toBe(2));
    selection.openBulkMilestoneModal();

    await waitFor(() => expect(selection.bulkMilestoneIds).toEqual([10]));
    expect(selection.bulkMilestoneModalOpen).toBe(true);

    // Drop the shared milestone and add a new one; item 2 keeps its extra one.
    selection.bulkMilestoneIds = [12];
    await selection.applyBulkMilestones();

    expect(bulkPatch).toHaveBeenCalledWith([
      { item_id: 1, set: { milestone_ids: [12] } },
      { item_id: 2, set: { milestone_ids: [11, 12] } },
    ]);
    expect(successToast).toHaveBeenCalledWith('collections.bulkMilestoneSuccess');
    expect(selection.selectedCount).toBe(0);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('loads assignable users for every selected workspace and intersects them', async () => {
    getAssignableUsers.mockImplementation(async (workspaceId) =>
      workspaceId === 1 ? [{ id: 10 }, { id: 11 }] : [{ id: 11 }, { id: 12 }]
    );
    const { selection } = await renderHarness({
      scopeWorkspaceId: () => null,
      items: [
        { id: 1, workspace_id: 1 },
        { id: 2, workspace_id: 2 },
      ],
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    await waitFor(() => expect(selection.selectedCount).toBe(2));

    selection.openBulkAssigneeModal();
    expect(selection.bulkAssigneeModalOpen).toBe(true);
    expect(selection.bulkAssigneeSpansWorkspaces).toBe(true);

    await waitFor(() => expect(selection.assignableUsers.map((user) => user.id)).toEqual([11]));
    expect(getAssignableUsers).toHaveBeenCalledWith(1);
    expect(getAssignableUsers).toHaveBeenCalledWith(2);
  });

  it('applies the chosen assignee and clears the selection', async () => {
    getAssignableUsers.mockResolvedValue([{ id: 10 }]);
    bulkUpdate.mockResolvedValue({ updated_count: 1 });
    const reload = vi.fn();
    const { selection } = await renderHarness({
      items: [{ id: 1, workspace_id: 1 }],
      reload,
    });

    selection.toggleSelected(1);
    await waitFor(() => expect(selection.selectedCount).toBe(1));

    selection.openBulkAssigneeModal();
    await waitFor(() => expect(selection.assignableUsers).toHaveLength(1));
    expect(selection.bulkAssigneeChosen).toBe(false);

    selection.bulkAssigneeId = 10;
    selection.bulkAssigneeChosen = true;
    await selection.applyBulkAssignee();

    expect(bulkUpdate).toHaveBeenCalledWith([1], { assignee_id: 10 });
    expect(selection.selectedCount).toBe(0);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('can clear the assignee across the selection', async () => {
    getAssignableUsers.mockResolvedValue([]);
    bulkUpdate.mockResolvedValue({ updated_count: 2 });
    const { selection } = await renderHarness({
      items: [
        { id: 1, workspace_id: 1 },
        { id: 2, workspace_id: 1 },
      ],
    });

    selection.toggleSelected(1);
    selection.toggleSelected(2);
    await waitFor(() => expect(selection.selectedCount).toBe(2));

    selection.openBulkAssigneeModal();
    await waitFor(() => expect(selection.assignableUsersLoading).toBe(false));
    selection.bulkAssigneeId = null;
    selection.bulkAssigneeChosen = true;
    await selection.applyBulkAssignee();

    expect(bulkUpdate).toHaveBeenCalledWith([1, 2], { assignee_id: null });
  });
});
