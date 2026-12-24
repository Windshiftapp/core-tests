import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key,
  i18n: { locale: 'en-US' },
}));

import CardFieldChip from '../features/collections/CardFieldChip.svelte';
import Harness from './tooltipReviewHarness.svelte';

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe('Tooltip follow-up review', () => {
  test('keeps the caller id on the button when a titled button is disabled', async () => {
    const { rerender } = render(Harness, { props: { disabled: false } });
    await rerender({ disabled: true });

    const matches = document.querySelectorAll('#test-run');
    expect(matches).toHaveLength(1);
    expect(matches[0].tagName).toBe('BUTTON');
  });

  test('cancels a delayed open scheduled before suppression begins', async () => {
    vi.useFakeTimers();
    const { rerender } = render(Harness, { props: { suppressOpen: false } });

    const trigger = screen.getByText('Target').closest('[role="button"]');
    await fireEvent.focus(trigger);

    await rerender({ suppressOpen: true });
    await rerender({ suppressOpen: false });

    vi.advanceTimersByTime(1000);
    await Promise.resolve();

    expect(screen.queryByTestId('tooltip')).not.toBeInTheDocument();
  });

  test('an overflow label chip owns activation instead of opening the card', async () => {
    const { container } = render(CardFieldChip, {
      props: {
        cardField: { field_type: 'system', field_identifier: 'labels' },
        item: {
          labels: [
            { id: 1, name: 'One', color: '#111111' },
            { id: 2, name: 'Two', color: '#222222' },
            { id: 3, name: 'Three', color: '#333333' },
            { id: 4, name: 'Four', color: '#444444' },
          ],
        },
      },
    });

    const parentClick = vi.fn();
    container.addEventListener('click', parentClick);
    const overflow = screen.getByText('+1');
    const disclosure = overflow.closest('[role="button"]');

    await fireEvent.click(overflow);
    await fireEvent.keyDown(disclosure, { key: 'Enter' });
    await fireEvent.keyDown(disclosure, { key: ' ' });

    expect(parentClick).not.toHaveBeenCalled();
  });
});
