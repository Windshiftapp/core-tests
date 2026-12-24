import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, test, vi } from 'vitest';
import { selectCalendarDate } from '../test-support/calendar.js';

vi.mock('../stores/i18n.svelte.js', () => ({
  i18n: { locale: 'en-US' },
  t: (key) => key,
}));

import InlineDateEditor from './InlineDateEditor.svelte';

describe('InlineDateEditor', () => {
  test('saves the date-only value required by the item update endpoint', async () => {
    const onsave = vi.fn();
    render(InlineDateEditor, {
      props: { value: '2026-08-12T00:00:00Z', onsave },
    });

    await fireEvent.click(screen.getByRole('button'));
    expect(screen.getByTestId('inline-date-input')).toHaveTextContent('August 12, 2026');
    await selectCalendarDate('inline-date-input', '2026-08-15');
    await fireEvent.click(screen.getByTitle('editors.saveEnter'));

    expect(onsave).toHaveBeenCalledWith({ value: '2026-08-15' });
  });
});
