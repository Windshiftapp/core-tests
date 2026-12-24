import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import TimeLogModal from './TimeLogModal.svelte';

const { search } = vi.hoisted(() => ({ search: vi.fn() }));
const { authStore } = vi.hoisted(() => ({ authStore: { currentUser: null } }));
vi.mock('../stores/auth.svelte.js', () => ({ authStore }));
vi.mock('../api/configuration.js', () => ({
  links: { search },
}));

const restoreDOM = [];
beforeEach(() => {
  authStore.currentUser = null;
  search.mockReset();
  search.mockResolvedValue([]);
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
  for (const [name, value] of Object.entries({
    scrollIntoView: () => {},
    animate: () => ({ finished: Promise.resolve(), cancel() {} }),
  })) {
    const original = Object.getOwnPropertyDescriptor(Element.prototype, name);
    Object.defineProperty(Element.prototype, name, {
      configurable: true,
      value,
    });
    restoreDOM.push(() => {
      if (original) Object.defineProperty(Element.prototype, name, original);
      else delete Element.prototype[name];
    });
  }
});
afterEach(() => {
  cleanup();
  restoreDOM.splice(0).forEach((restore) => restore());
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const remoteItem = {
  id: 501,
  title: 'Remote work item',
  workspace_name: 'Other workspace',
};
const initialItem = { id: 1, title: 'Recent item', workspace_name: 'Home' };

async function openPicker() {
  render(TimeLogModal, {
    props: { showProjectField: false, workItems: [initialItem] },
  });
  const input = document.getElementById('time-log-work-item');
  await fireEvent.click(input);
  return input;
}

test('searches items outside the initial list by key and selects their title', async () => {
  search.mockResolvedValue([remoteItem]);
  const input = await openPicker();
  await fireEvent.input(input, { target: { value: 'OTHER-42' } });
  await waitFor(() => expect(search).toHaveBeenCalledWith('OTHER-42', 'item', 20));
  await fireEvent.click(await screen.findByText(remoteItem.title));
  expect(input).toHaveValue(remoteItem.title);
  expect(document.getElementById('time-log-description')).toHaveValue(remoteItem.title);
});

test('clearing a search restores the initial items and ignores a late response', async () => {
  let resolveSearch;
  search.mockReturnValue(
    new Promise((resolve) => {
      resolveSearch = resolve;
    })
  );
  const input = await openPicker();
  await fireEvent.input(input, { target: { value: 'missing' } });
  await waitFor(() => expect(search).toHaveBeenCalledWith('missing', 'item', 20));
  await fireEvent.input(input, { target: { value: '' } });
  await screen.findByText(initialItem.title);
  await act(() => resolveSearch([remoteItem]));
  await waitFor(() => expect(screen.queryByText(remoteItem.title)).not.toBeInTheDocument());
  expect(screen.getByText(initialItem.title)).toBeInTheDocument();
});

test('a failed search clears results and a later search can succeed', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
  search.mockRejectedValueOnce(new Error('Search unavailable')).mockResolvedValue([remoteItem]);
  const input = await openPicker();
  await fireEvent.input(input, { target: { value: 'failed' } });
  await waitFor(() => expect(search).toHaveBeenCalledWith('failed', 'item', 20));
  await waitFor(() => expect(screen.queryByText(initialItem.title)).not.toBeInTheDocument());
  await fireEvent.input(input, { target: { value: 'Remote' } });
  expect(await screen.findByText(remoteItem.title)).toBeInTheDocument();
});

function renderLinkedEditModal(onsave = vi.fn()) {
  render(TimeLogModal, {
    props: {
      projects: [{ id: 7, name: 'Project', status: 'Active' }],
      showProjectField: false,
      workItems: [{ id: 501, title: 'Linked item', workspace_name: 'WS' }],
      editingWorklog: {
        id: 1,
        project_id: 7,
        item_id: 501,
        description: 'Work',
        duration_minutes: 60,
        start_time: 1757000000,
        end_time: 1757003600,
      },
      onsave,
    },
  });
  return onsave;
}

test('clearing the work-item link saves an explicit null item_id', async () => {
  const onsave = renderLinkedEditModal();

  await waitFor(() => expect(document.querySelector('.picker-clear')).not.toBeNull());
  await fireEvent.click(document.querySelector('.picker-clear'));
  await fireEvent.click(screen.getByTestId('dialog-confirm'));

  expect(onsave).toHaveBeenCalledTimes(1);
  expect(onsave.mock.calls[0][0].detail.item_id).toBeNull();
});

test('an edit that leaves the work-item link unchanged preserves it', async () => {
  const onsave = renderLinkedEditModal();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Updated work' },
  });
  await fireEvent.click(screen.getByTestId('dialog-confirm'));

  expect(onsave).toHaveBeenCalledTimes(1);
  expect(onsave.mock.calls[0][0].detail.item_id).toBe(501);
});

