import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { approvals } from '../../api/approvals.js';
import {
  itemIntegrationLinks,
  userIntegrations,
  zammadConnections,
  zammadTickets,
} from '../../api/integrations.js';
import { items } from '../../api/items.js';
import { itemSCMLinks } from '../../api/scm.js';
import { authStore } from '../../stores/auth.svelte.js';
import { t } from '../../stores/i18n.svelte.js';
import { workspacesStore } from '../../stores/workspaces.svelte.js';
import ItemDetailSidebar from './ItemDetailSidebar.svelte';

vi.mock('../sla/slaState.js', () => ({ getItemSLA: vi.fn(async () => []) }));
vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));

const item = { id: 42, workspace_id: 9, custom_field_values: {} };

beforeEach(() => {
  vi.spyOn(approvals, 'forItem').mockResolvedValue([]);
  vi.spyOn(itemSCMLinks, 'getConnectionStatus').mockResolvedValue({ has_repositories: false });
  vi.spyOn(userIntegrations, 'getAvailableProviders').mockResolvedValue([]);
  vi.spyOn(userIntegrations, 'getConnections').mockResolvedValue([]);
  vi.spyOn(itemIntegrationLinks, 'get').mockResolvedValue([]);
  vi.spyOn(zammadConnections, 'forWorkspace').mockResolvedValue([{ id: 'zammad-1', name: 'Zammad', ready: true }]);
  vi.spyOn(zammadTickets, 'forItem').mockResolvedValue([]);
  vi.spyOn(workspacesStore, 'loadPersonalWorkspace').mockResolvedValue(null);
  vi.spyOn(workspacesStore, 'subscribe').mockImplementation((run) => {
    run({ personalWorkspace: { id: 10 } });
    return () => {};
  });
  vi.spyOn(items, 'getPersonalTasks').mockResolvedValue([{ id: 17, title: 'Review invoice' }]);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function openSidebar() {
  return render(ItemDetailSidebar, { item, workspace: { id: 9 } });
}

it('keeps item-scoped panels loaded when a field save replaces the same item', async () => {
  const { rerender } = openSidebar();
  await screen.findByText('Review invoice');
  await rerender({ item: { ...item, custom_field_values: { 8: 10 } } });
  expect(items.getPersonalTasks).toHaveBeenCalledTimes(1);
  expect(zammadTickets.forItem).toHaveBeenCalledTimes(1);
  expect(screen.getByText('Review invoice')).toBeVisible();

  vi.mocked(items.getPersonalTasks).mockResolvedValue([{ id: 18, title: 'Check receipt' }]);
  await rerender({ item: { ...item, id: 43 } });
  expect(await screen.findByText('Check receipt')).toBeVisible();
  expect(zammadTickets.forItem).toHaveBeenLastCalledWith(43);
});

it('shows a ticket found by a live refresh', async () => {
  openSidebar();
  await screen.findByText('Review invoice');
  expect(screen.queryByTestId('zammad-ticket-card-88')).not.toBeInTheDocument();
  const refresh = Promise.withResolvers();
  vi.mocked(zammadTickets.forItem).mockReturnValueOnce(refresh.promise);
  await fireEvent(window, new CustomEvent('item-zammad-links-changed', { detail: { itemId: 42 } }));
  expect(zammadTickets.forItem).toHaveBeenCalledTimes(2);

  refresh.resolve([{ id: 88, ticket_title: 'New ticket', sync_state: 'linked' }]);
  expect(await screen.findByTestId('zammad-ticket-card-88')).toBeVisible();
});

it('defers approval timeline and personal task reads until expanded or present', async () => {
  localStorage.clear();
  localStorage.setItem('windshift-approvals-collapsed', 'true');
  render(ItemDetailSidebar, {
    item,
    workspace: { id: 9 },
    hasApprovalHistory: true,
    hasPersonalTasks: false,
    scmAvailable: false,
  });

  await Promise.resolve();
  expect(approvals.forItem).not.toHaveBeenCalled();
  expect(items.getPersonalTasks).not.toHaveBeenCalled();
  expect(itemSCMLinks.getConnectionStatus).not.toHaveBeenCalled();
  expect(zammadTickets.forItem).not.toHaveBeenCalled();

  const approvalButton = screen.getByTestId('approvals-sidebar').querySelector('button');
  await fireEvent.click(approvalButton);
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(1));

  await fireEvent.click(screen.getByTestId('personal-tasks-disclosure'));
  await vi.waitFor(() => expect(items.getPersonalTasks).toHaveBeenCalledTimes(1));
});

it('opens pending approvals immediately without waiting for a toggle', async () => {
  render(ItemDetailSidebar, {
    item,
    workspace: { id: 9 },
    pendingApproval: { id: 7, status: 'pending', you_can_decide: true },
    hasApprovalHistory: true,
  });
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(1));
});

it('skips Zammad item link reads when the workspace has no connection', async () => {
  zammadConnections.forWorkspace.mockResolvedValue([]);
  render(ItemDetailSidebar, { item, workspace: { id: 9 } });
  await vi.waitFor(() => expect(zammadConnections.forWorkspace).toHaveBeenCalled());
  await vi.waitFor(() => expect(screen.queryByText(t('zammad.tickets'))).not.toBeInTheDocument());
  expect(zammadTickets.forItem).not.toHaveBeenCalled();
});

it('skips integration link reads when the user has no linkable provider', async () => {
  userIntegrations.getAvailableProviders.mockResolvedValue([]);
  render(ItemDetailSidebar, { item, workspace: { id: 9 } });
  await vi.waitFor(() => expect(userIntegrations.getAvailableProviders).toHaveBeenCalled());
  await Promise.resolve();
  expect(userIntegrations.getConnections).not.toHaveBeenCalled();
  expect(itemIntegrationLinks.get).not.toHaveBeenCalled();
});

