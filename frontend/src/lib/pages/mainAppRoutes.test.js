import { describe, expect, test } from 'vitest';

import { getMainAppRouteProps, isMainAppFooterView, isPersonalTaskWorkspace, MAIN_APP_COMPONENT_LOADERS, MAIN_APP_FOOTER_VIEWS, MAIN_APP_TEST_VIEWS, resolveEffectiveMainAppView, resolveMainAppRoute } from './mainAppRoutes.js';

describe('test-management page routes', () => {
  test('every recognized test view resolves to a loadable page', () => {
    for (const view of MAIN_APP_TEST_VIEWS) {
      const route = resolveMainAppRoute(view);

      expect(route.config, `${view} has no route configuration`).toBeTruthy();
      expect(MAIN_APP_COMPONENT_LOADERS[route.key], `${view} has no component loader`).toBeTypeOf(
        'function'
      );
    }
  });

  test('test-case detail receives its workspace, case, and report origin', () => {
    const props = getMainAppRouteProps('test-case-detail', {
      params: { id: '12', testId: '34' },
      query: { from: 'reports' },
    });

    expect(props).toEqual({ workspaceId: '12', testCaseId: '34', from: 'reports' });
  });
});

describe('app footer views', () => {
  test('every footer view resolves to a loadable route', () => {
    for (const view of MAIN_APP_FOOTER_VIEWS) {
      const route = resolveMainAppRoute(view);

      expect(route.config, `${view} has no route configuration`).toBeTruthy();
      expect(MAIN_APP_COMPONENT_LOADERS[route.key], `${view} has no component loader`).toBeTypeOf(
        'function'
      );
    }
  });

  test('resolves settings tabs through their base route', () => {
    expect(isMainAppFooterView('workspace-settings-members')).toBe(true);
  });

  test('excludes viewport-filling surfaces', () => {
    expect(isMainAppFooterView('workspace-board')).toBe(false);
    expect(isMainAppFooterView('workflow-designer')).toBe(false);
  });

  test('excludes two-panel pages whose sidebar fills the viewport', () => {
    // These render an `h-full` navigation pane next to an internally-scrolled
    // list, so they must not sit in the auto-height footer wrapper.
    expect(isMainAppFooterView('organizations')).toBe(false);
    expect(isMainAppFooterView('configuration-set-detail')).toBe(false);
    expect(isMainAppFooterView('api-docs')).toBe(false);
  });
});

describe('personal task surface', () => {
  test('matches a personal workspace id across number and string forms', () => {
    expect(isPersonalTaskWorkspace(7, 7)).toBe(true);
    expect(isPersonalTaskWorkspace('7', 7)).toBe(true);
    expect(isPersonalTaskWorkspace(7, '7')).toBe(true);
  });

  test('rejects regular workspaces and unknown ids', () => {
    expect(isPersonalTaskWorkspace(3, 7)).toBe(false);
    expect(isPersonalTaskWorkspace(null, 7)).toBe(false);
    expect(isPersonalTaskWorkspace(7, null)).toBe(false);
  });

  test('routes a personal-workspace item route to the task surface', () => {
    const route = { view: 'item-detail', path: '/workspaces/7/items/42', params: { id: '7' } };

    expect(resolveEffectiveMainAppView(route, 7)).toBe('personal-task-detail');
  });

  test('keeps a regular item route on the work-item surface', () => {
    const route = { view: 'item-detail', path: '/workspaces/3/items/42', params: { id: '3' } };

    expect(resolveEffectiveMainAppView(route, 7)).toBe('item-detail');
  });
});

describe('top-level page route splitting', () => {
  test.each([
    'workspaces',
    'workspace-settings-general',
    'collections-list',
    'collections-edit',
    'channels',
    'hub',
    'organizations',
    'teams-list',
    'team-detail',
    'notifications',
    'approvals-inbox',
    'search',
    'profile',
    'security',
    'about',
    'api-docs',
    'cli-authorize',
    'oauth-authorize',
    '404',
  ])('%s resolves through a route-level loader', (view) => {
    const route = resolveMainAppRoute(view);

    expect(route.config).toBeTruthy();
    expect(MAIN_APP_COMPONENT_LOADERS[route.key]).toBeTypeOf('function');
  });
});
