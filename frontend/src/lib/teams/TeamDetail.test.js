import { render, screen, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';
import { beforeEach, describe, expect, test, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  getTeamsForUser: vi.fn(),
}));

vi.mock('../api/teams.js', () => ({
  teams: { get: mocks.get, getTeamsForUser: mocks.getTeamsForUser },
}));

vi.mock('../api/sla.js', () => ({ sla: {} }));

vi.mock('../router.js', () => ({ navigate: vi.fn() }));

vi.mock('../stores/auth.svelte.js', () => ({
  authStore: writable({ currentUser: { id: 7 } }),
}));

vi.mock('../stores/permissions.svelte.js', () => ({
  permissionStore: writable({ userPermissionKeys: new Set() }),
  isSystemAdmin: writable(false),
}));

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

vi.mock('./OverviewTab.svelte', () => ({ default: function OverviewTab() {} }));
vi.mock('./MembersTab.svelte', () => ({ default: function MembersTab() {} }));
vi.mock('./GroupsTab.svelte', () => ({ default: function GroupsTab() {} }));
vi.mock('./OnCallTab.svelte', () => ({ default: function OnCallTab() {} }));
vi.mock('./ServiceHoursTab.svelte', () => ({ default: function ServiceHoursTab() {} }));

const { isSystemAdmin } = await import('../stores/permissions.svelte.js');
const { default: TeamDetail } = await import('./TeamDetail.svelte');

const team = { id: 4, name: 'Sales', description: '', direct_member_count: 2, group_count: 0 };

beforeEach(() => {
  vi.clearAllMocks();
  isSystemAdmin.set(false);
  mocks.get.mockResolvedValue(team);
  mocks.getTeamsForUser.mockResolvedValue([{ id: 4, role: 'member' }]);
});

describe('TeamDetail service-hours tab visibility', () => {
  test('shows the tab for a direct team admin', async () => {
    mocks.getTeamsForUser.mockResolvedValue([{ id: 4, role: 'admin' }]);

    render(TeamDetail, { teamId: '4' });

    await waitFor(() => expect(screen.getByTestId('team-tab-service-hours')).toBeTruthy());
  });

  test('hides the tab for a regular member', async () => {
    render(TeamDetail, { teamId: '4' });

    await waitFor(() => expect(screen.getByTestId('team-tab-overview')).toBeTruthy());
    expect(screen.queryByTestId('team-tab-service-hours')).toBeNull();
  });

  test('shows the tab for a global team manager', async () => {
    isSystemAdmin.set(true);

    render(TeamDetail, { teamId: '4' });

    await waitFor(() => expect(screen.getByTestId('team-tab-service-hours')).toBeTruthy());
  });
});
