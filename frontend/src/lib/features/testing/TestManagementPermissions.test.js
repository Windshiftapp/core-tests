import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { tests } from '../../api/tests/index.js';
import { navigate } from '../../router.js';
import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
import TestReports from './TestReports.svelte';
import TestRunDetail from './TestRunDetail.svelte';
import TestRuns from './TestRuns.svelte';
import TestSets from './TestSets.svelte';
import TestTemplateDetail from './TestTemplateDetail.svelte';
import TestTemplates from './TestTemplates.svelte';

vi.mock('../../router.js', async () => {
  const { readable } = await import('svelte/store');
  return {
    currentRoute: readable({
      params: { id: '7', templateId: '3', runId: '8' },
      query: { subtab: 'coverage' },
    }),
    navigate: vi.fn(),
  };
});
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key, i18n: { locale: 'en' } }));
vi.mock('../../api/users.js', () => ({ getAssignableUsers: async () => [] }));
vi.mock('../../api/collections.js', () => ({ collections: { getAll: async () => [] } }));
vi.mock('../../api/configuration.js', () => ({ itemTypes: { getAll: async () => [] } }));
vi.mock('../../stores/viewSettings.svelte.js', () => ({
  viewSettingsStore: { requirementsEnabled: () => false, load: async () => {} },
}));
vi.mock('../../api/planning.js', () => ({
  milestones: { getAll: async () => [] },
  milestoneCategories: { getAll: async () => [] },
}));
vi.mock('../../api/tests/index.js', () => {
  const plan = { id: 1, name: 'Smoke plan', test_case_count: 1 };
  const template = {
    id: 3,
    name: 'Smoke template',
    plan_id: 1,
    created_at: '2026-01-01T00:00:00Z',
  };
  const run = { id: 8, name: 'Active run', plan_id: 1, started_at: '2026-01-02T00:00:00Z' };
  return {
    tests: {
      reports: { getSummary: async () => ({}) },
      coverage: {
        getConfig: async () => null,
        getSummary: async () => ({}),
        getRequirements: async () => [],
      },
      testPlans: {
        getAll: async () => [plan],
        get: async () => plan,
        getTestCases: async () => [{ id: 2, title: 'Check login' }],
      },
      testRuns: { getAll: async () => [run], create: vi.fn().mockResolvedValue({ id: 9 }) },
      testRunTemplates: {
        getAll: async () => [template],
        get: async () => template,
        getExecutions: vi.fn().mockResolvedValue([run]),
        execute: vi.fn().mockResolvedValue({ id: 9 }),
      },
    },
  };
});
vi.mock('./testRunDetailData.js', () => ({
  loadTestRunDetail: async () => ({
    run: { id: 8, name: 'Active run', started_at: '2026-01-02T00:00:00Z' },
    bddExampleResults: [],
    bddSnapshots: {},
  }),
}));

const originalPermissions = workspacePermissions.permissions;

function grant(...permissions) {
  workspacePermissions.permissions = new Map([
    [7, new Set(['test.view', ...permissions])],
    [12, new Set(['test.view', 'test.execute', 'test.manage'])],
  ]);
}

afterEach(() => {
  cleanup();
  workspacePermissions.permissions = originalPermissions;
  vi.clearAllMocks();
});

const tiers = [
  { name: 'view only', permissions: [], manage: false, execute: false },
  { name: 'execute only', permissions: ['test.execute'], manage: false, execute: true },
  { name: 'manage only', permissions: ['test.manage'], manage: true, execute: false },
  { name: 'both', permissions: ['test.execute', 'test.manage'], manage: true, execute: true },
];

test.each(tiers)('template list actions: $name', async ({ permissions, manage, execute }) => {
  grant(...permissions);
  render(TestTemplates, { workspaceId: 7 });
  await screen.findByText('Smoke template');
  expect(!!screen.queryByText('testing.createTemplate')).toBe(manage);
  await fireEvent.click(screen.getByRole('button', { name: 'components.dataTable.rowActions' }));
  expect(await screen.findByText('testing.viewDetails')).toBeVisible();
  expect(!!screen.queryByText('testing.execute')).toBe(execute);
  expect(!!screen.queryByText('common.delete')).toBe(manage);
  await fireEvent.click(screen.getByText('testing.viewDetails'));
  expect(navigate).toHaveBeenCalledWith('/workspaces/7/tests/templates/3');
});

