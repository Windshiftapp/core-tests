/** @vitest-environment jsdom */

import '@testing-library/jest-dom/vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, vi } from 'vitest';
import { test as it } from '../../../test-support/http.js';
import { milestones } from '../../api/planning.js';
import MilestoneActivity from './MilestoneActivity.svelte';

const firstPage = '/api/v2/milestones/7/activity?page=1&page_size=50';
const nextPage = '/api/v2/milestones/7/activity?page=2&page_size=50';
let getActivity;

vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));

// A request the test settles by hand, to control the order responses arrive in.
function deferred() {
  /** @type {(value: any) => void} */
  let resolve = () => {};
  const promise = new Promise((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

// One feed page; each entry's actor name identifies it in the rendered list.
function feed(names, hasMore = false) {
  return Response.json({
    data: {
      entries: names.map((name) => ({
        id: `milestone_comment:${name}`,
        type: 'milestone_comment_added',
        actor_kind: 'user',
        actor_name: name,
        occurred_at: '2026-01-01T10:00:00Z',
      })),
      has_more: hasMore,
    },
  });
}

// Let a settled request run its handler and Svelte update the DOM. The
// component awaited the promise first, so its handler runs before ours.
async function settle(request) {
  await request;
  await tick();
}

async function shownActors(expected) {
  await waitFor(() => {
    const rows = screen.queryAllByTestId('milestone-activity-entry');
    expect(rows).toHaveLength(expected.length);
    for (const [index, name] of expected.entries()) {
      expect(within(rows[index]).getByText(name)).toBeInTheDocument();
    }
  });
}

describe('MilestoneActivity', () => {
  beforeEach(() => {
    getActivity = vi.spyOn(milestones, 'getActivity');
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('drops a Load more page that arrives after the feed reloaded', async ({ http }) => {
    const olderPage = deferred();
    const first = http.route('GET', firstPage, () => feed(['old-1'], true));
    const older = http.route('GET', nextPage, () => olderPage.promise);

    const { rerender } = render(MilestoneActivity, { milestoneId: 7, reloadToken: 0 });
    await shownActors(['old-1']);

    await fireEvent.click(screen.getByTestId('milestone-activity-load-more'));
    await waitFor(() => expect(older).toHaveBeenCalledOnce());
    const pendingOlder = getActivity.mock.results[1].value;
    first.mockImplementation(() => feed(['new-1'], true));
    await rerender({ milestoneId: 7, reloadToken: 1 });
    await shownActors(['new-1']);

    olderPage.resolve(feed(['old-2']));
    await settle(pendingOlder);
    await shownActors(['new-1']);
    // The reloaded feed still asks for its own page 2.
    expect(screen.getByTestId('milestone-activity-load-more')).toBeInTheDocument();
  });

  it('keeps the latest reload when an earlier one answers last', async ({ http }) => {
    const first = deferred();
    const second = deferred();
    const read = http.route('GET', firstPage, () => second.promise);
    read.mockImplementationOnce(() => first.promise);

    const { rerender } = render(MilestoneActivity, { milestoneId: 7, reloadToken: 0 });
    await waitFor(() => expect(read).toHaveBeenCalledOnce());
    const pendingFirst = getActivity.mock.results[0].value;
    await rerender({ milestoneId: 7, reloadToken: 1 });
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));

    second.resolve(feed(['latest']));
    await shownActors(['latest']);
    first.resolve(feed(['stale']));
    await settle(pendingFirst);
    await shownActors(['latest']);
  });

  it('clears a Load more error once a retry succeeds', async ({ http }) => {
    http.route('GET', firstPage, () => feed(['first'], true));
    const more = http.route('GET', nextPage, () => feed(['second']));
    more.mockImplementationOnce(() =>
      Response.json(
        {
          error: { code: 'unavailable', message: 'Activity temporarily unavailable' },
        },
        { status: 503 }
      )
    );
    const errors = vi.spyOn(console, 'error').mockImplementation(() => {});

    render(MilestoneActivity, { milestoneId: 7 });
    await shownActors(['first']);

    await fireEvent.click(screen.getByTestId('milestone-activity-load-more'));
    expect(await screen.findByText('dialogs.alerts.failedToLoad')).toBeInTheDocument();
    expect(errors).toHaveBeenCalledExactlyOnceWith(
      'Failed to load more milestone activity:',
      expect.objectContaining({ status: 503, code: 'unavailable' })
    );

    await fireEvent.click(screen.getByTestId('milestone-activity-load-more'));
    await shownActors(['first', 'second']);
    expect(screen.queryByText('dialogs.alerts.failedToLoad')).not.toBeInTheDocument();
    expect(more).toHaveBeenCalledTimes(2);
  });
});
