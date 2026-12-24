import { afterEach, describe, expect, test, vi } from 'vitest';
import {
  addMinutesToTime,
  durationToString,
  listIanaTimezones,
  minutesBetweenTimes,
  parseDuration,
  parseWholeMinutes,
} from './timeUtils.js';

describe('listIanaTimezones', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  test('includes South American zones so Brazilian users can pick their region', () => {
    const zones = listIanaTimezones();
    expect(zones).toContain('America/Sao_Paulo');
    expect(zones.length).toBeGreaterThan(20);
  });

  test('falls back to a curated set containing America/Sao_Paulo when unsupported', () => {
    vi.stubGlobal('Intl', { ...Intl, supportedValuesOf: undefined });

    const zones = listIanaTimezones();
    expect(zones).toContain('America/Sao_Paulo');
  });

  test('falls back when supportedValuesOf throws', () => {
    vi.stubGlobal('Intl', {
      ...Intl,
      supportedValuesOf: () => {
        throw new Error('unsupported');
      },
    });

    expect(listIanaTimezones()).toContain('UTC');
  });
});

describe('parseDuration', () => {
  test('returns 0 for empty or null input', () => {
    expect(parseDuration('')).toBe(0);
    expect(parseDuration(null)).toBe(0);
    expect(parseDuration(undefined)).toBe(0);
  });

  test('parses hour-only durations', () => {
    expect(parseDuration('2h')).toBe(120);
    expect(parseDuration('1h')).toBe(60);
    expect(parseDuration('0.5h')).toBe(30);
  });

  test('parses minute-only durations', () => {
    expect(parseDuration('30m')).toBe(30);
    expect(parseDuration('90m')).toBe(90);
  });

  test('parses combined hour+minute durations', () => {
    expect(parseDuration('2h30m')).toBe(150);
    expect(parseDuration('1h45m')).toBe(105);
  });

  test('parses days using hoursPerDay (default 8)', () => {
    expect(parseDuration('1d')).toBe(480); // 8 * 60
    expect(parseDuration('2d')).toBe(960);
    expect(parseDuration('0.5d')).toBe(240);
  });

  test('honors custom hoursPerDay for day parsing', () => {
    expect(parseDuration('1d', 6)).toBe(360);
    expect(parseDuration('2d', 10)).toBe(1200);
  });

  test('is case-insensitive and tolerates whitespace', () => {
    expect(parseDuration(' 2H ')).toBe(120);
    expect(parseDuration('1H30M')).toBe(90);
  });
});

describe('parseWholeMinutes', () => {
  test('accepts every documented form as whole minutes', () => {
    expect(parseWholeMinutes('2h')).toBe(120);
    expect(parseWholeMinutes('30m')).toBe(30);
    expect(parseWholeMinutes('1h30m')).toBe(90);
    expect(parseWholeMinutes('2h 15m')).toBe(135);
    expect(parseWholeMinutes('1d')).toBe(480);
    expect(parseWholeMinutes('3d 4h')).toBe(1680);
    expect(parseWholeMinutes('0.5h')).toBe(30);
    expect(parseWholeMinutes(' 2H ')).toBe(120);
  });

  test('rejects sub-minute and partial matches', () => {
    expect(parseWholeMinutes('0.5m')).toBeNull();
    expect(parseWholeMinutes('90ms')).toBeNull();
    expect(parseWholeMinutes('2h!30m')).toBeNull();
    expect(parseWholeMinutes('1h30')).toBeNull();
    expect(parseWholeMinutes('2')).toBeNull();
    // Whitespace may separate tokens but never split a number.
    expect(parseWholeMinutes('1 30m')).toBeNull();
  });

  test('accepts fractional units that land on a whole minute', () => {
    expect(parseWholeMinutes('4.1h')).toBe(246);
    expect(parseWholeMinutes('1.5h')).toBe(90);
    expect(parseWholeMinutes('0.1h')).toBe(6);
    // 0.01h is 0.6 minutes, not a whole minute.
    expect(parseWholeMinutes('0.01h')).toBeNull();
  });

  test('returns 0m as zero rather than null so callers can reject it', () => {
    expect(parseWholeMinutes('0m')).toBe(0);
  });

  test('returns null for empty input', () => {
    expect(parseWholeMinutes('')).toBeNull();
    expect(parseWholeMinutes(null)).toBeNull();
  });
});

describe('durationToString', () => {
  test('formats minutes-only', () => {
    expect(durationToString(30)).toBe('30m');
    expect(durationToString(1)).toBe('1m');
    expect(durationToString(59)).toBe('59m');
  });

  test('formats hours-only', () => {
    expect(durationToString(60)).toBe('1h');
    expect(durationToString(120)).toBe('2h');
  });

  test('formats hours and minutes combined', () => {
    expect(durationToString(90)).toBe('1h30m');
    expect(durationToString(125)).toBe('2h5m');
  });

  test('clamps negative values to 0m', () => {
    expect(durationToString(-10)).toBe('0m');
    expect(durationToString(-1)).toBe('0m');
  });

  test('rounds fractional minutes', () => {
    expect(durationToString(30.4)).toBe('30m');
    expect(durationToString(30.6)).toBe('31m');
  });
});

describe('addMinutesToTime', () => {
  test('returns empty string for empty input', () => {
    expect(addMinutesToTime('', 30)).toBe('');
    expect(addMinutesToTime(null, 30)).toBe('');
  });

  test('adds minutes within the same hour', () => {
    expect(addMinutesToTime('09:00', 15)).toBe('09:15');
    expect(addMinutesToTime('14:30', 25)).toBe('14:55');
  });

  test('rolls over the hour', () => {
    expect(addMinutesToTime('09:45', 30)).toBe('10:15');
    expect(addMinutesToTime('10:30', 90)).toBe('12:00');
  });

  test('accepts negative offsets', () => {
    expect(addMinutesToTime('10:00', -15)).toBe('09:45');
  });
});

describe('minutesBetweenTimes', () => {
  test('returns 0 when either input is missing', () => {
    expect(minutesBetweenTimes('', '10:00')).toBe(0);
    expect(minutesBetweenTimes('09:00', '')).toBe(0);
    expect(minutesBetweenTimes(null, null)).toBe(0);
  });

  test('returns positive minutes when end is after start', () => {
    expect(minutesBetweenTimes('09:00', '10:00')).toBe(60);
    expect(minutesBetweenTimes('09:15', '09:45')).toBe(30);
  });

  test('wraps an end at or before the start to the next day', () => {
    // Overnight entries: 23:00-01:00 is a continuous two-hour interval, and
    // equal clocks describe a full-day entry matching the server-side cap.
    expect(minutesBetweenTimes('23:00', '01:00')).toBe(120);
    expect(minutesBetweenTimes('23:59', '00:00')).toBe(1);
    expect(minutesBetweenTimes('09:00', '09:00')).toBe(24 * 60);
  });
});