test('an unlinked create saves a null item_id', async () => {
  const onsave = vi.fn();
  render(TimeLogModal, {
    props: {
      projects: [{ id: 7, name: 'Project', status: 'Active' }],
      defaultProjectId: 7,
      showProjectField: false,
      onsave,
    },
  });

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(document.getElementById('time-log-duration'), {
    target: { value: '1h' },
  });
  await fireEvent.click(screen.getByTestId('dialog-confirm'));

  expect(onsave).toHaveBeenCalledTimes(1);
  expect(onsave.mock.calls[0][0].detail.item_id).toBeNull();
});

const dateScenarios = [
  ['America/New_York', '2026-11-16', '07:00'],
  ['America/Los_Angeles', '2026-03-08', '05:00'],
  ['America/New_York', '2026-11-01', '07:00'],
  ['Asia/Tokyo', '2026-11-16', '21:00'],
  ['UTC', '2026-11-16', '12:00'],
];

for (const mode of ['draft', 'editingWorklog']) {
  test.each(dateScenarios)(
    `${mode} preserves business date in %s on %s`,
    async (timezone, date, clock) => {
      authStore.currentUser = { timezone };
      const onsave = vi.fn();
      render(TimeLogModal, {
        props: {
          showProjectField: false,
          showWorkItemField: false,
          [mode]: {
            project_id: 7,
            description: 'Work',
            date: Date.parse(`${date}T00:00:00Z`) / 1000,
            start_time: Date.parse(`${date}T12:00:00Z`) / 1000,
            end_time: Date.parse(`${date}T13:00:00Z`) / 1000,
            duration_minutes: 60,
          },
          onsave,
        },
      });

      expect(document.querySelector('input[type="date"]')).toHaveValue(date);
      expect(document.getElementById('time-log-start-time')).toHaveValue(clock);
      if (mode === 'editingWorklog') {
        await fireEvent.input(document.getElementById('time-log-duration'), {
          target: { value: '2h' },
        });
      }
      await fireEvent.click(screen.getByTestId('dialog-confirm'));
      // The duration edit moves the end clock; the displayed pair is what gets
      // submitted, and the untouched entry submits its stored pair.
      const endClock = `${String(
        Number(clock.slice(0, 2)) + (mode === 'editingWorklog' ? 2 : 1)
      ).padStart(2, '0')}:00`;
      expect(onsave).toHaveBeenCalledExactlyOnceWith({
        detail: {
          project_id: 7,
          item_id: null,
          description: 'Work',
          date,
          timezone,
          start_time: clock,
          end_time: endClock,
        },
      });
      expect(document.getElementById('time-log-duration')).toHaveValue(
        mode === 'editingWorklog' ? '2h' : '1h'
      );
    }
  );
}

test('metadata-only edits omit all time fields even with a stored business date', async () => {
  authStore.currentUser = { timezone: 'America/New_York' };
  const onsave = vi.fn();
  render(TimeLogModal, {
    props: {
      showProjectField: false,
      showWorkItemField: false,
      editingWorklog: {
        project_id: 7,
        description: 'Work',
        date: Date.parse('2026-11-16T00:00:00Z') / 1000,
        start_time: Date.parse('2026-11-16T12:00:17Z') / 1000,
        end_time: Date.parse('2026-11-16T13:00:17Z') / 1000,
        duration_minutes: 60,
      },
      onsave,
    },
  });
  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Updated' },
  });
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  expect(onsave).toHaveBeenCalledExactlyOnceWith({
    detail: {
      project_id: 7,
      item_id: null,
      description: 'Updated',
    },
  });
});

