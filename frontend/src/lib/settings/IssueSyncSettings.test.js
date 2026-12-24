import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { issueSync } from '../api/scm.js';
import { workspaces } from '../api/workspaces.js';
import IssueSyncSettings from './IssueSyncSettings.svelte';
import { loadIssueSyncPageData } from './issueSyncData.js';

vi.mock('../api/scm.js', () => ({
  issueSync: {
    preflight: vi.fn(),
    getStatus: vi.fn().mockResolvedValue({}),
    getItems: vi.fn().mockResolvedValue([]),
    updateConfig: vi.fn(),
  },
}));
vi.mock('../api/workspaces.js', () => ({ workspaces: { getStatuses: vi.fn() } }));
vi.mock('../api/users.js', () => ({ getAssignableUsers: async () => [] }));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key, i18n: { getLocale: () => 'en' } }));
vi.mock('../utils/systemLabels.js', () => ({ objectDisplayName: (item) => item.name }));
vi.mock('../stores/workspaceDataStore.svelte.js', () => ({ workspaceDataStore: {} }));
vi.mock('./issueSyncData.js', () => ({
  loadIssueSyncPageData: vi.fn(async () => ({
    config: {
      workspace_repository_id: 7,
      default_item_type_id: 1,
      sync_enabled: false,
      sync_comments: false,
      status_mapping: '{"open":11,"closed":12}',
      reverse_status_mapping: '{"11":"open","12":"closed"}',
    },
    linkedRepositories: [{ id: 7, repository_name: 'org/repo' }],
    itemTypes: [
      { id: 1, name: 'Original' },
      { id: 2, name: 'Latest' },
    ],
    priorities: [],
    users: [],
    milestones: [],
  })),
}));

const scrollIntoView = Element.prototype.scrollIntoView;

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  if (scrollIntoView) Element.prototype.scrollIntoView = scrollIntoView;
  else delete Element.prototype.scrollIntoView;
  vi.clearAllMocks();
});

it('explains manual webhook only connections before saving a draft', async () => {
  const page = await loadIssueSyncPageData();
  page.config = null;
  page.linkedRepositories[0].provider_type = 'gitlab';
  loadIssueSyncPageData.mockResolvedValueOnce(page);
  render(IssueSyncSettings, { workspaceId: 5 });
  const repository = await screen.findByTestId('issue-sync-repository');
  await fireEvent.change(repository, { target: { value: '7' } });
  expect(screen.getByText('issueSync.unsupported')).toBeTruthy();
  expect(screen.getByTestId('issue-sync-save').disabled).toBe(true);
  expect(issueSync.preflight).not.toHaveBeenCalled();
});

it('checks access before enabling and lets read-only connections import without pushback', async () => {
  const page = await loadIssueSyncPageData();
  page.config.reverse_status_mapping = '{}';
  loadIssueSyncPageData.mockResolvedValueOnce(page);
  workspaces.getStatuses.mockResolvedValue([{ id: 11, name: 'Open' }, { id: 12, name: 'Done' }]);
  issueSync.preflight
    .mockRejectedValueOnce(new Error('Cannot read issues'))
    .mockResolvedValueOnce({ issue_write: 'denied', webhook: 'no_callback' })
    .mockResolvedValueOnce({ issue_write: 'unknown', webhook: 'denied' });
  render(IssueSyncSettings, { workspaceId: 5 });
  await fireEvent.click(await screen.findByTestId('issue-sync-enabled'));
  await screen.findByText('Cannot read issues');
  expect(issueSync.preflight).toHaveBeenCalledWith(5, 7);
  const save = screen.getByTestId('issue-sync-save');
  expect(save.disabled).toBe(true);
  await fireEvent.click(screen.getByTestId('issue-sync-check'));
  await screen.findByText('issueSync.noCallback');
  expect(save.disabled).toBe(false);
  await fireEvent.click(screen.getByTestId('issue-sync-comments'));
  expect(screen.getByText('issueSync.writeRequired')).toBeTruthy();
  expect(save.disabled).toBe(true);
  await fireEvent.click(screen.getByTestId('issue-sync-check'));
  await screen.findByText('issueSync.writeUnknown');
  expect(screen.getByText('issueSync.noHookAccess')).toBeTruthy();
  expect(save.disabled).toBe(false);
  expect(issueSync.updateConfig).not.toHaveBeenCalled();
});

