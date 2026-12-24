import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { boardPublications } from '../../api/boardPublications.js';
import BoardSharingEditor from './BoardSharingEditor.svelte';

vi.mock('../../api/boardPublications.js', () => ({
  boardPublications: {
    get: vi.fn(),
    save: vi.fn(),
    history: vi.fn(),
    revoke: vi.fn(),
    allowRepublish: vi.fn(),
  },
}));

const snapshot = () => ({
  collection_id: 9,
  name: 'Roadmap',
  owner_id: 7,
  owner_name: 'Board Owner',
  workspace_id: 3,
  scope: 'workspace_id = 3',
  enabled: false,
  standalone_enabled: true,
  slug: 'roadmap-board',
  milestone_swimlanes: false,
  policy: { mode: 'organisations', organisation_ids: [] },
  revision: 4,
  revoked_at: null,
  revoke_reason: '',
  changed_at: null,
  changed_by: null,
  instance_enabled: true,
  can_administer: false,
});

beforeEach(() => {
  vi.clearAllMocks();
  boardPublications.get.mockResolvedValue(snapshot());
  boardPublications.history.mockResolvedValue([]);
});
afterEach(cleanup);

describe('BoardSharingEditor', () => {
  it('cancels an edited publication without persisting policy or publication', async () => {
    const oncancel = vi.fn();
    render(BoardSharingEditor, { props: { collectionId: 9, oncancel } });
    await fireEvent.click(await screen.findByTestId('public-board-enabled'));
    await fireEvent.input(screen.getByTestId('public-board-slug'), {
      target: { value: 'changed-roadmap' },
    });
    await fireEvent.click(screen.getByTestId('public-board-cancel'));
    expect(oncancel).toHaveBeenCalledOnce();
    expect(boardPublications.save).not.toHaveBeenCalled();
    expect(boardPublications.revoke).not.toHaveBeenCalled();
  });

  it('saves publication and an empty restricted audience in one revisioned operation', async () => {
    const onsaved = vi.fn();
    boardPublications.save.mockResolvedValue({ ...snapshot(), enabled: true, revision: 5 });
    render(BoardSharingEditor, { props: { collectionId: 9, onsaved } });
    await fireEvent.click(await screen.findByTestId('public-board-enabled'));
    await fireEvent.click(screen.getByTestId('public-board-save'));
    await waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
    expect(boardPublications.save).toHaveBeenCalledExactlyOnceWith(9, {
      revision: 4,
      enabled: true,
      standalone_enabled: true,
      slug: 'roadmap-board',
      milestone_swimlanes: false,
      policy: { mode: 'organisations', organisation_ids: [] },
    });
    expect(onsaved).toHaveBeenCalledWith(
      expect.objectContaining({ revision: 5, enabled: true }),
      true
    );
  });

  it('retains the edited draft and reports a stale revision without closing', async () => {
    const onsaved = vi.fn();
    boardPublications.save.mockRejectedValue(Object.assign(new Error('Conflict'), { status: 409 }));
    render(BoardSharingEditor, { props: { collectionId: 9, onsaved } });
    await fireEvent.click(await screen.findByTestId('public-board-enabled'));
    await fireEvent.input(screen.getByTestId('public-board-slug'), {
      target: { value: 'edited-roadmap' },
    });
    await fireEvent.click(screen.getByTestId('public-board-save'));
    expect(await screen.findByText(/Sharing changed while you were editing/)).toBeTruthy();
    expect(screen.getByTestId('public-board-slug').value).toBe('edited-roadmap');
    expect(onsaved).not.toHaveBeenCalled();
  });

  it('waits for the current collection scope before publishing', async () => {
    let finishScope;
    const onbeforesave = vi.fn(() => new Promise(resolve => { finishScope = resolve; }));
    boardPublications.save.mockResolvedValue({ ...snapshot(), enabled: true, revision: 5 });
    render(BoardSharingEditor, { props: { collectionId: 9, onbeforesave } });
    await fireEvent.click(await screen.findByTestId('public-board-enabled'));
    await fireEvent.click(screen.getByTestId('public-board-save'));
    expect(onbeforesave).toHaveBeenCalledOnce();
    expect(boardPublications.save).not.toHaveBeenCalled();
    finishScope({ revision: 5 });
    await waitFor(() => expect(boardPublications.save).toHaveBeenCalledOnce());
    expect(boardPublications.save).toHaveBeenCalledWith(9, expect.objectContaining({ revision: 5 }));
  });

  it('does not publish when saving the current scope fails', async () => {
    const onsaved = vi.fn();
    const onbeforesave = vi.fn().mockRejectedValue(new Error('Scope could not be saved'));
    render(BoardSharingEditor, { props: { collectionId: 9, onbeforesave, onsaved } });
    await fireEvent.click(await screen.findByTestId('public-board-enabled'));
    await fireEvent.click(screen.getByTestId('public-board-save'));
    expect(await screen.findByText('Scope could not be saved')).toBeTruthy();
    expect(boardPublications.save).not.toHaveBeenCalled();
    expect(onsaved).not.toHaveBeenCalled();
  });

  it('does not publish after leaving while the scope save is pending', async () => {
    let finishScope;
    const onbeforesave = vi.fn(() => new Promise(resolve => { finishScope = resolve; }));
    const view = render(BoardSharingEditor, { props: { collectionId: 9, onbeforesave } });
    await fireEvent.click(await screen.findByTestId('public-board-enabled'));
    await fireEvent.click(screen.getByTestId('public-board-save'));
    view.unmount();
    finishScope({ revision: 5 });
    await waitFor(() => expect(screen.queryByTestId('board-sharing-editor')).not.toBeInTheDocument());
    expect(boardPublications.save).not.toHaveBeenCalled();
  });

  it('keeps owner controls read-only after an administrative revoke', async () => {
    boardPublications.get.mockResolvedValue({
      ...snapshot(),
      revoked_at: '2026-11-16T12:00:00Z',
      revoke_reason: 'Compliance review',
    });
    render(BoardSharingEditor, { props: { collectionId: 9 } });
    await screen.findByTestId('public-board-enabled');
    expect(screen.getByTestId('public-board-save').disabled).toBe(true);
    expect(document.getElementById('public-board-enabled-input').disabled).toBe(true);
    expect(screen.queryByTestId('public-board-allow-republish')).toBeNull();
    expect(screen.getByText(/Compliance review/)).toBeTruthy();
  });
});
