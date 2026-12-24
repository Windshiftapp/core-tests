import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../api/misc.js', () => ({
  reviews: {
    getCompletedItems: vi.fn(),
    getAll: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
  },
}));

vi.mock('../../api/configuration.js', () => ({
  itemTypes: {
    getAll: vi.fn(),
  },
}));

vi.mock('../../stores/auth.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  // The real uiStore is a subscribable store with methods attached; the
  // component both auto-subscribes ($uiStore.reviewFullscreen) and calls
  // uiStore.toggleReviewFullscreen().
  const uiStore = writable({ reviewFullscreen: false });
  uiStore.toggleReviewFullscreen = () =>
    uiStore.update((state) => ({ ...state, reviewFullscreen: !state.reviewFullscreen }));
  return {
    authStore: {
      subscribe: vi.fn((fn) => {
        fn({ user: { id: 7 } });
        return () => {};
      }),
    },
  };
});

vi.mock('../../stores/ui.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  // The real uiStore is a subscribable store with methods attached; the
  // component both auto-subscribes ($uiStore.reviewFullscreen) and calls
  // uiStore.toggleReviewFullscreen().
  const uiStore = writable({ reviewFullscreen: false });
  uiStore.toggleReviewFullscreen = () =>
    uiStore.update((state) => ({ ...state, reviewFullscreen: !state.reviewFullscreen }));
  return {
    uiStore,
  };
});

vi.mock('@lucide/svelte', () => ({
  ChevronLeft: vi.fn(() => null),
  ChevronRight: vi.fn(() => null),
  Calendar: vi.fn(() => null),
  Clock: vi.fn(() => null),
  Lightbulb: vi.fn(() => null),
  Maximize: vi.fn(() => null),
  Minimize: vi.fn(() => null),
  BookOpenCheck: vi.fn(() => null),
  FileEdit: vi.fn(() => null),
}));

vi.mock('../items/WorkItemRow.svelte', async () => ({
  default: (await import('./WorkItemRowStub.svelte')).default,
}));

vi.mock('../../editors/LazyMilkdownEditor.svelte', async () => ({
  default: (await import('./PersonalReviewEditorStub.svelte')).default,
}));

const { formatDate } = await import('../../utils/dateFormatter.js');

import { itemTypes } from '../../api/configuration.js';
import { reviews } from '../../api/misc.js';
import PersonalReview from './PersonalReview.svelte';

