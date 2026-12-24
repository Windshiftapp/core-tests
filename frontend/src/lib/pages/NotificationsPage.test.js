import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, expect, test, vi } from 'vitest';
import { notifications as notificationsApi } from '../api/notifications.js';
import { NOTIFICATION_SEEN_DELAY_MS, notifications } from '../stores/notifications.js';
import NotificationsPage from './NotificationsPage.svelte';

vi.mock('../api/notifications.js', () => ({
  notifications: { markAsSeen: vi.fn().mockResolvedValue(undefined) },
}));
vi.mock('../router.js', () => ({ navigate: vi.fn() }));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

afterEach(() => {
  cleanup();
  notifications.set([]);
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

test('does not acknowledge hidden-tab arrivals and restarts the delay if the tab is hidden again', async () => {
  vi.useFakeTimers();
  const visibility = vi.spyOn(document, 'visibilityState', 'get');
  const changeVisibility = (value) => {
    visibility.mockReturnValue(value);
    document.dispatchEvent(new Event('visibilitychange'));
  };
  visibility.mockReturnValue('visible');
  render(NotificationsPage);

  changeVisibility('hidden');
  notifications.set([{ id: 7, title: 'New comment', message: 'A reply', type: 'comment', read: false, timestamp: new Date() }]);
  await tick();
  await vi.advanceTimersByTimeAsync(NOTIFICATION_SEEN_DELAY_MS);
  expect(notificationsApi.markAsSeen).not.toHaveBeenCalled();

  changeVisibility('visible');
  await vi.advanceTimersByTimeAsync(NOTIFICATION_SEEN_DELAY_MS - 1);
  expect(notificationsApi.markAsSeen).not.toHaveBeenCalled();
  changeVisibility('hidden');
  await vi.advanceTimersByTimeAsync(NOTIFICATION_SEEN_DELAY_MS);
  expect(notificationsApi.markAsSeen).not.toHaveBeenCalled();

  changeVisibility('visible');
  await vi.advanceTimersByTimeAsync(NOTIFICATION_SEEN_DELAY_MS - 1);
  expect(notificationsApi.markAsSeen).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(1);
  expect(notificationsApi.markAsSeen).toHaveBeenCalledExactlyOnceWith([7]);
});

test('keeps the deadline for a displayed card when filtered-out arrivals update the store', async () => {
  vi.useFakeTimers();
  const displayed = { id: 1, title: 'Matching card', message: 'First', type: 'info', read: false, timestamp: new Date() };
  notifications.set([displayed]);
  render(NotificationsPage);
  await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
  await fireEvent.input(screen.getByPlaceholderText('notifications.searchNotifications'), {
    target: { value: 'Matching' },
  });

  for (const id of [2, 3]) {
    await vi.advanceTimersByTimeAsync(2000);
    notifications.update((items) => [
      ...items,
      { id, title: `Other card ${id}`, message: 'A reply', type: 'comment', read: false, timestamp: new Date() },
    ]);
    await tick();
    expect(screen.getByText('Matching card')).toBeInTheDocument();
    expect(screen.queryByText(`Other card ${id}`)).not.toBeInTheDocument();
  }
  await vi.advanceTimersByTimeAsync(999);
  expect(notificationsApi.markAsSeen).not.toHaveBeenCalled();
  await vi.advanceTimersByTimeAsync(1);
  expect(notificationsApi.markAsSeen).toHaveBeenCalledExactlyOnceWith([1]);
  expect(get(notifications).filter(({ id }) => id !== 1).every(({ seen_at }) => !seen_at)).toBe(true);
});

test('acknowledges only displayed notifications when another arrives behind a filter', async () => {
  vi.useFakeTimers();
  const displayed = { id: 1, title: 'Matching card', message: 'First', type: 'info', read: false, timestamp: new Date() };
  const hidden = { id: 2, title: 'Hidden arrival', message: 'Second', type: 'comment', read: false, timestamp: new Date() };
  notifications.set([displayed]);
  render(NotificationsPage);
  await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
  await fireEvent.input(screen.getByPlaceholderText('notifications.searchNotifications'), {
    target: { value: 'Matching' },
  });
  notifications.set([hidden, displayed]);
  await tick();
  expect(screen.getByText('Matching card')).toBeInTheDocument();
  expect(screen.queryByText('Hidden arrival')).not.toBeInTheDocument();

  await vi.advanceTimersByTimeAsync(NOTIFICATION_SEEN_DELAY_MS);
  expect(notificationsApi.markAsSeen).toHaveBeenCalledExactlyOnceWith([1]);
  expect(get(notifications).find(({ id }) => id === 2).seen_at).toBeUndefined();

  await fireEvent.input(screen.getByPlaceholderText('notifications.searchNotifications'), {
    target: { value: '' },
  });
  expect(screen.getByText('Hidden arrival')).toBeInTheDocument();
  await vi.advanceTimersByTimeAsync(NOTIFICATION_SEEN_DELAY_MS);
  expect(notificationsApi.markAsSeen).toHaveBeenNthCalledWith(2, [2]);
});