it('blocks reverse mappings on confirmed write denial and ignores an obsolete access check', async () => {
  workspaces.getStatuses.mockResolvedValue([{ id: 11, name: 'Open' }, { id: 12, name: 'Done' }]);
  const stale = Promise.withResolvers();
  issueSync.preflight.mockReturnValueOnce(stale.promise)
    .mockResolvedValueOnce({ issue_write: 'denied', webhook: 'allowed' });
  render(IssueSyncSettings, { workspaceId: 5 });
  const toggle = await screen.findByTestId('issue-sync-enabled');
  await fireEvent.click(toggle);
  await fireEvent.click(toggle);
  await fireEvent.click(toggle);
  await screen.findByText('issueSync.writeRequired');
  stale.resolve({ issue_write: 'allowed', webhook: 'allowed' });
  await tick();
  expect(screen.getByTestId('issue-sync-save').disabled).toBe(true);
  expect(screen.getByText('issueSync.writeRequired')).toBeTruthy();
});

it('refreshes only status during a run and stops polling when it finishes', async () => {
  vi.useFakeTimers();
  workspaces.getStatuses.mockResolvedValue([]);
  issueSync.getStatus
    .mockResolvedValueOnce({ running: true, progress: { phase: 'issues', pages_completed: 3 } })
    .mockResolvedValueOnce({ running: true, progress: { phase: 'comments', pages_completed: 9 } })
    .mockResolvedValueOnce({ running: false, progress: { phase: 'complete', pages_completed: 12 } });
  render(IssueSyncSettings, { workspaceId: 5 });
  await vi.advanceTimersByTimeAsync(0);
  expect(screen.getByTestId('issue-sync-trigger').disabled).toBe(true);
  await vi.advanceTimersByTimeAsync(5000);
  expect(screen.getByTestId('issue-sync-progress').textContent).toContain('issueSync.phases.comments');
  expect(issueSync.getItems).toHaveBeenCalledOnce();
  await vi.advanceTimersByTimeAsync(15000);
  expect(screen.getByTestId('issue-sync-trigger').disabled).toBe(false);
  expect(issueSync.getStatus).toHaveBeenCalledTimes(3);
  expect(issueSync.getItems).toHaveBeenCalledTimes(2);
});

it('shows partial progress, remaining pages and the provider retry time after failure', async () => {
  workspaces.getStatuses.mockResolvedValue([]);
  issueSync.getStatus.mockResolvedValueOnce({
    last_sync_error: 'comments page 3: rate limited',
    progress: {
      phase: 'comments',
      pages_completed: 45,
      remaining_pages: 13,
      failures: 2,
      retry_at: '2026-12-19T08:00:00Z',
    },
  });
  render(IssueSyncSettings, { workspaceId: 5 });
  const progress = await screen.findByTestId('issue-sync-progress');
  expect(progress.textContent).toContain('issueSync.phases.comments');
  expect(progress.textContent).toMatch(/completedPages\s*45/);
  expect(progress.textContent).toMatch(/remainingPages\s*13/);
  expect(progress.textContent).toMatch(/failedAttempts\s*2/);
  expect(progress.textContent).toContain('issueSync.retryAt');
  expect(screen.getByText('comments page 3: rate limited')).toBeTruthy();
});

it('pages synced items without replacing the form or showing stale responses', async () => {
  workspaces.getStatuses.mockResolvedValue([]);
  issueSync.getStatus.mockResolvedValueOnce({ synced_item_count: 5000 });
  const row = (number) => ({
    github_issue_number: number,
    github_issue_url: `https://example.org/issues/${number}`,
    item_title: `Synced issue ${number}`,
  });
  const second = Promise.withResolvers();
  issueSync.getItems
    .mockResolvedValueOnce([row(1)])
    .mockReturnValueOnce(second.promise)
    .mockResolvedValueOnce([row(4976)]);
  render(IssueSyncSettings, { workspaceId: 5 });
  await screen.findByText('5000');
  expect(issueSync.getItems).toHaveBeenCalledWith(5, 1, 25);
  await fireEvent.click(screen.getByTestId('pagination-next'));
  expect(issueSync.getItems).toHaveBeenLastCalledWith(5, 2, 25);
  await fireEvent.click(screen.getByText('200'));
  await screen.findByText('#4976');
  second.resolve([row(26)]);
  await tick();
  expect(screen.queryByText('#26')).toBeNull();
  expect(screen.queryByText('#1')).toBeNull();
  expect(screen.getByTestId('pagination-next').disabled).toBe(true);
  expect(issueSync.getStatus).toHaveBeenCalledOnce();
});

