import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { fromStore, writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../stores/itemDetailStore.svelte.js', () => ({
  itemDetailStore: { saveField: vi.fn() },
}));
vi.mock('../../stores/toasts.svelte.js', () => ({ successToast: vi.fn() }));
vi.mock('../../api/agentRuns.js', () => ({ agentRuns: { usage: vi.fn() } }));
vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 1 } },
}));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key, i18n: { locale: 'en' } }));
vi.mock('./activityAttributionData.js', () => ({
  loadAttributedItemHistory: vi.fn(),
  agentOwnerName: () => '',
  historyTelemetryRunIDs: () => [],
  isAIChatAttributed: () => false
}));

import { itemDetailStore } from '../../stores/itemDetailStore.svelte.js';
import { loadAttributedItemHistory } from './activityAttributionData.js';
import ItemHistory from './ItemHistory.svelte';

afterEach(cleanup);

describe('ItemHistory description restore', () => {
  const previous = `# Notes\n\n${'Original **Markdown**. '.repeat(10)}\nLast line`;
  const current = '# Notes\n\nLatest edit\nLast line';
  const change = {
    item_id: 42,
    changed_at: '2026-10-16T19:26:30Z',
    field_name: 'description',
    old_value: previous,
    new_value: 'Intermediate edit',
  };

  beforeEach(() => {
    vi.clearAllMocks();
    itemDetailStore.item = { id: 42, description: current };
    itemDetailStore.editing = { description: { active: false } };
    itemDetailStore.saving = false;
    loadAttributedItemHistory.mockResolvedValue([
      change,
      { ...change, field_name: 'title' },
      { ...change, old_value: '', new_value: previous },
    ]);
  });

  async function compare(canEdit = true) {
    render(ItemHistory, { itemId: 42, canEdit });
    await fireEvent.click(await screen.findByTestId('item-history-compare-description'));
  }

  it('compares against the live description and saves only the full previous Markdown on confirmation', async () => {
    await compare();
    expect(screen.getByTestId('item-history-previous-description').textContent).toBe(previous);
    expect(screen.getByTestId('item-history-current-description').textContent).toBe(current);
    expect(itemDetailStore.saveField).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByTestId('item-history-restore-description'));
    expect(itemDetailStore.saveField).toHaveBeenCalledExactlyOnceWith('description', previous);
    await waitFor(() => expect(loadAttributedItemHistory).toHaveBeenCalledTimes(2));
    expect(screen.queryByTestId('item-history-restore-description')).toBeNull();
  });

  it('lets a viewer inspect the full text without offering restore', async () => {
    await compare(false);
    expect(screen.getByTestId('item-history-previous-description').textContent).toBe(previous);
    expect(screen.queryByTestId('item-history-restore-description')).toBeNull();
  });

  it('protects an open description draft', async () => {
    itemDetailStore.editing.description.active = true;
    await compare();
    expect(screen.getByTestId('item-history-restore-description')).toBeDisabled();
  });

  it('blocks a stale restore when another edit arrives during comparison', async () => {
    const description = fromStore(writable(current));
    itemDetailStore.item = {
      id: 42,
      get description() {
        return description.current;
      },
    };
    await compare();
    const restore = screen.getByTestId('item-history-restore-description');
    expect(restore).toBeEnabled();
    description.current = 'Newer edit';
    expect(await screen.findByText('items.descriptionComparisonStale')).toBeVisible();
    expect(restore).toBeDisabled();
  });

  it('keeps the comparison open after a rejected save without refreshing history', async () => {
    itemDetailStore.saveField.mockRejectedValueOnce(new Error('Permission denied'));
    await compare();
    await fireEvent.click(screen.getByTestId('item-history-restore-description'));
    expect(await screen.findByText('Permission denied')).toBeVisible();
    expect(screen.getByTestId('item-history-restore-description')).toBeEnabled();
    expect(loadAttributedItemHistory).toHaveBeenCalledTimes(1);
  });
});

// A merge writes one history row per side: the canonical names the duplicate
// that was folded in, the duplicate names the canonical. Both carry the other
// ticket's key in resolved_new_value, so the timeline can render a single
// reference line instead of "None -> 2788".
describe('ItemHistory merge entries', () => {
  it('renders a canonical merge entry as the merged duplicate key', async () => {
    loadAttributedItemHistory.mockResolvedValue([
      {
        item_id: 2788,
        changed_at: '2026-10-16T19:26:30Z',
        user_id: 1,
        user_name: 'Stefan Ernst',
        field_name: 'merged_item_id',
        old_value: null,
        new_value: '2763',
        resolved_new_value: 'WI-1763'
      }
    ]);

    render(ItemHistory, { itemId: 2788 });

    const action = await screen.findByText('merged duplicate');
    expect(action).toHaveClass('action');
    expect(screen.getByText('WI-1763')).toHaveClass('new');
    expect(screen.queryByText('None')).toBeNull();
  });

  it('renders a duplicate merge entry as the canonical key', async () => {
    loadAttributedItemHistory.mockResolvedValue([
      {
        item_id: 2763,
        changed_at: '2026-10-16T19:26:30Z',
        user_id: 1,
        user_name: 'Stefan Ernst',
        field_name: 'merged_into_item_id',
        old_value: null,
        new_value: '2788',
        resolved_new_value: 'WI-1782'
      }
    ]);

    render(ItemHistory, { itemId: 2763 });

    expect(await screen.findByText('merged into')).toHaveClass('action');
    expect(screen.getByText('WI-1782')).toHaveClass('new');
    expect(screen.queryByText('None')).toBeNull();
  });
});

// Custom fields are keyed cf_<id>; the server resolves both the field label and
// the reference value, so the timeline must render those instead of the key.
describe('ItemHistory custom fields', () => {
  it('renders the resolved field label and value', async () => {
    loadAttributedItemHistory.mockResolvedValue([
      {
        item_id: 1,
        changed_at: '2026-10-16T19:26:30Z',
        user_id: 1,
        user_name: 'Stefan Ernst',
        field_name: 'cf_42',
        old_value: '1',
        new_value: '2',
        resolved_field_name: 'Severity',
        resolved_old_value: 'Low',
        resolved_new_value: 'High'
      }
    ]);

    render(ItemHistory, { itemId: 1 });

    expect(await screen.findByText('changed Severity')).toHaveClass('action');
    expect(screen.getByText('High')).toHaveClass('new');
    expect(screen.queryByText(/cf 42/)).toBeNull();
  });
});

// A workspace move stores the source key in old_value and the destination key
// in the new_value JSON, not as a raw old -> new pair.
describe('ItemHistory workspace moves', () => {
  it('renders the source and destination keys', async () => {
    loadAttributedItemHistory.mockResolvedValue([
      {
        item_id: 1,
        changed_at: '2026-10-16T19:26:30Z',
        user_id: 1,
        user_name: 'Stefan Ernst',
        field_name: 'workspace_move',
        old_value: 'OLD-3',
        new_value: JSON.stringify({ old_key: 'OLD-3', new_key: 'NEW-7', fields: {} })
      }
    ]);

    render(ItemHistory, { itemId: 1 });

    expect(await screen.findByText('moved workspace')).toHaveClass('action');
    expect(screen.getByText('OLD-3')).toHaveClass('old');
    expect(screen.getByText('NEW-7')).toHaveClass('new');
  });
});
