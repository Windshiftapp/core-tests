import { describe, expect, it, vi } from 'vitest';
import {
  canCreateMobileRequirements,
  canCreateMobileWorkItem,
  canOpenMobileRequirements,
  mobileCreateFabVisible,
  mobileRequirementWorkspaces,
} from './mobilePermissions.js';

const viewSettings = {
  requirementsEnabled: (id) => id !== 3,
};
const permissions = (keysByWorkspace) => ({
  isSystemAdmin: false,
  hasPermission: (id, key) => keysByWorkspace[id]?.has(key) ?? false,
  canCreate: (id) => keysByWorkspace[id]?.has('item.create') ?? false,
});

describe('mobile permission checks', () => {
  it('includes only enabled requirement workspaces with page.view', () => {
    const workspaces = [{ id: 1 }, { id: 2 }, { id: 3 }];
    const perms = permissions({
      1: new Set(['page.view']),
      2: new Set(['item.view']),
      3: new Set(['page.view']),
    });

    expect(mobileRequirementWorkspaces(workspaces, viewSettings, perms)).toEqual([{ id: 1 }]);
    expect(canOpenMobileRequirements('mobile-requirements', null, workspaces, viewSettings, perms)).toBe(true);
    expect(canOpenMobileRequirements('mobile-requirement-detail', 2, workspaces, viewSettings, perms)).toBe(false);
    expect(canOpenMobileRequirements('mobile-requirement-detail', 1, workspaces, viewSettings, perms)).toBe(true);
  });

  it('includes requirement workspaces where page.admin grants view', () => {
    const workspaces = [{ id: 1 }];
    const perms = permissions({ 1: new Set(['page.admin']) });

    expect(mobileRequirementWorkspaces(workspaces, viewSettings, perms)).toEqual([{ id: 1 }]);
    expect(canOpenMobileRequirements('mobile-requirement-detail', 1, workspaces, viewSettings, perms)).toBe(true);
  });

  it('denies the requirements route when no enabled workspace grants page.view', () => {
    const workspaces = [{ id: 2 }, { id: 3 }];
    const perms = permissions({
      2: new Set(['item.view']),
      3: new Set(['page.view', 'item.create']),
    });

    expect(canOpenMobileRequirements('mobile-requirements', null, workspaces, viewSettings, perms)).toBe(false);
  });

  it('allows the requirement create route with page.create even without page.view', () => {
    const workspaces = [{ id: 1 }];
    const perms = permissions({ 1: new Set(['page.create']) });

    expect(canCreateMobileRequirements(workspaces, viewSettings, perms)).toBe(true);
    expect(canOpenMobileRequirements('mobile-requirement-create', null, workspaces, viewSettings, perms)).toBe(true);
  });

  it('shows the create FAB on regular tabs only when some regular workspace grants item.create', () => {
    const workspaces = [{ id: 1 }, { id: 2 }];
    const readOnly = permissions({ 1: new Set(['item.view']) });
    const editable = permissions({ 1: new Set(['item.view', 'item.create']) });

    expect(canCreateMobileWorkItem(workspaces, readOnly)).toBe(false);
    expect(mobileCreateFabVisible('mobile-my-work', true, workspaces, readOnly)).toBe(false);
    expect(mobileCreateFabVisible('mobile-timer', true, workspaces, readOnly)).toBe(false);
    expect(mobileCreateFabVisible('mobile-personal', true, workspaces, readOnly)).toBe(true);
    expect(mobileCreateFabVisible('mobile-my-work', true, workspaces, editable)).toBe(true);
  });

  it('checks the full permission profile and excludes the personal workspace', () => {
    const canCreateAnywhere = vi.fn(() => true);
    const perms = {
      isSystemAdmin: false,
      hasPermission: () => false,
      canCreate: () => false,
      canCreateAnywhere,
    };

    expect(canCreateMobileWorkItem([], perms, 3)).toBe(true);
    expect(canCreateAnywhere).toHaveBeenCalledWith({
      workspaces: [],
      excludeWorkspaceIds: [3],
    });
  });
});