test('the template creation shortcut requires management rights', async () => {
  grant('test.execute');
  render(TestTemplates, { workspaceId: 7 });
  await screen.findByText('Smoke template');
  await fireEvent.keyDown(document.body, { key: 'a' });
  expect(document.getElementById('template-name')).toBeNull();
  grant('test.manage');
  await screen.findByText('testing.createTemplate');
  await fireEvent.keyDown(document.body, { key: 'a' });
  expect(document.getElementById('template-name')).toBeVisible();
});

test.each(tiers)('template history: $name', async ({ permissions, manage, execute }) => {
  grant(...permissions);
  render(TestTemplateDetail);
  await screen.findByText('Active run');
  expect(!!screen.queryByText('common.edit')).toBe(manage);
  expect(!!screen.queryByText('common.delete')).toBe(manage);
  expect(!!screen.queryByText('testing.executeTemplate')).toBe(execute);
  expect(!!screen.queryByText('testing.newExecution')).toBe(execute);
  expect(!!screen.queryByText('common.continue')).toBe(execute);
  await fireEvent.click(screen.getByText('testing.progress'));
  expect(navigate).toHaveBeenCalledWith('/workspaces/7/tests/runs/8');
});

test('empty template history only invites executors to start a run', async () => {
  grant();
  tests.testRunTemplates.getExecutions.mockResolvedValueOnce([]);
  render(TestTemplateDetail);
  await screen.findByText('testing.noExecutionsYet');
  expect(screen.queryByText('testing.clickExecuteTemplate')).toBeNull();
  expect(screen.queryAllByText('testing.executeTemplate')).toHaveLength(0);
  grant('test.execute');
  await fireEvent.click(await screen.findByText('testing.newExecution'));
  expect(tests.testRunTemplates.execute).toHaveBeenCalledWith('7', '3');
  expect(navigate).toHaveBeenCalledWith('/workspaces/7/tests/runs/9/execute');
});

test.each(tiers)('run menu actions: $name', async ({ permissions, manage, execute }) => {
  grant(...permissions);
  render(TestRuns, { workspaceId: 7 });
  await fireEvent.click(await screen.findByTestId('test-run-actions-8'));
  expect(await screen.findByTestId('test-run-view-8')).toBeVisible();
  expect(!!screen.queryByTestId('test-run-continue-8')).toBe(execute);
  expect(!!screen.queryByText('common.delete')).toBe(manage);
});

test('a read-only run without results does not offer execution', async () => {
  grant();
  render(TestRunDetail);
  await screen.findByText('testing.noResultsYet');
  expect(screen.queryByText('testing.executeToSeeResults')).toBeNull();
  expect(screen.queryByText('testing.startExecution')).toBeNull();
});

test('coverage configuration requires management rights in the header and empty state', async () => {
  grant('test.execute');
  render(TestReports, { workspaceId: 7 });
  await screen.findByText('testing.noRequirementTypesConfigured');
  expect(screen.queryByTestId('coverage-configure')).toBeNull();
  expect(screen.queryByText('testing.configureRequirements')).toBeNull();
  grant('test.manage');
  await screen.findByText('testing.configureRequirements');
  await fireEvent.click(screen.getByTestId('coverage-configure'));
  expect(screen.getByTestId('coverage-save')).toBeVisible();
});

test('executors can open plan cases and start runs without editing the plan', async () => {
  grant('test.execute');
  render(TestSets, { workspaceId: 7 });
  await fireEvent.click(await screen.findByTestId('test-set-actions-1'));
  expect(screen.queryByText('common.edit')).toBeNull();
  expect(screen.queryByText('common.delete')).toBeNull();
  await fireEvent.click(screen.getByTestId('test-set-manage-1'));
  await screen.findByTestId('test-set-case-2');
  expect(screen.queryByTitle('testing.removeTestCase')).toBeNull();
  await fireEvent.click(screen.getByTestId('test-set-start-run'));
  expect(tests.testRuns.create).toHaveBeenCalledWith(7, expect.objectContaining({ plan_id: 1 }));
});

test('the plan dialog shortcut follows the same permission as Start Run', async () => {
  grant();
  render(TestSets, { workspaceId: 7, testSetId: 1 });
  const row = await screen.findByTestId('test-set-case-2');
  expect(screen.queryByTestId('test-set-start-run')).toBeNull();
  await fireEvent.keyDown(row, { key: 'Enter', ctrlKey: true });
  expect(tests.testRuns.create).not.toHaveBeenCalled();
  grant('test.execute');
  await screen.findByTestId('test-set-start-run');
  await fireEvent.keyDown(row, { key: 'Enter', ctrlKey: true });
  expect(tests.testRuns.create).toHaveBeenCalledWith(7, expect.objectContaining({ plan_id: 1 }));
});