it('keeps existing Zammad ticket links visible when the connection is unavailable', async () => {
  zammadConnections.forWorkspace.mockResolvedValue([
    { id: 'zammad-1', name: 'Zammad', ready: false, reauthorization_required: true },
  ]);
  zammadTickets.forItem.mockResolvedValue([
    { id: 91, ticket_title: 'Still visible ticket', sync_state: 'linked' },
  ]);
  render(ItemDetailSidebar, { item, workspace: { id: 9 } });
  expect(await screen.findByTestId('zammad-ticket-card-91')).toBeVisible();
  expect(screen.getByText('Still visible ticket')).toBeVisible();
});

it('reloads an expanded approval timeline after a status transition', async () => {
  localStorage.clear();
  const { rerender } = render(ItemDetailSidebar, {
    item: { ...item, status_id: 1 },
    workspace: { id: 9 },
    hasApprovalHistory: true,
  });
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(1));
  await rerender({
    item: { ...item, status_id: 2 },
    workspace: { id: 9 },
    hasApprovalHistory: true,
  });
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(2));
});

it('keeps Zammad links visible when the workspace connection list is empty but links exist', async () => {
  zammadConnections.forWorkspace.mockResolvedValue([]);
  zammadTickets.forItem.mockResolvedValue([
    { id: 92, ticket_title: 'Disabled provider ticket', sync_state: 'linked' },
  ]);
  render(ItemDetailSidebar, { item, workspace: { id: 9 }, hasZammadLinks: true });
  expect(await screen.findByTestId('zammad-ticket-card-92')).toBeVisible();
  expect(screen.getByText('Disabled provider ticket')).toBeVisible();
});

it('refreshes an expanded approval timeline on a same-status item reconcile', async () => {
  localStorage.clear();
  const { rerender } = render(ItemDetailSidebar, {
    item: { ...item, status_id: 2 },
    workspace: { id: 9 },
    hasApprovalHistory: true,
  });
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(1));
  await rerender({
    item: { ...item, status_id: 2, title: 'Reconciled' },
    workspace: { id: 9 },
    hasApprovalHistory: true,
  });
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(2));
});


it('keeps completed approval history reachable when summary presence is unavailable', async () => {
  localStorage.clear();
  approvals.forItem.mockResolvedValue([
    {
      id: 7,
      status: 'approved',
      triggered_by_user_id: 99,
      created_at: '2026-07-17T17:07:00Z',
      step_instances: [],
      decisions: [],
    },
  ]);
  render(ItemDetailSidebar, {
    item,
    workspace: { id: 9 },
    hasApprovalHistory: null,
  });
  expect(await screen.findByTestId('approval-request-7')).toBeVisible();
});

it('loads SCM links when summary presence is unavailable', async () => {
  itemSCMLinks.getConnectionStatus.mockResolvedValue({
    has_repositories: true,
    connected: true,
    provider_name: 'GitHub',
  });
  vi.spyOn(itemSCMLinks, 'get').mockResolvedValue([
    {
      id: 1,
      link_type: 'pull_request',
      external_id: '12',
      title: 'Linked pull request',
      state: 'open',
      repository_name: 'org/repo',
      external_url: 'https://example.test/pr/12',
    },
  ]);
  render(ItemDetailSidebar, {
    item,
    workspace: { id: 9 },
    scmAvailable: null,
  });
  expect(itemSCMLinks.getConnectionStatus).toHaveBeenCalled();
  expect(await screen.findByText('Linked pull request')).toBeVisible();
});

it('keeps an unsent approval comment across a same-item reconcile', async () => {
  localStorage.clear();
  vi.spyOn(authStore, 'currentUser', 'get').mockReturnValue({ id: 42 });
  approvals.forItem.mockResolvedValue([
    {
      id: 7,
      status: 'pending',
      triggered_by_user_id: 99,
      created_at: '2026-07-17T17:07:00Z',
      step_instances: [
        {
          id: 8,
          display_order: 0,
          status: 'pending',
          started_at: '2026-07-17T17:07:00Z',
          approvers: [{ user_id: 42, is_active: true }],
        },
      ],
      decisions: [],
    },
  ]);
  const { rerender } = render(ItemDetailSidebar, {
    item: { ...item, status_id: 2 },
    workspace: { id: 9 },
    hasApprovalHistory: true,
  });
  const comment = await screen.findByTestId('approval-decision-comment');
  await fireEvent.input(comment, { target: { value: 'Keep this draft' } });
  await rerender({
    item: { ...item, status_id: 2, title: 'Reconciled' },
    workspace: { id: 9 },
    hasApprovalHistory: true,
  });
  await vi.waitFor(() => expect(approvals.forItem).toHaveBeenCalledTimes(2));
  expect(await screen.findByTestId('approval-decision-comment')).toHaveValue('Keep this draft');
});


it('refreshes unknown-presence approvals on a same-item reconcile', async () => {
  localStorage.clear();
  approvals.forItem.mockResolvedValue([
    {
      id: 7,
      status: 'approved',
      triggered_by_user_id: 99,
      created_at: '2026-07-17T17:07:00Z',
      step_instances: [],
      decisions: [],
    },
  ]);
  const { rerender } = render(ItemDetailSidebar, {
    item: { ...item, status_id: 2 },
    workspace: { id: 9 },
    hasApprovalHistory: null,
  });
  expect(await screen.findByTestId('approval-request-7')).toBeVisible();
  await rerender({
    item: { ...item, status_id: 2, title: 'Reconciled' },
    workspace: { id: 9 },
    hasApprovalHistory: null,
  });
  await vi.waitFor(() => expect(approvals.forItem.mock.calls.length).toBeGreaterThanOrEqual(2));
});
