/** @vitest-environment jsdom */

import '@testing-library/jest-dom/vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, vi } from 'vitest';
import { test as it } from '../../../test-support/http.js';
import MilestoneComments from './MilestoneComments.svelte';

const mocks = vi.hoisted(() => ({
  canEditOthersComments: vi.fn(),
}));

vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 1, first_name: 'Ada' } },
}));
vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { canEditOthersComments: mocks.canEditOthersComments, canComment: () => false },
}));
vi.mock('../../composables/useConfirm.js', () => ({ confirm: vi.fn() }));
// The Markdown editor is irrelevant to ordering; render a plain textarea.
vi.mock('../../editors/LazyMilkdownEditor.svelte', async () => ({
  default: (await import('./MilestoneCommentEditorStub.svelte')).default,
}));

describe('MilestoneComments', () => {
  beforeEach(({ http }) => {
    mocks.canEditOthersComments.mockReset().mockReturnValue(false);
    // The API returns the newest page first.
    http.json('GET', '/api/v2/milestones/50/comments?page_size=25', {
      data: {
        comments: [
          {
            id: 3,
            author_id: 1,
            content: 'third',
            created_at: '2026-01-03T10:00:00Z',
          },
          {
            id: 2,
            author_id: 2,
            content: 'second',
            created_at: '2026-01-02T10:00:00Z',
          },
          {
            id: 1,
            author_id: 1,
            content: 'first',
            created_at: '2026-01-01T10:00:00Z',
          },
        ],
        has_more: false,
        total: 3,
      },
    });
  });

  afterEach(() => cleanup());

  it('shows the composer while the first comment page is still loading', async ({ http }) => {
    let respond;
    http.route('GET', '/api/v2/milestones/50/comments?page_size=25', () => {
      return new Promise((resolve) => {
        respond = () =>
          resolve(
            Response.json({
              data: { comments: [], has_more: false, total: 0 },
            })
          );
      });
    });

    render(MilestoneComments, { milestoneId: 50 });

    expect(await screen.findByTestId('milestone-comment-editor')).toBeVisible();
    expect(screen.queryByTestId('milestone-comment')).not.toBeInTheDocument();
    respond();
    expect(await screen.findByText('comments.noComments')).toBeVisible();
  });

  it('keeps a comment posted while the first comment page is loading', async ({ http }) => {
    let respond;
    http.route('GET', '/api/v2/milestones/50/comments?page_size=25', () => {
      return new Promise((resolve) => {
        respond = () =>
          resolve(
            Response.json({
              data: {
                comments: [
                  {
                    id: 1,
                    author_id: 2,
                    content: 'existing',
                    created_at: '2026-01-01T10:00:00Z',
                  },
                ],
                has_more: false,
                total: 1,
              },
            })
          );
      });
    });
    const created = http.json(
      'POST',
      '/api/v2/milestones/50/comments',
      {
        data: {
          id: 99,
          author_id: 1,
          author_name: 'Ada',
          content: 'posted during load',
          created_at: '2026-01-04T10:00:00Z',
        },
      },
      { status: 201 }
    );

    render(MilestoneComments, { milestoneId: 50 });
    const input = await screen.findByTestId('milestone-comment-composer');
    await fireEvent.input(input, { target: { value: 'posted during load' } });
    const submit = screen.getByTestId('milestone-comment-submit');
    await waitFor(() => expect(submit).toBeEnabled());
    await fireEvent.click(submit);
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    await waitFor(() => expect(submit).toBeDisabled());

    respond();
    await waitFor(() => {
      const rows = screen.getAllByTestId('milestone-comment');
      expect(rows.map((row) => row.dataset.commentId)).toEqual(['99', '1']);
    });
    expect(screen.getByText('(2)')).toBeInTheDocument();
  });

  it('keeps a posted comment when the initial comment load fails', async ({ http }) => {
    let respond;
    http.route('GET', '/api/v2/milestones/50/comments?page_size=25', () => {
      return new Promise((resolve) => {
        respond = () => resolve(Response.json({ error: 'offline' }, { status: 500 }));
      });
    });
    const created = http.json(
      'POST',
      '/api/v2/milestones/50/comments',
      {
        data: {
          id: 99,
          author_id: 1,
          author_name: 'Ada',
          content: 'posted before load failure',
          created_at: '2026-01-04T10:00:00Z',
        },
      },
      { status: 201 }
    );

    render(MilestoneComments, { milestoneId: 50 });
    const input = await screen.findByTestId('milestone-comment-composer');
    await fireEvent.input(input, { target: { value: 'posted before load failure' } });
    const submit = screen.getByTestId('milestone-comment-submit');
    await waitFor(() => expect(submit).toBeEnabled());
    await fireEvent.click(submit);
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    await waitFor(() => expect(submit).toBeDisabled());

    respond();
    expect(await screen.findByText('comments.failedToLoad')).toBeVisible();
    await waitFor(() => {
      const rows = screen.getAllByTestId('milestone-comment');
      expect(rows.map((row) => row.dataset.commentId)).toEqual(['99']);
    });
    expect(screen.getByText('(1)')).toBeInTheDocument();
  });

  it('lists comments newest first below the composer', async ({ http }) => {
    render(MilestoneComments, { milestoneId: 50 });

    const rows = await screen.findAllByTestId('milestone-comment');
    expect(rows.map((row) => row.dataset.commentId)).toEqual(['3', '2', '1']);

    const composer = screen.getByTestId('milestone-comment-editor');
    expect(
      composer.compareDocumentPosition(rows[0]) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    expect(http.requests).toHaveLength(1);
    expect(screen.queryByTestId('milestone-comments-load-more')).not.toBeInTheDocument();
  });

  it('loads older comments with the next cursor and appends them', async ({ http }) => {
    http.json('GET', '/api/v2/milestones/50/comments?page_size=25', {
      data: {
        comments: [
          {
            id: 3,
            author_id: 1,
            content: 'third',
            created_at: '2026-01-03T10:00:00Z',
          },
        ],
        next_cursor: 'older-than-3',
        has_more: true,
        total: 2,
      },
    });
    const older = http.json(
      'GET',
      '/api/v2/milestones/50/comments?page_size=25&cursor=older-than-3',
      {
        data: {
          comments: [
            {
              id: 2,
              author_id: 2,
              content: 'second',
              created_at: '2026-01-02T10:00:00Z',
            },
          ],
          has_more: false,
        },
      }
    );
    render(MilestoneComments, { milestoneId: 50 });

    await fireEvent.click(await screen.findByTestId('milestone-comments-load-more'));

    await waitFor(() => {
      const rows = screen.getAllByTestId('milestone-comment');
      expect(rows.map((row) => row.dataset.commentId)).toEqual(['3', '2']);
    });
    expect(older).toHaveBeenCalledOnce();
    expect(http.requests).toHaveLength(2);
    expect(screen.queryByTestId('milestone-comments-load-more')).not.toBeInTheDocument();
    expect(screen.getByText('(2)')).toBeInTheDocument();
  });

  it('shows edit controls on foreign comments only to comment.edit_others holders on local milestones', async () => {
    const editableIds = async () => {
      const rows = await screen.findAllByTestId('milestone-comment');
      return rows
        .filter((row) => row.querySelector('[data-testid="milestone-comment-edit"]'))
        .map((row) => row.dataset.commentId);
    };

    mocks.canEditOthersComments.mockReturnValue(false);
    render(MilestoneComments, { milestoneId: 50, workspaceId: 4 });
    expect(await editableIds()).toEqual(['3', '1']);
    cleanup();

    mocks.canEditOthersComments.mockReturnValue(true);
    render(MilestoneComments, { milestoneId: 50, workspaceId: 4 });
    expect(await editableIds()).toEqual(['3', '2', '1']);
    expect(mocks.canEditOthersComments).toHaveBeenCalledWith(4);
    cleanup();

    // Global milestones have no workspace to grant the permission in.
    render(MilestoneComments, { milestoneId: 50 });
    expect(await editableIds()).toEqual(['3', '1']);
  });
});