function renderDurationModal(onsave = vi.fn(), props = {}) {
  render(TimeLogModal, {
    props: {
      projects: [{ id: 7, name: 'Project', status: 'Active' }],
      defaultProjectId: 7,
      showProjectField: false,
      showWorkItemField: false,
      onsave,
      ...props,
    },
  });
  return onsave;
}

const clockFields = () => ({
  start: document.getElementById('time-log-start-time'),
  end: document.getElementById('time-log-end-time'),
  duration: document.getElementById('time-log-duration'),
});

test('derives the duration when the end clock is entered before the start clock', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(end, { target: { value: '10:54' } });
  await fireEvent.input(start, { target: { value: '07:54' } });

  expect(duration).toHaveValue('3h');
});

test('saves an end-first entry from its clocks without a duration', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(end, { target: { value: '10:54' } });
  await fireEvent.input(start, { target: { value: '07:54' } });
  expect(duration).toHaveValue('3h');

  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  expect(onsave).toHaveBeenCalledExactlyOnceWith({
    detail: {
      project_id: 7,
      item_id: null,
      description: 'Work',
      date: expect.any(String),
      timezone: expect.any(String),
      start_time: '07:54',
      end_time: '10:54',
    },
  });
});

test('an edited end clock wins over the duration shown before it', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(start, { target: { value: '07:54' } });
  await fireEvent.input(duration, { target: { value: '2h' } });
  expect(end).toHaveValue('09:54');

  await fireEvent.input(end, { target: { value: '10:54' } });
  expect(duration).toHaveValue('3h');
  expect(end).toHaveValue('10:54');
});

test('derives the start clock from an end clock plus duration', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(duration, { target: { value: '2h' } });
  await fireEvent.input(end, { target: { value: '10:54' } });

  expect(start).toHaveValue('08:54');
});

test('re-derives the duration when identical clocks would imply a full day', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(start, { target: { value: '09:00' } });
  await fireEvent.input(duration, { target: { value: '2h' } });
  expect(end).toHaveValue('11:00');
  expect(duration).toHaveValue('2h');
});

test('a compound duration keeps moving the start around an entered end clock', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(end, { target: { value: '10:54' } });
  await fireEvent.input(duration, { target: { value: '1h' } });
  expect(start).toHaveValue('09:54');

  await fireEvent.input(duration, { target: { value: '1h30m' } });
  expect(start).toHaveValue('09:24');
  expect(end).toHaveValue('10:54');
});

test('submits the displayed clock pair when a duration moves a clock', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(end, { target: { value: '10:54' } });
  await fireEvent.input(duration, { target: { value: '1h30m' } });

  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  const detail = onsave.mock.calls[0][0].detail;
  // The pair is what the user sees; the server derives the span from it, so
  // the duration is not repeated (a PATCH would fill the omitted clock).
  expect(detail).toMatchObject({ start_time: '09:24', end_time: '10:54' });
  expect(detail).not.toHaveProperty('duration');
  expect(start).toHaveValue('09:24');
});

test('editing the duration of a saved entry submits the adjusted end', async () => {
  const onsave = vi.fn();
  render(TimeLogModal, {
    props: {
      showProjectField: false,
      showWorkItemField: false,
      editingWorklog: {
        id: 1,
        project_id: 7,
        description: 'Work',
        date: Date.parse('2026-11-16T00:00:00Z') / 1000,
        start_time: Date.parse('2026-11-16T09:00:00Z') / 1000,
        end_time: Date.parse('2026-11-16T10:00:00Z') / 1000,
        duration_minutes: 60,
      },
      onsave,
    },
  });
  const { start, end, duration } = clockFields();
  expect(duration).toHaveValue('1h');

  await fireEvent.input(duration, { target: { value: '2h' } });
  expect(end).toHaveValue('11:00');
  await fireEvent.click(screen.getByTestId('dialog-confirm'));

  const detail = onsave.mock.calls[0][0].detail;
  expect(detail).toMatchObject({ start_time: '09:00', end_time: '11:00', date: '2026-11-16' });
  expect(detail).not.toHaveProperty('duration');
  expect(start).toHaveValue('09:00');
});

