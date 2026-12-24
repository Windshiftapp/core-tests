import { fireEvent, render, screen } from '@testing-library/svelte';
import Clock from '@lucide/svelte/icons/clock';
import { describe, expect, it, vi } from 'vitest';
import DropdownMenu from './DropdownMenu.svelte';

describe('DropdownMenu trigger open state', () => {
  it('marks the trigger open without overriding an active segment surface', () => {
    render(DropdownMenu, {
      props: {
        isOpen: true,
        triggerText: 'Sort: Bubble',
        triggerActive: true,
        triggerTestid: 'sort-trigger',
        items: [{ id: 'rank', title: 'Rank mode', onClick: () => {} }],
      },
    });

    const trigger = screen.getByTestId('sort-trigger');
    expect(trigger).toHaveAttribute('data-open', 'true');
    expect(trigger).toHaveAttribute('data-active', 'true');
    expect(trigger.className).toContain('menu-trigger');
    expect(trigger.getAttribute('style') || '').not.toContain('background-color');
  });

  it('omits data-active for a trigger that is not an active segment', () => {
    render(DropdownMenu, {
      props: {
        isOpen: true,
        triggerText: 'Sort',
        triggerTestid: 'sort-trigger',
        items: [{ id: 'rank', title: 'Rank mode', onClick: () => {} }],
      },
    });

    const trigger = screen.getByTestId('sort-trigger');
    expect(trigger).toHaveAttribute('data-open', 'true');
    expect(trigger).not.toHaveAttribute('data-active');
  });
});

describe('DropdownMenu trigger click propagation', () => {
  it('bubbles the trigger click so document-level outside-click handling can run', async () => {
    const documentClick = vi.fn();
    document.addEventListener('click', documentClick);
    try {
      render(DropdownMenu, {
        props: {
          triggerText: 'Menu',
          triggerTestid: 'menu-trigger',
          items: [{ id: 'one', title: 'One', onClick: () => {} }],
        },
      });

      await fireEvent.click(screen.getByTestId('menu-trigger'));

      expect(documentClick).toHaveBeenCalledTimes(1);
    } finally {
      document.removeEventListener('click', documentClick);
    }
  });

  it('marks the trigger so clickable containers can ignore menu clicks', () => {
    render(DropdownMenu, {
      props: {
        triggerText: 'Menu',
        triggerTestid: 'menu-trigger',
        items: [{ id: 'one', title: 'One', onClick: () => {} }],
      },
    });

    expect(screen.getByTestId('menu-trigger')).toHaveAttribute('data-menu-trigger');
  });
});

describe('DropdownMenu selected items', () => {
  it('keeps labels aligned and places the selected checkmark after the label', () => {
    render(DropdownMenu, {
      props: {
        isOpen: true,
        triggerText: 'Width',
        items: [
          { id: 'third', title: 'Third', onClick: () => {} },
          { id: 'two-thirds', title: 'Two-thirds', selected: true, onClick: () => {} },
          { id: 'full', title: 'Full', onClick: () => {} },
        ],
      },
    });

    const menu = screen.getByRole('menu');
    const items = [...menu.querySelectorAll('[data-menu-item]')];

    expect(items).toHaveLength(3);
    expect(items.map((item) => item.firstElementChild.className)).toEqual([
      'flex-1 text-left',
      'flex-1 text-left',
      'flex-1 text-left',
    ]);
    expect(items[1].lastElementChild.tagName).toBe('svg');
    expect(items[0].lastElementChild.tagName).toBe('DIV');
    expect(items[2].lastElementChild.tagName).toBe('DIV');
  });
});

describe('DropdownMenu group item icons', () => {
  it('inherits the row color instead of forcing the subtle icon color', () => {
    render(DropdownMenu, {
      props: {
        isOpen: true,
        triggerText: 'Menu',
        items: [
          {
            type: 'group',
            items: [{ id: 'time', title: 'Time & Projects', icon: Clock, onClick: () => {} }],
          },
        ],
      },
    });

    const row = screen.getByText('Time & Projects').closest('[data-menu-item]');
    const icon = row.querySelector('svg');
    expect(icon.getAttribute('style') || '').not.toContain('--ds-icon-subtle');
  });
});
