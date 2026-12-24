import { beforeEach, describe, expect, it, vi } from 'vitest';
import { portal } from '../api/portal.js';

const mocks = vi.hoisted(() => ({
  authenticated: true,
  addRequestAttachment: vi.fn(),
  addRequestComment: vi.fn(),
  closeProfileMenu: vi.fn(),
  getApproval: vi.fn(),
  getMyApprovals: vi.fn(),
  getMyRequests: vi.fn(),
  getRequestAttachments: vi.fn(),
  getRequestComments: vi.fn(),
  getRequestDetail: vi.fn(),
  listDrafts: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock('../api/portal.js', () => ({
  portal: {
        addRequestAttachment: mocks.addRequestAttachment,
        addRequestComment: mocks.addRequestComment,
        getApproval: mocks.getApproval,
        getMyApprovals: mocks.getMyApprovals,
        getMyRequests: mocks.getMyRequests,
        getRequestAttachments: mocks.getRequestAttachments,
        getRequestComments: mocks.getRequestComments,
        getRequestDetail: mocks.getRequestDetail,
        requestAttachmentUrl: (slug, itemId, attachmentId) =>
          `/api/portal/${slug}/requests/${itemId}/attachments/${attachmentId}/download`,
        drafts: { list: mocks.listDrafts },
      },
}));

vi.mock('../router.js', () => ({ navigate: mocks.navigate }));

vi.mock('../stores/auth.svelte.js', () => ({
  authStore: {
      get isAuthenticated() {
        return mocks.authenticated;
      },
    },
}));

vi.mock('./portalAuth.svelte.js', () => ({
  portalAuthStore: { isAuthenticated: false },
}));

vi.mock('./toasts.svelte.js', () => ({ surfaceError: vi.fn(), errorToast: vi.fn() }));

import { configurePortalActivityStore, portalActivityStore, portalApprovalsStore, portalDraftsStore, portalRequestsStore } from './portalActivity.svelte.js';

function deferred() {
  let resolve;
  const promise = new Promise((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.authenticated = true;
  portalActivityStore.reset();
  configurePortalActivityStore({
    closeProfileMenu: mocks.closeProfileMenu,
    getSlug: () => 'support',
  });
});

describe('portal activity stores', () => {
  it('discards an approval draft when history selects another approval', async () => {
    mocks.getApproval.mockResolvedValueOnce({ id: 3 }).mockResolvedValueOnce({ id: 4 });
    await portalApprovalsStore.view({ id: 3 });
    portalApprovalsStore.comment = 'only for approval 3';
    await portalApprovalsStore.loadAndView('4');
    expect(portalApprovalsStore.selected.id).toBe(4);
    expect(portalApprovalsStore.comment).toBe('');
    expect(mocks.navigate).toHaveBeenCalledTimes(1);
  });

  it('clears unsent comments when leaving through the requests header', async () => {
    await portalRequestsStore.toggle();
    await portalRequestsStore.view({ id: 3 });
    portalRequestsStore.newComment = 'private draft for 3';
    await portalRequestsStore.toggle();
    await portalRequestsStore.toggle();
    await portalRequestsStore.view({ id: 4 });
    expect(portalRequestsStore.newComment).toBe('');
    await portalRequestsStore.addComment();
    expect(mocks.addRequestComment).not.toHaveBeenCalled();
  });

  it('keeps request, draft, and approval views mutually exclusive', () => {
    portalRequestsStore.setVisible(true);
    expect(portalRequestsStore.visible).toBe(true);

    portalDraftsStore.setVisible(true);
    expect(portalRequestsStore.visible).toBe(false);
    expect(portalDraftsStore.visible).toBe(true);

    portalApprovalsStore.setVisible(true);
    expect(portalDraftsStore.visible).toBe(false);
    expect(portalApprovalsStore.visible).toBe(true);
  });

  it('hydrates activity counts from bootstrap data', () => {
    portalActivityStore.hydrate({
      authenticated: true,
      my_requests: [{ id: 1, status_is_completed: false }, { id: 2, status_is_completed: true }],
      my_approvals: [{ id: 3, status: 'pending' }, { id: 4, status: 'approved' }],
    });

    expect(portalRequestsStore.openCount).toBe(1);
    expect(portalApprovalsStore.pendingCount).toBe(1);
  });

  it('follows a merged request to its canonical', async () => {
    mocks.getRequestDetail
      .mockResolvedValueOnce({ id: 7, merged_into_item_id: 42 })
      .mockResolvedValueOnce({ id: 42, title: 'Canonical request' });
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    await portalRequestsStore.loadAndView(7);

    expect(mocks.getRequestDetail).toHaveBeenNthCalledWith(1, 'support', 7);
    expect(mocks.getRequestDetail).toHaveBeenNthCalledWith(2, 'support', 42);
    expect(portalRequestsStore.selected).toMatchObject({ id: 42 });
  });

  it('falls back to a merged duplicate when the canonical is not readable', async () => {
    mocks.getRequestDetail
      .mockResolvedValueOnce({ id: 7, merged_into_item_id: 42 })
      .mockRejectedValueOnce(new Error('not found'))
      .mockResolvedValueOnce({ id: 7, title: 'Own duplicate' });
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    await portalRequestsStore.loadAndView(7);

    expect(portalRequestsStore.selected).toMatchObject({ id: 7 });
  });

  it('ignores attachments that resolve after switching requests (WI-1589)', async () => {
    const delayedAttachments = deferred();
    mocks.getRequestDetail.mockResolvedValueOnce({ id: 1 }).mockResolvedValueOnce({ id: 2 });
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments
      .mockReturnValueOnce(delayedAttachments.promise)
      .mockResolvedValueOnce([{ id: 'b', filename: 'b.txt' }]);

    const first = portalRequestsStore.loadAndView(1);
    // The detail generation check may drop a superseded load before it starts
    // its attachment read, so wait until request 1's read is actually in
    // flight before switching.
    await vi.waitFor(() => expect(mocks.getRequestAttachments).toHaveBeenCalledTimes(1));
    await portalRequestsStore.loadAndView(2);
    delayedAttachments.resolve([{ id: 'a', filename: 'a.txt' }]);
    await first;

    expect(portalRequestsStore.selected).toMatchObject({ id: 2 });
    expect(portalRequestsStore.attachments).toEqual([{ id: 'b', filename: 'b.txt' }]);
  });

  it('does not append an upload that completes after switching requests (WI-1589)', async () => {
    const upload = deferred();
    mocks.getRequestDetail.mockResolvedValueOnce({ id: 1 }).mockResolvedValueOnce({ id: 2 });
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    await portalRequestsStore.loadAndView(1);
    mocks.addRequestAttachment.mockReturnValue(upload.promise);
    const pendingUpload = portalRequestsStore.addAttachment({ name: 'a.txt' });
    await portalRequestsStore.loadAndView(2);
    upload.resolve({ attachment: { id: 'a', filename: 'a.txt' } });
    await pendingUpload;

    expect(portalRequestsStore.selected).toMatchObject({ id: 2 });
    expect(portalRequestsStore.attachments).toEqual([]);
  });

  it('does not append a comment that completes after switching requests', async () => {
    const commentPost = deferred();
    mocks.getRequestDetail.mockResolvedValueOnce({ id: 1 }).mockResolvedValueOnce({ id: 2 });
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    await portalRequestsStore.view({ id: 1 });
    portalRequestsStore.newComment = 'about request 1';
    mocks.addRequestComment.mockReturnValue(commentPost.promise);
    const pendingComment = portalRequestsStore.addComment();

    await portalRequestsStore.view({ id: 2 });
    portalRequestsStore.newComment = 'draft for request 2';
    commentPost.resolve({ id: 99, content: 'about request 1' });
    await pendingComment;

    expect(portalRequestsStore.selected).toMatchObject({ id: 2 });
    expect(portalRequestsStore.comments).toEqual([]);
    expect(portalRequestsStore.newComment).toBe('draft for request 2');
  });

  it('discards a delayed request response after reset', async () => {
    const requestLoad = deferred();
    mocks.getMyRequests.mockReturnValue(requestLoad.promise);
    const pendingLoad = portalRequestsStore.load();

    portalActivityStore.reset();
    requestLoad.resolve([{ id: 1, status_is_completed: false }]);
    await pendingLoad;

    expect(portalRequestsStore.requests).toEqual([]);
    expect(portalRequestsStore.loading).toBe(false);
  });

  it('loads each activity domain through its focused store', async () => {
    mocks.getMyRequests.mockResolvedValue([{ id: 1 }]);
    mocks.listDrafts.mockResolvedValue([{ id: 2 }]);
    mocks.getMyApprovals.mockResolvedValue([{ id: 3, status: 'pending' }]);

    await Promise.all([
      portalRequestsStore.load(),
      portalDraftsStore.load(),
      portalApprovalsStore.load(),
    ]);

    expect(mocks.getMyRequests).toHaveBeenCalledWith('support');
    expect(mocks.listDrafts).toHaveBeenCalledWith('support');
    expect(mocks.getMyApprovals).toHaveBeenCalledWith('support');
    expect(portalRequestsStore.requests).toEqual([{ id: 1 }]);
    expect(portalDraftsStore.drafts).toEqual([{ id: 2 }]);
    expect(portalApprovalsStore.approvals).toEqual([{ id: 3, status: 'pending' }]);
  });

  it('loads attachments alongside comments when viewing a request', async () => {
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([
      { id: 7, original_filename: 'log.txt', file_size: 12 },
    ]);

    await portalRequestsStore.view({ id: 41 });

    expect(mocks.getRequestAttachments).toHaveBeenCalledWith('support', 41);
    expect(portalRequestsStore.attachments).toEqual([
      { id: 7, original_filename: 'log.txt', file_size: 12 },
    ]);
    expect(portalRequestsStore.attachmentUrl(7)).toBe(
      '/api/portal/support/requests/41/attachments/7/download'
    );
  });

  it('keeps the timeline usable when loading attachments fails', async () => {
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockRejectedValue(new Error('offline'));

    await portalRequestsStore.view({ id: 42 });

    expect(portalRequestsStore.attachments).toEqual([]);
  });

  it('uploads an attachment onto the selected request and appends it', async () => {
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);
    // The upload endpoint answers with an AttachmentUploadResponse wrapper.
    mocks.addRequestAttachment.mockResolvedValue({
      success: true,
      message: 'File uploaded successfully',
      attachment: { id: 9, original_filename: 'proof.png' },
    });
    await portalRequestsStore.view({ id: 43 });

    const file = new File(['data'], 'proof.png');
    await portalRequestsStore.addAttachment(file);

    expect(mocks.addRequestAttachment).toHaveBeenCalledWith('support', 43, file);
    expect(portalRequestsStore.attachments).toEqual([{ id: 9, original_filename: 'proof.png' }]);
    expect(portalRequestsStore.attachmentUrl(9)).toBe(
      '/api/portal/support/requests/43/attachments/9/download'
    );
    expect(portalRequestsStore.uploadingAttachment).toBe(false);
  });

  it('reports a failed attachment upload without appending it', async () => {
    const { errorToast } = await import('./toasts.svelte.js');
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);
    mocks.addRequestAttachment.mockRejectedValue(Object.assign(new Error('too large'), { status: 413 }));
    await portalRequestsStore.view({ id: 44 });

    await portalRequestsStore.addAttachment(new File(['x'], 'big.png'));

    expect(errorToast).toHaveBeenCalledWith('too large');
    expect(portalRequestsStore.attachments).toEqual([]);
    expect(portalRequestsStore.uploadingAttachment).toBe(false);
  });

  it('clears attachments when the detail closes', async () => {
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([{ id: 7 }]);
    await portalRequestsStore.view({ id: 45 });
    expect(portalRequestsStore.attachments).toEqual([{ id: 7 }]);

    portalRequestsStore.closeDetail();

    expect(portalRequestsStore.attachments).toEqual([]);
  });

  it('starts the list load from setVisible so callers do not fetch again (WI-2336)', async () => {
    mocks.getMyRequests.mockResolvedValue([{ id: 1 }]);

    portalRequestsStore.setVisible(true);

    await vi.waitFor(() => expect(portalRequestsStore.requests).toEqual([{ id: 1 }]));
    expect(mocks.getMyRequests).toHaveBeenCalledTimes(1);
    expect(mocks.getMyRequests).toHaveBeenCalledWith('support');
  });

  it('ignores a detail response that resolves after switching requests (WI-2337)', async () => {
    const firstDetail = deferred();
    // Reset the shared mock so no once-value queued by an earlier test can
    // stand in for this scenario's responses.
    mocks.getRequestDetail.mockReset();
    mocks.getRequestDetail.mockImplementation((_slug, id) =>
      id === 1 ? firstDetail.promise : Promise.resolve({ id, title: 'Second' })
    );
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    const pendingFirst = portalRequestsStore.loadAndView(1);
    await Promise.resolve();
    await portalRequestsStore.loadAndView(2);
    firstDetail.resolve({ id: 1, title: 'First' });
    await pendingFirst;

    expect(portalRequestsStore.selected).toMatchObject({ id: 2, title: 'Second' });
  });

  it('does not commit comments that resolve after the detail closes (WI-2337)', async () => {
    const commentLoad = deferred();
    mocks.getRequestDetail.mockResolvedValue({ id: 1 });
    mocks.getRequestComments.mockReturnValue(commentLoad.promise);
    mocks.getRequestAttachments.mockResolvedValue([]);

    const pending = portalRequestsStore.loadAndView(1);
    await Promise.resolve();
    portalRequestsStore.closeDetail();
    commentLoad.resolve([{ id: 5, content: 'late comment' }]);
    await pending;

    expect(portalRequestsStore.comments).toEqual([]);
  });

  it('does not commit attachments that resolve after reset (WI-2337)', async () => {
    const attachmentLoad = deferred();
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockReturnValue(attachmentLoad.promise);

    const pending = portalRequestsStore.view({ id: 1 });
    await Promise.resolve();
    portalActivityStore.reset();
    attachmentLoad.resolve([{ id: 9 }]);
    await pending;

    expect(portalRequestsStore.attachments).toEqual([]);
  });

  it('ignores a related item that resolves after switching approvals (WI-2337)', async () => {
    const firstRequest = deferred();
    mocks.getApproval.mockReset();
    mocks.getRequestDetail.mockReset();
    mocks.getApproval.mockImplementation((_slug, id) =>
      Promise.resolve(id === 1 ? { id: 1, item_id: 10 } : { id: 2, item_id: 20 })
    );
    mocks.getRequestDetail.mockImplementation((_slug, id) =>
      id === 10 ? firstRequest.promise : Promise.resolve({ id, title: 'Second' })
    );

    const pendingFirst = portalApprovalsStore.loadAndView(1);
    await Promise.resolve();
    await portalApprovalsStore.loadAndView(2);
    firstRequest.resolve({ id: 10, title: 'First' });
    await pendingFirst;

    expect(portalApprovalsStore.selected).toMatchObject({ id: 2 });
    expect(portalApprovalsStore.selectedRequest).toMatchObject({ id: 20, title: 'Second' });
  });
});

  it('does not restore a detail that resolves after leaving the requests view (WI-2337)', async () => {
    const firstDetail = deferred();
    mocks.getRequestDetail.mockReset();
    mocks.getRequestDetail.mockImplementation((_slug, id) =>
      id === 1 ? firstDetail.promise : Promise.resolve({ id })
    );
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    const pending = portalRequestsStore.loadAndView(1);
    await Promise.resolve();
    // Navigating Home clears the selection.
    portalRequestsStore.setVisible(false);
    firstDetail.resolve({ id: 1, title: 'Stale' });
    await pending;

    expect(portalRequestsStore.selected).toBeNull();
  });

  it('does not restore a detail that resolves after switching modules (WI-2337)', async () => {
    const firstDetail = deferred();
    mocks.getRequestDetail.mockReset();
    mocks.getRequestDetail.mockImplementation((_slug, id) =>
      id === 1 ? firstDetail.promise : Promise.resolve({ id })
    );
    mocks.getRequestComments.mockResolvedValue([]);
    mocks.getRequestAttachments.mockResolvedValue([]);

    const pending = portalRequestsStore.loadAndView(1);
    await Promise.resolve();
    portalDraftsStore.setVisible(true);
    firstDetail.resolve({ id: 1, title: 'Stale' });
    await pending;

    expect(portalRequestsStore.selected).toBeNull();
  });