test('places a start clock from the entered end across a DST spring-forward', async () => {
  authStore.currentUser = { timezone: 'America/New_York' };
  const onsave = renderDurationModal(vi.fn(), { defaultDate: '2026-03-08' });
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(end, { target: { value: '04:00' } });
  await fireEvent.input(duration, { target: { value: '3h' } });

  // Three elapsed hours before 04:00 EDT is 00:00 EST that same date, not the
  // 01:00 a wall-clock subtraction would show.
  expect(start).toHaveValue('00:00');
  expect(duration).toHaveValue('3h');

  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  const detail = onsave.mock.calls[0][0].detail;
  expect(detail).toMatchObject({ start_time: '00:00', end_time: '04:00', date: '2026-03-08' });
  expect(detail).not.toHaveProperty('duration');
});

test('rejects a nonempty duration it cannot apply', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '09:00' } });
  await fireEvent.input(end, { target: { value: '10:00' } });
  expect(duration).toHaveValue('1h');

  await fireEvent.input(duration, { target: { value: '0m' } });
  await fireEvent.blur(duration);

  // The edit is not silently replaced by the clock pair.
  expect(duration).toHaveValue('0m');
  expect(screen.getByTestId('dialog-confirm')).toBeDisabled();
  expect(screen.getByText('time.invalidDuration')).toBeInTheDocument();
  expect(onsave).not.toHaveBeenCalled();
});

test('rejects a duration beyond the 24-hour limit instead of wrapping it', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '09:00' } });
  await fireEvent.input(duration, { target: { value: '25h' } });

  expect(duration).toHaveValue('25h');
  expect(end).toHaveValue('');
  expect(screen.getByTestId('dialog-confirm')).toBeDisabled();
});

test('clearing the duration re-derives it from the clock pair', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '07:54' } });
  await fireEvent.input(end, { target: { value: '10:54' } });
  expect(duration).toHaveValue('3h');

  await fireEvent.input(duration, { target: { value: '' } });
  // The pair is authoritative, so the derived value comes straight back.
  expect(duration).toHaveValue('3h');

  const confirmButton = screen.getByTestId('dialog-confirm');
  expect(confirmButton).toBeEnabled();
  await fireEvent.click(confirmButton);

  expect(onsave).toHaveBeenCalledOnce();
  expect(onsave.mock.calls[0][0].detail).toMatchObject({
    start_time: '07:54',
    end_time: '10:54',
  });
  expect(onsave.mock.calls[0][0].detail).not.toHaveProperty('duration');
});

test('rejects sub-minute and partial duration strings without moving the clocks', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '09:00' } });

  for (const value of ['0.5m', '90ms']) {
    await fireEvent.input(duration, { target: { value } });
    expect(duration).toHaveValue(value);
    // Neither shape may place a clock: equal clocks would read as 24 hours.
    expect(end).toHaveValue('');
    await fireEvent.blur(duration);
    expect(screen.getByTestId('dialog-confirm')).toBeDisabled();
    expect(screen.getByText('time.invalidDuration')).toBeInTheDocument();
  }
  expect(onsave).not.toHaveBeenCalled();
});

test('accepts a fractional hour that resolves to whole minutes', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '09:00' } });
  await fireEvent.input(duration, { target: { value: '0.5h' } });

  expect(end).toHaveValue('09:30');
  await fireEvent.blur(duration);
  expect(screen.queryByText('time.invalidDuration')).not.toBeInTheDocument();
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  expect(onsave).toHaveBeenCalledOnce();
  expect(onsave.mock.calls[0][0].detail).toMatchObject({
    start_time: '09:00',
    end_time: '09:30',
  });
});

test('submits a duration-only entry as whole minutes', async () => {
  const onsave = renderDurationModal();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(document.getElementById('time-log-duration'), {
    target: { value: '1d 2h' },
  });

  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  const detail = onsave.mock.calls[0][0].detail;
  expect(detail).toMatchObject({ duration_minutes: 600 });
  expect(detail).not.toHaveProperty('duration');
  expect(detail).not.toHaveProperty('start_time');
});

test('refuses a span the clock pair cannot represent', async () => {
  authStore.currentUser = { timezone: 'America/New_York' };
  const onsave = renderDurationModal(vi.fn(), { defaultDate: '2026-03-08' });
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '00:00' } });
  await fireEvent.input(duration, { target: { value: '24h' } });

  // 00:00 + 24h lands on 01:00 the next day; showing 00:00-01:00 would book one
  // hour, so no end is placed and the form explains the split instead.
  expect(end).toHaveValue('');
  expect(duration).toHaveValue('24h');
  expect(screen.getByTestId('time-log-interval-error')).toBeInTheDocument();
  expect(screen.getByTestId('dialog-confirm')).toBeDisabled();
  expect(onsave).not.toHaveBeenCalled();
});

