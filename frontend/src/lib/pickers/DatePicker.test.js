// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import Input from '../components/Input.svelte';
import InlineDateEditor from '../editors/InlineDateEditor.svelte';
import { setProfileTimezone } from '../stores/calendar.svelte.js';
import { i18n } from '../stores/i18n.svelte.js';
import DatePicker from './DatePicker.svelte';

vi.mock('../utils/serverClock.js', () => ({ serverNow: () => new Date('2025-03-20T12:00:00Z') }));

beforeEach(async () => {
  await i18n.setLocale('en');
});
afterEach(cleanup);

describe('shared date picker', () => {
  it('highlights and commits the profile day when it differs from the browser', async ({ onTestFinished }) => {
    setProfileTimezone('Pacific/Kiritimati');
    onTestFinished(() => setProfileTimezone('UTC'));
    const onchange = vi.fn();
    render(DatePicker, { props: { inline: true, dataTestid: 'date', onchange } });
    expect(screen.getByTestId('date-calendar-day-2025-03-21')).toHaveAttribute('data-today');
    expect(screen.getByTestId('date-calendar-day-2025-03-20')).not.toHaveAttribute('data-today');
    await fireEvent.click(screen.getByTestId('date-today'));
    expect(onchange).toHaveBeenCalledExactlyOnceWith('2025-03-21');
  });
  it('uses the Persian calendar and numerals for the Persian locale', async () => {
    const onchange = vi.fn();
    render(DatePicker, {
      props: { value: '2026-11-07', locale: 'fa', dataTestid: 'persian', onchange },
    });
    const trigger = screen.getByTestId('persian');
    expect(trigger).toHaveTextContent('۱۶ آبان ۱۴۰۵');
    await fireEvent.click(trigger);
    await fireEvent.click(screen.getByTestId('persian-calendar-day-2026-11-20'));
    expect(onchange).toHaveBeenCalledExactlyOnceWith('2026-11-20');
  });
  it.each(['gregory', 'persian'])(
    'selects Gregorian storage dates through the Melt grid: %s',
    async (calendar) => {
      const onchange = vi.fn();
      render(DatePicker, {
        props: { calendar, locale: 'en', value: '2025-03-20', dataTestid: 'date', onchange },
      });
      const trigger = await screen.findByTestId('date');
      expect(trigger.tagName).toBe('BUTTON');
      await fireEvent.click(trigger);
      await fireEvent.click(await screen.findByTestId('date-calendar-day-2025-03-19'));
      expect(onchange).toHaveBeenCalledExactlyOnceWith('2025-03-19');
      expect(screen.queryByTestId('date-popover')).toBeNull();
    }
  );

  it('preserves Input callbacks for Gregorian dates', async () => {
    const oninput = vi.fn();
    const onchange = vi.fn();
    render(Input, {
      props: { type: 'date', value: '2025-03-20', dataTestid: 'date', oninput, onchange },
    });
    await fireEvent.click(await screen.findByTestId('date'));
    await fireEvent.click(await screen.findByTestId('date-calendar-day-2025-03-19'));
    expect(oninput).toHaveBeenCalledTimes(1);
    expect(onchange).toHaveBeenCalledTimes(1);
    expect(onchange.mock.calls[0][0].target.value).toBe('2025-03-19');
    expect(onchange.mock.calls[0][0].currentTarget.value).toBe('2025-03-19');
  });

  it('opens automatically for inline editors', async () => {
    render(DatePicker, { props: { value: '2025-03-20', autoOpen: true, dataTestid: 'date' } });
    expect(await screen.findByTestId('date-calendar')).toBeTruthy();
  });

  it('uses the same calendar for date-time fields and preserves the local time', async () => {
    const onchange = vi.fn();
    render(Input, {
      props: { type: 'datetime-local', value: '2025-03-20T09:30', dataTestid: 'meeting', onchange },
    });
    const trigger = await screen.findByTestId('meeting');
    expect(trigger.tagName).toBe('BUTTON');
    await fireEvent.click(trigger);
    await fireEvent.click(await screen.findByTestId('meeting-calendar-day-2025-03-19'));
    expect(onchange.mock.calls[0][0].target.value).toBe('2025-03-19T09:30');
  });

  it('keeps inline editors mounted when focus enters the portalled calendar', async () => {
    const onsave = vi.fn();
    render(InlineDateEditor, { props: { value: '2025-03-20', onsave } });
    await fireEvent.click(screen.getByTestId('inline-date-display'));
    const trigger = screen.getByRole('combobox', { name: 'Open calendar' });
    await fireEvent.click(trigger);
    const day = await screen.findByRole('button', { name: 'Wednesday, March 19, 2025' });
    await fireEvent.blur(trigger, { relatedTarget: day });
    expect(screen.getByRole('button', { name: 'Wednesday, March 19, 2025' })).toBeTruthy();
    expect(onsave).not.toHaveBeenCalled();
  });

  it('enforces min, max and changing step constraints in the grid', async () => {
    const onchange = vi.fn();
    const view = render(DatePicker, {
      props: {
        inline: true,
        value: '2025-03-20',
        min: '2025-03-17',
        max: '2025-03-23',
        step: 2,
        dataTestid: 'date',
        onchange,
      },
    });
    expect(screen.getByTestId('date-calendar-day-2025-03-16')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    expect(screen.getByTestId('date-calendar-day-2025-03-24')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    expect(screen.getByTestId('date-calendar-day-2025-03-18')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    await fireEvent.click(screen.getByTestId('date-calendar-day-2025-03-18'));
    expect(onchange).not.toHaveBeenCalled();
    await view.rerender({ step: 3 });
    expect(screen.getByTestId('date-calendar-day-2025-03-19')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    await fireEvent.click(screen.getByTestId('date-calendar-day-2025-03-23'));
    expect(onchange).toHaveBeenCalledExactlyOnceWith('2025-03-23');
  });

  it.each([{ disabled: true }, { readonly: true }])(
    'does not commit while non-editable: %j',
    async (restriction) => {
      const onchange = vi.fn();
      render(DatePicker, {
        props: { ...restriction, inline: true, value: '2025-03-20', dataTestid: 'date', onchange },
      });
      await fireEvent.click(screen.getByTestId('date-calendar-day-2025-03-19'));
      expect(onchange).not.toHaveBeenCalled();
    }
  );

  it('submits ISO dates and participates in required form validation', async () => {
    const form = document.createElement('form');
    document.body.append(form);
    try {
      render(DatePicker, {
        target: form,
        props: { inline: true, value: '', name: 'due_date', required: true, dataTestid: 'date' },
      });
      expect(form.checkValidity()).toBe(false);
      expect(new FormData(form).get('due_date')).toBe('');
      await fireEvent.click(screen.getByTestId('date-today'));
      expect(form.checkValidity()).toBe(true);
      expect(new FormData(form).get('due_date')).toBe('2025-03-20');
    } finally {
      form.remove();
    }
  });

  it('requires both date and time before submitting a local date-time', async () => {
    const form = document.createElement('form');
    document.body.append(form);
    const onchange = vi.fn();
    try {
      render(Input, {
        target: form,
        props: {
          type: 'datetime-local',
          value: '',
          name: 'meeting',
          required: true,
          dataTestid: 'meeting',
          onchange,
        },
      });
      await fireEvent.click(screen.getByTestId('meeting'));
      await fireEvent.click(screen.getByTestId('meeting-calendar-day-2025-03-19'));
      expect(form.checkValidity()).toBe(false);
      expect(onchange).not.toHaveBeenCalled();
      await fireEvent.input(screen.getByTestId('meeting-time'), { target: { value: '09:30' } });
      expect(form.checkValidity()).toBe(true);
      expect(new FormData(form).get('meeting')).toBe('2025-03-19T09:30');
      expect(onchange).toHaveBeenCalledTimes(1);
      expect(onchange.mock.calls[0][0].target.value).toBe('2025-03-19T09:30');
    } finally {
      form.remove();
    }
  });
});