it('only saves mappings for the latest item type when status requests finish out of order', async () => {
  Element.prototype.scrollIntoView = vi.fn();
  const original = Promise.withResolvers();
  const latest = Promise.withResolvers();
  workspaces.getStatuses.mockImplementation((_, id) => {
    if (id === 1) return original.promise;
    if (id === 2) return latest.promise;
    return Promise.resolve([]);
  });
  render(IssueSyncSettings, { workspaceId: 5 });
  await fireEvent.click(await screen.findByTestId('issue-sync-type'));
  await fireEvent.click(screen.getAllByTestId('issue-sync-type-option')[1]);
  const save = screen.getByTestId('issue-sync-save');
  expect(workspaces.getStatuses).toHaveBeenCalledWith(5, 2);
  expect(save.disabled).toBe(true);
  latest.resolve([{ id: 21, name: 'New workflow' }]);
  await screen.findByText('New workflow', { selector: 'span' });
  const open = screen.getByTestId('issue-sync-open');
  await fireEvent.change(open, { target: { value: '21' } });
  original.resolve([{ id: 11, name: 'Old workflow' }]);
  await original.promise;
  await tick();
  expect(screen.queryByText('Old workflow', { selector: 'span' })).toBeNull();
  await fireEvent.click(save);
  await waitFor(() => expect(issueSync.updateConfig).toHaveBeenCalledOnce());
  const payload = issueSync.updateConfig.mock.calls[0][1];
  expect(payload.default_item_type_id).toBe(2);
  expect(JSON.parse(payload.status_mapping)).toEqual({ open: 21 });
  expect(JSON.parse(payload.reverse_status_mapping)).toEqual({});
});

it('blocks saves after a failed status request and removes stale reverse mappings on retry', async () => {
  workspaces.getStatuses
    .mockRejectedValueOnce(new Error('Workflow unavailable'))
    .mockResolvedValueOnce([{ id: 11, name: 'Still valid' }]);
  render(IssueSyncSettings, { workspaceId: 5 });
  await screen.findByText('Workflow unavailable');
  const save = screen.getByTestId('issue-sync-save');
  expect(save.disabled).toBe(true);
  await fireEvent.click(screen.getByText('common.retry'));
  await waitFor(() => expect(save.disabled).toBe(false));
  await fireEvent.click(save);
  const payload = issueSync.updateConfig.mock.calls[0][1];
  expect(JSON.parse(payload.status_mapping)).toEqual({ open: 11 });
  expect(JSON.parse(payload.reverse_status_mapping)).toEqual({ 11: 'open' });
});

it('lets an administrator repair a legacy null mapping without enabling an incomplete sync', async () => {
  const page = await loadIssueSyncPageData();
  page.config.status_mapping = 'null';
  page.config.reverse_status_mapping = 'null';
  page.config.sync_enabled = true;
  loadIssueSyncPageData.mockResolvedValueOnce(page);
  workspaces.getStatuses.mockResolvedValue([{ id: 11, name: 'Available' }]);
  render(IssueSyncSettings, { workspaceId: 5 });
  const open = await screen.findByTestId('issue-sync-open');
  const save = screen.getByTestId('issue-sync-save');
  await fireEvent.change(open, { target: { value: '11' } });
  expect(save.disabled).toBe(true);
  await fireEvent.change(screen.getByTestId('issue-sync-closed'), { target: { value: '11' } });
  expect(save.disabled).toBe(false);
});

it('shows the saved repository and allows removal when it is no longer available for sync', async () => {
  const page = await loadIssueSyncPageData();
  page.config.repository_name = 'org/previous';
  page.linkedRepositories = [];
  loadIssueSyncPageData.mockResolvedValueOnce(page);
  workspaces.getStatuses.mockResolvedValue([]);
  render(IssueSyncSettings, { workspaceId: 5 });
  const repository = await screen.findByTestId('issue-sync-repository');
  expect(repository.disabled).toBe(true);
  expect(repository.value).toBe('7');
  expect(repository.selectedOptions[0].textContent).toContain('org/previous');
  expect(screen.getByTestId('issue-sync-save').disabled).toBe(true);
  expect(screen.getByTestId('issue-sync-trigger').disabled).toBe(true);
  expect(screen.getByTestId('issue-sync-delete').disabled).toBe(false);
});