test('accepts a full-day duration as an equal clock pair', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '09:00' } });
  await fireEvent.input(duration, { target: { value: '24h' } });

  expect(end).toHaveValue('09:00');
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  expect(onsave.mock.calls[0][0].detail).toMatchObject({
    start_time: '09:00',
    end_time: '09:00',
  });
});

test('refining a start clock keeps an explicitly entered end', async () => {
  renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(end, { target: { value: '10:54' } });
  await fireEvent.input(start, { target: { value: '07:00' } });
  expect(duration).toHaveValue('3h54m');

  // Both clocks are user-supplied values, so correcting one updates the derived
  // duration rather than treating it as authoritative and moving the end.
  await fireEvent.input(start, { target: { value: '07:54' } });
  expect(end).toHaveValue('10:54');
  expect(duration).toHaveValue('3h');
});

test('clearing the start clears the end it derived so the save matches the form', async () => {
  const onsave = renderDurationModal();
  const { start, end, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '09:00' } });
  await fireEvent.input(duration, { target: { value: '2h' } });
  expect(end).toHaveValue('11:00');

  await fireEvent.input(start, { target: { value: '' } });
  // The entry is now duration-only: no clock may stay on screen, or saving
  // would place the duration at midnight while the form showed 09:00-11:00.
  expect(start).toHaveValue('');
  expect(end).toHaveValue('');
  expect(duration).toHaveValue('2h');

  const confirmButton = screen.getByTestId('dialog-confirm');
  expect(confirmButton).toBeEnabled();
  await fireEvent.click(confirmButton);
  const detail = onsave.mock.calls[0][0].detail;
  expect(detail).toMatchObject({ duration_minutes: 120 });
  expect(detail).not.toHaveProperty('start_time');
  expect(detail).not.toHaveProperty('end_time');
});

test('rejects a clock that does not exist on the selected date', async () => {
  authStore.currentUser = { timezone: 'America/New_York' };
  const onsave = renderDurationModal(vi.fn(), { defaultDate: '2026-03-08' });
  const { start, duration } = clockFields();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Work' },
  });
  await fireEvent.input(start, { target: { value: '02:30' } });
  await fireEvent.input(duration, { target: { value: '1h' } });

  expect(screen.getByTestId('time-log-interval-error')).toHaveTextContent('time.invalidClock');
  expect(screen.getByTestId('dialog-confirm')).toBeDisabled();
  expect(onsave).not.toHaveBeenCalled();
});

test('a description-only edit keeps a stored entry whose clock is ambiguous', async () => {
  authStore.currentUser = { timezone: 'America/New_York' };
  const onsave = vi.fn();
  render(TimeLogModal, {
    props: {
      showProjectField: false,
      showWorkItemField: false,
      editingWorklog: {
        id: 1,
        project_id: 7,
        description: 'Work',
        date: Date.parse('2026-11-01T00:00:00Z') / 1000,
        // Midnight to the first 01:30 on the fall-back date: a valid stored
        // interval whose end clock is ambiguous as a new input.
        start_time: Date.parse('2026-11-01T04:00:00Z') / 1000,
        end_time: Date.parse('2026-11-01T05:30:00Z') / 1000,
        duration_minutes: 90,
      },
      onsave,
    },
  });

  expect(clockFields().start).toHaveValue('00:00');
  expect(clockFields().end).toHaveValue('01:30');

  // No time field changes, so the stored instants stand and Save must work.
  const confirmButton = screen.getByTestId('dialog-confirm');
  expect(confirmButton).toBeEnabled();
  expect(screen.queryByTestId('time-log-interval-error')).not.toBeInTheDocument();

  await fireEvent.input(document.getElementById('time-log-description'), {
    target: { value: 'Updated' },
  });
  await fireEvent.click(confirmButton);
  expect(onsave).toHaveBeenCalledWith({
    detail: { project_id: 7, item_id: null, description: 'Updated' },
  });
});
