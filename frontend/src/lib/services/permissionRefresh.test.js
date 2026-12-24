import { setImmediate } from 'node:timers/promises';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { shellBootstrap } from '../api/admin.js';
import { permissions } from '../api/permissions.js';
import { authStore } from '../stores/auth.svelte.js';
import { loadPermissionProfile } from '../stores/permissionProfile.js';
import { permissionStore } from '../stores/permissions.svelte.js';
import { workspacePermissions } from '../stores/workspacePermissions.svelte.js';
import { watchPermissionRefresh } from './authenticatedShellUI.js';

const granted = {
  global_permissions: ['customers.manage'],
  workspace_permissions: { 42: ['item.create'] },
};
const denied = { global_permissions: [], workspace_permissions: {} };
const interval = 30 * 60_000;
let stop;

function resume() {
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
  document.dispatchEvent(new Event('visibilitychange'));
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  document.dispatchEvent(new Event('visibilitychange'));
}

beforeEach(async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  authStore.setAuthData({ id: 7 }, { id: 'member' });
  permissionStore.clear();
  workspacePermissions.clear();
  vi.spyOn(permissions, 'getUserPermissions')
    .mockResolvedValueOnce(denied)
    .mockResolvedValue(granted);
  vi.spyOn(shellBootstrap, 'get').mockResolvedValue({ manages_channels: true });
  await Promise.all([
    permissionStore.loadUserPermissions(7),
    workspacePermissions.loadPermissions(7),
  ]);
  stop = watchPermissionRefresh(7);
});

afterEach(() => {
  stop?.();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

test('only a stale resume refreshes grants, with one profile read for both stores', async () => {
  resume();
  vi.setSystemTime(Date.now() + interval);
  document.dispatchEvent(new Event('visibilitychange'));
  expect(permissions.getUserPermissions).toHaveBeenCalledTimes(1);
  expect(shellBootstrap.get).not.toHaveBeenCalled();
  expect(workspacePermissions.canCreate(42)).toBe(false);
  expect(permissionStore.hasPermissionKey('customers.manage')).toBe(false);
  expect(permissionStore.canManageChannels).toBe(false);

  resume();
  resume();
  await vi.waitFor(() => {
    expect(workspacePermissions.canCreate(42)).toBe(true);
    expect(permissionStore.hasPermissionKey('customers.manage')).toBe(true);
    expect(permissionStore.canManageChannels).toBe(true);
  });
  await expect(loadPermissionProfile(7)).resolves.toEqual(granted);
  resume();
  expect(permissions.getUserPermissions).toHaveBeenCalledTimes(2);
  expect(shellBootstrap.get).toHaveBeenCalledTimes(1);

  permissions.getUserPermissions.mockResolvedValue(denied);
  shellBootstrap.get.mockResolvedValue({ manages_channels: false });
  vi.setSystemTime(Date.now() + interval);
  resume();
  await vi.waitFor(() => {
    expect(workspacePermissions.canCreate(42)).toBe(false);
    expect(permissionStore.hasPermissionKey('customers.manage')).toBe(false);
    expect(permissionStore.canManageChannels).toBe(false);
  });
});

test('a failed refresh preserves the previous grants and respects the cooldown', async () => {
  vi.setSystemTime(Date.now() + interval);
  resume();
  await vi.waitFor(() => expect(workspacePermissions.canCreate(42)).toBe(true));
  permissions.getUserPermissions.mockRejectedValueOnce(new Error('offline'));
  shellBootstrap.get.mockRejectedValueOnce(new Error('offline'));
  vi.setSystemTime(Date.now() + interval);
  resume();
  await setImmediate();
  resume();
  await expect(loadPermissionProfile(7)).resolves.toEqual(granted);
  expect(workspacePermissions.canCreate(42)).toBe(true);
  expect(permissionStore.hasPermissionKey('customers.manage')).toBe(true);
  expect(permissionStore.canManageChannels).toBe(true);
  expect(permissions.getUserPermissions).toHaveBeenCalledTimes(3);
  expect(shellBootstrap.get).toHaveBeenCalledTimes(2);
});

test('an ended session cannot publish a late grant or start another refresh', async () => {
  vi.setSystemTime(Date.now() + interval);
  resume();
  stop();
  authStore.setAuthData({ id: 8 }, { id: 'next' });
  vi.setSystemTime(Date.now() + interval);
  resume();
  await setImmediate();
  expect(permissions.getUserPermissions).toHaveBeenCalledTimes(2);
  expect(workspacePermissions.canCreate(42)).toBe(false);
  expect(permissionStore.hasPermissionKey('customers.manage')).toBe(false);
  expect(permissionStore.canManageChannels).toBe(false);
});
