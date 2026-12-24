// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import CalendarGrid from '../pickers/CalendarGrid.svelte';
import * as settings from './calendar.svelte.js';

afterEach(() => {
  cleanup();
  settings.setWeekStartPreference?.('auto');
});

describe('week start preference', () => {
  it('resolves locale defaults independently of the calendar system', () => {
    expect(settings.resolveWeekStart('en-US')).toBe(0);
    expect(settings.resolveWeekStart('de-DE')).toBe(1);
    expect(settings.resolveWeekStart('fa-IR')).toBe(6);
    settings.setWeekStartPreference('friday');
    expect(settings.resolveWeekStart('de-DE')).toBe(5);
    settings.setWeekStartPreference('invalid');
    expect(settings.getWeekStartPreference()).toBe('auto');
  });

  it.each(['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'])(
    'aligns local week boundaries: %s',
    (day) => {
      settings.setWeekStartPreference(day);
      const input = new Date(2026, 0, 1, 15, 30);
      const start = settings.startOfPreferredWeek(input, 'en-US');
      expect(start.getDay()).toBe(settings.WEEKDAYS.indexOf(day));
      expect(start.getHours()).toBe(0);
      expect(start <= input).toBe(true);
      expect(input.getTime() - start.getTime()).toBeLessThan(7 * 86400000);
      expect(input.getHours()).toBe(15);
    }
  );

  it.each([
    ['en-US', 'gregory'],
    ['de-DE', 'gregory'],
    ['fa-IR', 'persian'],
  ])('updates mounted grids without losing selection: %s / %s', async (locale, calendarId) => {
    render(CalendarGrid, {
      props: { locale, calendarId, value: '2025-03-20', dataTestid: 'grid' },
    });
    settings.setWeekStartPreference('friday');
    await waitFor(() => {
      const firstDay = screen.getByTestId('grid').querySelector('tbody td');
      const iso = firstDay.getAttribute('data-testid').slice(-10);
      expect(new Date(`${iso}T12:00:00Z`).getUTCDay()).toBe(5);
    });
    expect(screen.getByTestId('grid-day-2025-03-20').getAttribute('aria-selected')).toBe('true');
    await fireEvent.click(screen.getByTestId('grid-next'));
    expect(
      screen.getByTestId('grid').querySelector('tbody td').getAttribute('data-testid')
    ).not.toContain('2025-02');
  });
});
