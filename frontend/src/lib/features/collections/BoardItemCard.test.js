import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { flushSync } from 'svelte';
import { toStore } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

vi.mock('../sla/slaState.js', () => ({
  getItemSLA: vi.fn(),
  getSLAThresholds: vi.fn(),
  onSLAThresholdsInvalidated: vi.fn(() => () => {}),
}));

import { getItemSLA, getSLAThresholds } from '../sla/slaState.js';
import BoardItemCard from './BoardItemCard.svelte';
import { createBoardCardRegistry } from './boardCardRegistry.js';

function flushEffects() {
  return new Promise((resolve) => queueMicrotask(resolve));
}

beforeEach(() => {
  vi.clearAllMocks();
  getSLAThresholds.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('BoardItemCard metadata footer', () => {
  function renderCard() {
    return render(BoardItemCard, {
      props: {
        item: {
          id: 42,
          workspace_key: 'WIND',
          workspace_item_number: 42,
          title: 'Footer-only metadata',
          item_type_id: 7,
        },
        workspace: { id: 1, key: 'WIND' },
        itemTypes: [{ id: 7, name: 'Story', icon: 'BookOpen', color: '#8b5cf6' }],
      },
    });
  }

  test('renders a one-line card without a footer divider', () => {
    renderCard();

    const footer = screen.getByTestId('board-card-footer-42');

    expect(footer).not.toHaveClass('border-t');
    expect(footer).not.toHaveAttribute('style');
  });

  test('always groups the colored item type icon and sans-serif key at the left', () => {
    renderCard();

    const footer = screen.getByTestId('board-card-footer-42');
    const leftMetadata = footer.firstElementChild;
    const typeIcon = screen.getByTestId('board-card-type-icon-42');
    const itemKey = within(footer).getByText('WIND-42');

    expect(leftMetadata).toContainElement(typeIcon);
    expect(leftMetadata).toContainElement(itemKey);
    expect(typeIcon).toHaveAttribute('title', 'Story');
    expect(itemKey).not.toHaveClass('font-mono');
    expect(screen.queryByTitle('Item type')).not.toBeInTheDocument();
    expect(screen.queryByText('Story')).not.toBeInTheDocument();
  });
});

describe('BoardItemCard item type icon', () => {
  test('renders the server-provided type icon when the workspace catalog omits the type', () => {
    render(BoardItemCard, {
      props: {
        item: {
          id: 88,
          workspace_key: 'WIND',
          workspace_item_number: 88,
          title: 'Excluded type card',
          item_type_id: 1,
          item_type_name: 'Initiative',
          item_type_icon: 'Target',
          item_type_color: '#7c3aed',
        },
        workspace: { id: 1, key: 'WIND' },
        // The workspace catalog intentionally omits types outside the effective
        // configuration set; the card must still render the real icon.
        itemTypes: [{ id: 2, name: 'Epic', icon: 'Zap', color: '#2563eb' }],
      },
    });

    const icon = screen.getByTestId('board-card-type-icon-88');
    expect(icon.querySelector('svg')).toHaveClass('lucide-target');
    expect(icon.querySelector('svg')).not.toHaveClass('lucide-file-text');
    expect(icon).toHaveAttribute('title', 'Initiative');
  });
});

describe('BoardItemCard SLA card field', () => {
  const item = {
    id: 42,
    workspace_id: 7,
    workspace_key: 'WIND',
    workspace_item_number: 42,
    title: 'SLA-gated card',
  };

  test('does not read SLA state or mount the badge when the field is not configured', async () => {
    render(BoardItemCard, { props: { item, cardFields: [] } });
    await flushEffects();

    expect(screen.queryByTestId('board-card-sla-42')).not.toBeInTheDocument();
    expect(getItemSLA).not.toHaveBeenCalled();
    expect(getSLAThresholds).not.toHaveBeenCalled();
  });

  test('mounts the badge and reads SLA state only when the SLA card field is configured', async () => {
    getItemSLA.mockResolvedValue([
      {
        metric_id: 1,
        display_format: 'time',
        ongoing: {
          cycle_no: 1,
          breached: true,
          paused: false,
          within_calendar_hours: true,
          elapsed_ms: 3600001,
          goal_duration_ms: 3600000,
          remaining_ms: -1,
        },
      },
    ]);

    render(BoardItemCard, {
      props: {
        item,
        cardFields: [{ field_type: 'system', field_identifier: 'sla', display_order: 0 }],
      },
    });

    expect(await screen.findByTestId('board-card-sla-42')).toBeInTheDocument();
    expect(getItemSLA).toHaveBeenCalledWith(42, 7);
  });
});

describe('BoardItemCard viewport gating', () => {
  const item = {
    id: 42,
    workspace_id: 7,
    workspace_key: 'WIND',
    workspace_item_number: 42,
    title: 'Viewport-gated card',
  };
  const slaField = [{ field_type: 'system', field_identifier: 'sla', display_order: 0 }];

  test('does not read SLA state for an offscreen card', async () => {
    render(BoardItemCard, { props: { item, cardFields: slaField, visible: false } });
    await flushEffects();

    expect(getItemSLA).not.toHaveBeenCalled();
    expect(getSLAThresholds).not.toHaveBeenCalled();
  });

  test('shares one observer and publishes a single visibility update per batch', async ({
    onTestFinished,
  }) => {
    let callback;
    const observers = new Set();
    const disconnect = vi.fn();
    const unobserve = vi.fn();
    let options;
    const observed = [];
    class FakeIntersectionObserver {
      unobserve = unobserve;
      disconnect = disconnect;

      constructor(next, nextOptions) {
        callback = next;
        options = nextOptions;
      }
      observe(element) {
        observers.add(this);
        observed.push(element);
      }
    }
    vi.stubGlobal('IntersectionObserver', FakeIntersectionObserver);
    const cards = createBoardCardRegistry();
    const update = vi.fn();
    const unsubscribe = toStore(() => [...cards.visibleIds]).subscribe(update);
    onTestFinished(unsubscribe);

    const { unmount } = render(BoardItemCard, {
      props: { item, registerElement: cards.register },
    });
    render(BoardItemCard, {
      props: { item: { ...item, id: 43 }, registerElement: cards.register },
    });
    await flushEffects();

    const element = screen.getByTestId('board-item-42');
    const second = screen.getByTestId('board-item-43');
    expect(observed).toEqual([element, second]);
    expect(observers.size).toBe(1);
    expect(options).toEqual({ rootMargin: '200px', threshold: 0 });

    update.mockClear();
    callback([
      { target: element, isIntersecting: true },
      { target: second, isIntersecting: true },
    ]);
    flushSync();
    callback([{ target: second, isIntersecting: true }]);
    flushSync();
    expect(update.mock.calls).toEqual([[[42, 43]]]);

    unmount();
    expect(unobserve).toHaveBeenCalledWith(element);
    expect(disconnect).not.toHaveBeenCalled();
    expect([...cards.visibleIds]).toEqual([43]);
    callback([
      { target: element, isIntersecting: true },
      { target: second, isIntersecting: false },
    ]);
    expect(cards.visibleIds.size).toBe(0);
    expect(cards.get(43)).toBe(second);
    cards.destroy();
    expect(disconnect).toHaveBeenCalledOnce();
  });

  test('keeps a moved card registered when its old lane unmounts without observer support', () => {
    vi.stubGlobal('IntersectionObserver', undefined);
    const cards = createBoardCardRegistry();
    const first = cards.register(document.createElement('div'), item.id);
    const replacement = document.createElement('div');
    const second = cards.register(replacement, item.id);
    first.destroy();
    expect(cards.get(item.id)).toBe(replacement);
    expect([...cards.visibleIds]).toEqual([item.id]);
    second.destroy();
    expect(cards.get(item.id)).toBeUndefined();
    expect(cards.visibleIds.size).toBe(0);
    cards.destroy();
  });
});

describe('BoardItemCard configured fields', () => {
  test('renders global labels returned on the item', () => {
    render(BoardItemCard, {
      props: {
        item: {
          id: 42,
          workspace_key: 'WIND',
          workspace_item_number: 42,
          title: 'Labelled item',
          labels: [{ id: 9, name: 'Customer', color: '#2563eb' }],
        },
        cardFields: [{ field_type: 'system', field_identifier: 'labels', display_order: 0 }],
      },
    });

    expect(screen.getByText('Customer')).toBeInTheDocument();
    expect(screen.getByTitle('Label')).toBeInTheDocument();
  });
});

describe('BoardItemCard selection mode', () => {
  const item = {
    id: 42,
    workspace_key: 'WIND',
    workspace_item_number: 42,
    title: 'Selectable card',
  };

  test('renders no selection control and stays fully opaque when mode is off', () => {
    render(BoardItemCard, { props: { item, onselect: vi.fn() } });

    const card = screen.getByTestId('board-item-42');
    expect(card).toHaveAttribute('data-selection-mode', 'false');
    expect(screen.queryByTestId('board-card-select-42')).not.toBeInTheDocument();
  });

  test('renders the selection control and marks the card as selectable in selection mode', () => {
    render(BoardItemCard, {
      props: { item, onselect: vi.fn(), selectionMode: true },
    });

    const card = screen.getByTestId('board-item-42');
    expect(card).toHaveAttribute('data-selection-mode', 'true');
    expect(card).toHaveAttribute('data-selected', 'false');
    expect(screen.getByTestId('board-card-select-42')).toBeInTheDocument();
  });

  test('reflects the selected state on the card and its control', () => {
    render(BoardItemCard, {
      props: { item, onselect: vi.fn(), selectionMode: true, selected: true },
    });

    expect(screen.getByTestId('board-item-42')).toHaveAttribute('data-selected', 'true');
    expect(screen.getByTestId('board-card-select-42')).toHaveAttribute('aria-pressed', 'true');
  });

  test('toggles selection instead of opening when the card body is clicked in selection mode', async () => {
    const onselect = vi.fn();
    const onopen = vi.fn();
    render(BoardItemCard, {
      props: { item, onselect, onopen, selectionMode: true },
    });

    await fireEvent.click(screen.getByTestId('board-item-42'));

    expect(onselect).toHaveBeenCalledTimes(1);
    expect(onselect).toHaveBeenCalledWith(42, expect.anything());
    expect(onopen).not.toHaveBeenCalled();
  });

  test('opens the card when clicked while selection mode is off', async () => {
    const onselect = vi.fn();
    const onopen = vi.fn();
    render(BoardItemCard, { props: { item, onselect, onopen } });

    await fireEvent.click(screen.getByTestId('board-item-42'));

    expect(onopen).toHaveBeenCalledTimes(1);
    expect(onselect).not.toHaveBeenCalled();
  });

  test('opens without toggling selection when the item key is clicked in selection mode', async () => {
    const onselect = vi.fn();
    const onopen = vi.fn();
    render(BoardItemCard, {
      props: { item, onselect, onopen, selectionMode: true },
    });

    await fireEvent.click(screen.getByText('WIND-42'));

    expect(onopen).toHaveBeenCalledTimes(1);
    expect(onselect).not.toHaveBeenCalled();
  });
});

describe('BoardItemCard action menu trigger', () => {
  const item = {
    id: 42,
    workspace_key: 'WIND',
    workspace_item_number: 42,
    title: 'Card with action menu',
  };

  test('does not open the card when the move menu trigger is clicked', async () => {
    const onopen = vi.fn();
    render(BoardItemCard, { props: { item, onopen } });

    await fireEvent.click(screen.getByTestId('board-card-move-menu-42'));

    expect(onopen).not.toHaveBeenCalled();
  });

  test('does not toggle selection when the move menu trigger is clicked in selection mode', async () => {
    const onselect = vi.fn();
    render(BoardItemCard, { props: { item, onselect, selectionMode: true } });

    await fireEvent.click(screen.getByTestId('board-card-move-menu-42'));

    expect(onselect).not.toHaveBeenCalled();
  });
});

describe('BoardItemCard user field avatars', () => {
  const users = [
    { id: 1, first_name: 'Black', last_name: 'Jack', username: 'blackjack', avatar_url: null },
    { id: 2, first_name: 'Bob', last_name: 'Smith', username: 'bob', avatar_url: null },
    { id: 3, first_name: 'Cara', last_name: 'Jones', username: 'cara', avatar_url: null },
    { id: 4, first_name: 'Dana', last_name: 'Lee', username: 'dana', avatar_url: null },
  ];
  const reviewers = { id: 5, name: 'Reviewers', field_type: 'multi_user' };

  function userCardField(displayMode) {
    return {
      field_identifier: 'custom_field_5',
      field_type: 'custom',
      display_order: 0,
      display_mode: displayMode,
    };
  }

  function renderCard({ displayMode = 'avatar', assigneeId = null, userIds = [] } = {}) {
    return render(BoardItemCard, {
      props: {
        item: {
          id: 42,
          workspace_key: 'WIND',
          workspace_item_number: 42,
          title: 'User field card',
          assignee_id: assigneeId,
          custom_field_values: {
            5: userIds.map((id) => ({
              id,
              name: users.find((user) => user.id === id)?.first_name,
            })),
          },
        },
        cardFields: [userCardField(displayMode)],
        customFieldDefinitions: [reviewers],
        users,
      },
    });
  }

  test('renders user-field users as footer avatars instead of a text chip', () => {
    renderCard({ assigneeId: 1, userIds: [2] });

    const group = screen.getByTestId('board-card-avatars-42');
    expect(within(group).getByTitle('Black Jack')).toBeInTheDocument();
    expect(within(group).getByTitle('Bob Smith')).toBeInTheDocument();
    expect(screen.queryByText('Bob Smith')).not.toBeInTheDocument();
  });

  test('keeps text labels when the field display mode is text', () => {
    renderCard({ displayMode: 'text', assigneeId: 1, userIds: [2] });

    expect(screen.getByText('Bob Smith')).toBeInTheDocument();
    const group = screen.getByTestId('board-card-avatars-42');
    expect(within(group).queryByTitle('Bob Smith')).not.toBeInTheDocument();
  });

  test('does not duplicate a user who is both assignee and in the user field', () => {
    renderCard({ assigneeId: 1, userIds: [1, 2] });

    const group = screen.getByTestId('board-card-avatars-42');
    expect(within(group).getAllByTitle('Black Jack')).toHaveLength(1);
    expect(within(group).getByTitle('Bob Smith')).toBeInTheDocument();
    expect(group.children).toHaveLength(2);
  });

  test('caps the avatar group and shows how many more users are assigned', () => {
    renderCard({ assigneeId: 1, userIds: [2, 3, 4] });

    const group = screen.getByTestId('board-card-avatars-42');
    expect(group.children).toHaveLength(4);
    expect(screen.getByTestId('board-card-avatar-overflow-42')).toHaveTextContent('+1');
    expect(screen.getByTestId('board-card-avatar-overflow-42')).toHaveAttribute(
      'title',
      'Dana Lee'
    );
  });

  test('keeps distinct accounts that share a display name', () => {
    const sameNameUsers = [
      { id: 1, first_name: 'Alex', last_name: 'Lee', username: 'alex.one' },
      { id: 6, first_name: 'Alex', last_name: 'Lee', username: 'alex.two' },
    ];
    render(BoardItemCard, {
      props: {
        item: {
          id: 7,
          workspace_key: 'WIND',
          workspace_item_number: 7,
          title: 'Same-name card',
          assignee_id: 1,
          custom_field_values: { 5: [{ id: 6, name: 'Alex Lee' }] },
        },
        cardFields: [userCardField('avatar')],
        customFieldDefinitions: [reviewers],
        users: sameNameUsers,
      },
    });

    const group = screen.getByTestId('board-card-avatars-7');
    expect(group.children).toHaveLength(2);
    expect(within(group).getAllByTitle('Alex Lee')).toHaveLength(2);
  });
});