// WI-1419: a superseded load of completed items must not overwrite the list
// when the user has already navigated to another date. The review body is
// guarded by request generation; the completed-items section must be too.
describe('PersonalReview completed items across navigation (WI-1419)', () => {
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  beforeEach(() => {
    vi.resetAllMocks();
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-11-14T12:00:00Z'));
    localStorage.clear();
    itemTypes.getAll.mockResolvedValue([]);
    reviews.getAll.mockResolvedValue([]);
  });

  it('saves a pending draft to its original date when navigation starts another load', async () => {
    reviews.getCompletedItems.mockResolvedValue([]);
    reviews.create.mockResolvedValue({ id: 31 });
    render(PersonalReview);
    await waitFor(() => expect(screen.getByTestId('stub-review-editor').textContent).not.toBe(''));
    const date = reviews.getCompletedItems.mock.calls[0][0];
    vi.useFakeTimers();

    await fireEvent.input(screen.getByTestId('review-editor-input'), {
      target: { value: 'Original date draft' },
    });
    reviews.getCompletedItems.mockReturnValue(new Promise(() => {}));
    await fireEvent.click(screen.getByTestId('review-nav-prev'));
    await act(() => vi.advanceTimersByTimeAsync(2000));

    expect(reviews.create).toHaveBeenCalledExactlyOnceWith({
      review_date: date,
      review_type: 'daily',
      review_data: JSON.stringify({
        content: 'Original date draft',
        completed_items: [],
        date,
        week_start: null,
      }),
    });
  });

  it('does not adopt a save response belonging to the previous date', async () => {
    reviews.getCompletedItems.mockResolvedValue([]);
    let finishSave;
    reviews.create.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finishSave = resolve;
        })
    );
    reviews.create.mockResolvedValue({ id: 32 });
    render(PersonalReview);
    await waitFor(() => expect(screen.getByTestId('stub-review-editor').textContent).not.toBe(''));
    vi.useFakeTimers();

    await fireEvent.input(screen.getByTestId('review-editor-input'), {
      target: { value: 'First date draft' },
    });
    await act(() => vi.advanceTimersByTimeAsync(2000));
    expect(reviews.create).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByTestId('review-nav-prev'));
    await act(async () => {});
    const date = reviews.getCompletedItems.mock.calls.at(-1)[0];
    await act(async () => finishSave({ id: 31 }));
    await fireEvent.input(screen.getByTestId('review-editor-input'), {
      target: { value: 'Second date draft' },
    });
    await act(() => vi.advanceTimersByTimeAsync(2000));

    expect(reviews.update).not.toHaveBeenCalled();
    expect(reviews.create).toHaveBeenLastCalledWith({
      review_date: date,
      review_type: 'daily',
      review_data: JSON.stringify({
        content: 'Second date draft',
        completed_items: [],
        date,
        week_start: null,
      }),
    });
    expect(screen.getByTestId('stub-review-editor')).toHaveTextContent('Second date draft');
  });

  it('queues edits made during the first save and updates the newly created review', async () => {
    reviews.getCompletedItems.mockResolvedValue([]);
    let finishSave;
    reviews.create.mockImplementation(
      () =>
        new Promise((resolve) => {
          finishSave = resolve;
        })
    );
    reviews.update.mockResolvedValue({ id: 31 });
    render(PersonalReview);
    await waitFor(() => expect(screen.getByTestId('stub-review-editor').textContent).not.toBe(''));
    const date = reviews.getCompletedItems.mock.calls[0][0];
    vi.useFakeTimers();

    await fireEvent.input(screen.getByTestId('review-editor-input'), {
      target: { value: 'First draft' },
    });
    await act(() => vi.advanceTimersByTimeAsync(2000));
    await fireEvent.input(screen.getByTestId('review-editor-input'), {
      target: { value: 'Latest draft' },
    });
    await act(() => vi.advanceTimersByTimeAsync(2000));
    expect(reviews.update).not.toHaveBeenCalled();
    await act(async () => finishSave({ id: 31 }));

    expect(reviews.create).toHaveBeenCalledTimes(1);
    expect(reviews.update).toHaveBeenCalledExactlyOnceWith(31, {
      review_data: JSON.stringify({
        content: 'Latest draft',
        completed_items: [],
        date,
        week_start: null,
      }),
    });
    expect(screen.getByTestId('stub-review-editor')).toHaveTextContent('Latest draft');
  });

  it('flushes the last draft once when leaving the review page', async () => {
    reviews.getCompletedItems.mockResolvedValue([]);
    reviews.create.mockResolvedValue({ id: 31 });
    const view = render(PersonalReview);
    await waitFor(() => expect(screen.getByTestId('stub-review-editor').textContent).not.toBe(''));
    const date = reviews.getCompletedItems.mock.calls[0][0];
    vi.useFakeTimers();

    await fireEvent.input(screen.getByTestId('review-editor-input'), {
      target: { value: 'Unsaved draft' },
    });
    await view.unmount();
    await act(() => vi.advanceTimersByTimeAsync(2000));

    expect(reviews.create).toHaveBeenCalledExactlyOnceWith({
      review_date: date,
      review_type: 'daily',
      review_data: JSON.stringify({
        content: 'Unsaved draft',
        completed_items: [],
        date,
        week_start: null,
      }),
    });
  });

  it("keeps the displayed date's completed items when an older load resolves late", async () => {
    // Deferred per date so the test controls resolution order.
    const pending = new Map();
    reviews.getCompletedItems.mockImplementation((startDate) => {
      return new Promise((resolve) => {
        pending.set(startDate, resolve);
      });
    });

    const today = formatDate(new Date());
    const yesterday = formatDate(new Date(Date.now() - 86400000));

    render(PersonalReview, { props: {} });

    // The initial (today) load is issued and stays in flight.
    await waitFor(() => expect(pending.has(today)).toBe(true));

    // Navigate to yesterday before today's load resolves: the component
    // starts a second, now-current load.
    await act(async () => {
      await fireEvent.click(screen.getByTestId('review-nav-prev'));
    });
    await waitFor(() => expect(pending.has(yesterday)).toBe(true));

    // Yesterday's results land first and are applied.
    await act(async () => {
      pending.get(yesterday)([{ id: 2, title: 'yesterday item' }]);
    });
    expect(await screen.findByTestId('stub-completed-item')).toHaveTextContent('yesterday item');

    // Today's superseded response arrives last and must be discarded.
    await act(async () => {
      pending.get(today)([{ id: 1, title: 'today item' }]);
    });

    const visible = screen.getAllByTestId('stub-completed-item');
    expect(visible).toHaveLength(1);
    expect(visible[0]).toHaveTextContent('yesterday item');
    expect(screen.queryByText('today item')).not.toBeInTheDocument();
  });
});
