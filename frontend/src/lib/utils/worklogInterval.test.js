import { describe, expect, test } from 'vitest';
import { MAX_WORKLOG_MINUTES, resolveWorklogInterval } from './worklogInterval.js';

const utc = (supplied, extra = {}) =>
  resolveWorklogInterval({ supplied, date: '2026-11-16', timezone: 'UTC', ...extra });
const newYork = (supplied, date, extra = {}) =>
  resolveWorklogInterval({ supplied, date, timezone: 'America/New_York', ...extra });

describe('resolveWorklogInterval', () => {
  test('derives the duration from a user-supplied clock pair', () => {
    expect(utc(['start', 'end'], { start: '07:54', end: '10:54' })).toMatchObject({
      minutes: 180,
      duration: '3h',
      error: null,
    });
  });

  test('derives the end from start plus duration', () => {
    expect(utc(['start', 'duration'], { start: '09:00', duration: '1h30m' })).toMatchObject({
      end: '10:30',
      minutes: 90,
      error: null,
    });
  });

  test('derives the start from end plus duration', () => {
    expect(utc(['end', 'duration'], { end: '10:54', duration: '1h30m' })).toMatchObject({
      start: '09:24',
      end: '10:54',
      error: null,
    });
  });

  test('a duration alone is valid without clocks', () => {
    expect(utc(['duration'], { duration: '1d 2h' })).toMatchObject({
      minutes: 600,
      error: null,
    });
  });

  test('rejects an unusable duration without touching the clocks', () => {
    for (const duration of ['0m', '0.5m', '90ms', '25h']) {
      expect(utc(['start', 'duration'], { start: '09:00', duration })).toMatchObject({
        end: '',
        error: 'invalid-duration',
      });
    }
  });

  test('rejects an equal clock pair that is only a sub-minute entry', () => {
    expect(utc(['start', 'end'], { start: '09:00', end: '09:00' })).toMatchObject({
      error: 'empty-interval',
    });
  });

  test('accepts an equal pair carrying an explicit full day', () => {
    expect(utc(['start', 'end'], { start: '09:00', end: '09:00', duration: '24h' })).toMatchObject({
      minutes: MAX_WORKLOG_MINUTES,
      error: null,
    });
  });

  test('rejects a pair longer than a single worklog', () => {
    // 00:30-00:15 overnight on the fall-back date is 24h45m elapsed.
    expect(
      newYork(['start', 'end'], '2026-11-01', { start: '00:30', end: '00:15' })
    ).toMatchObject({ error: 'out-of-range' });
  });

  test('rejects clocks the API cannot resolve', () => {
    expect(
      newYork(['start', 'end'], '2026-03-08', { start: '02:30', end: '04:00' })
    ).toMatchObject({ error: 'invalid-clock' });
    expect(
      newYork(['start', 'end'], '2026-11-01', { start: '01:30', end: '03:00' })
    ).toMatchObject({ error: 'invalid-clock' });
    expect(
      newYork(['start', 'duration'], '2026-03-08', { start: '02:30', duration: '1h' })
    ).toMatchObject({ error: 'invalid-clock' });
  });

  test('clears clocks the pair no longer owns', () => {
    // Switching to a duration-only entry must not leave a derived end behind.
    expect(utc(['duration'], { start: '09:00', end: '11:00', duration: '2h' })).toMatchObject({
      start: '',
      end: '',
      minutes: 120,
      error: null,
    });
  });

  test('reports an incomplete pair', () => {
    expect(utc([], {})).toMatchObject({ error: 'incomplete' });
    expect(utc(['start'], { start: '09:00' })).toMatchObject({ error: 'incomplete' });
    expect(utc(['duration'], { duration: '' })).toMatchObject({ error: 'incomplete' });
  });

  test('counts elapsed hours across a spring-forward date', () => {
    expect(
      newYork(['start', 'end'], '2026-03-08', { start: '00:00', end: '04:00' })
    ).toMatchObject({ minutes: 180, duration: '3h' });
  });

  test('places an end across a spring-forward date without a wall-clock shift', () => {
    expect(
      newYork(['start', 'duration'], '2026-03-08', { start: '01:00', duration: '2h' })
    ).toMatchObject({ end: '04:00', minutes: 120, error: null });
  });

  test('keeps the entered end when a duration places the start across DST', () => {
    expect(
      newYork(['end', 'duration'], '2026-03-08', { end: '04:00', duration: '3h' })
    ).toMatchObject({ start: '00:00', minutes: 180, error: null });
  });

  test('rejects a full-day duration the clock pair cannot represent', () => {
    // 00:00 + 24h on the spring-forward date lands on 01:00 the next day, which
    // the pair would read as one hour.
    expect(
      newYork(['start', 'duration'], '2026-03-08', { start: '00:00', duration: '24h' })
    ).toMatchObject({ end: '', minutes: MAX_WORKLOG_MINUTES, error: 'unrepresentable' });
  });

  test('a full day is representable on an ordinary date', () => {
    expect(
      newYork(['start', 'duration'], '2026-11-16', { start: '09:00', duration: '24h' })
    ).toMatchObject({ end: '09:00', minutes: MAX_WORKLOG_MINUTES, error: null });
  });
});

describe('resolveWorklogInterval DST round trips', () => {
  test('a saveable full-day span reopens with its stored duration', () => {
    const first = newYork(['start', 'duration'], '2026-03-08', {
      start: '00:00',
      duration: '23h',
    });
    expect(first).toMatchObject({ end: '00:00', minutes: 1380, error: null });

    const reopened = newYork(['start', 'end'], '2026-03-08', {
      start: '00:00',
      end: first.end,
      duration: formatDuration(first.minutes),
    });
    expect(reopened).toMatchObject({ minutes: 1380, error: null });
  });

  test('an overnight end-first pair resolves on the next occurrence of its end', () => {
    // 22:00-04:00 on March 7 spans the spring-forward night: five elapsed hours.
    const clocks = newYork(['start', 'end'], '2026-03-07', { start: '22:00', end: '04:00' });
    expect(clocks).toMatchObject({ minutes: 300 });
    expect(
      newYork(['end', 'duration'], '2026-03-07', { end: '04:00', duration: '5h' })
    ).toMatchObject({ start: '22:00', minutes: 300, error: null });
  });
});

function formatDuration(minutes) {
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours === 0) return `${rest}m`;
  return rest === 0 ? `${hours}h` : `${hours}h${rest}m`;
}
