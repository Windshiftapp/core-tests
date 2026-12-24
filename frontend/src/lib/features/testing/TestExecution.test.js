import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { tests } from '../../api/tests/index.js';
import { surfaceError } from '../../stores/toasts.svelte.js';
import TestExecution from './TestExecution.svelte';

vi.mock('../../api/tests/index.js', () => ({ tests: { testRuns: { updateStepResult: vi.fn() } } }));
vi.mock('../../api/items.js', () => ({ items: { getAll: async () => ({ data: [] }) } }));
vi.mock('../../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { canExecuteTests: () => true, canCreate: () => true },
}));
vi.mock('../../stores/toasts.svelte.js', () => ({ surfaceError: vi.fn(), errorToast: vi.fn() }));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: key => key, i18n: { locale: 'en' } }));
vi.mock('../../router.js', async () => {
  const { readable } = await import('svelte/store');
  return { currentRoute: readable({ params: { id: 7, runId: 8 } }), navigate: vi.fn() };
});
vi.mock('./testRunDetailData.js', () => ({
  loadTestRunDetail: async () => ({
    run: { id: 8, name: 'Run' }, bddSnapshots: {}, bddExampleResults: [], stepResults: [], results: [],
    testCases: [{ id: 1, title: 'Case', test_steps: [1, 2, 3].map(id => ({ id, step_number: id })) }],
  }),
}));
vi.mock('../../editors/LazyMilkdownEditor.svelte', () => ({ default: () => {} }));
vi.mock('../../dialogs/CreateModal.svelte', () => ({ default: () => {} }));
vi.mock('../../pickers/ItemPicker.svelte', () => ({ default: () => {} }));

beforeEach(async () => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  render(TestExecution);
  await vi.advanceTimersByTimeAsync(100);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

it('stays on the unrecorded step after a failed pass', async () => {
  tests.testRuns.updateStepResult.mockRejectedValueOnce(new Error('offline'));
  const pass = screen.getByTestId('test-execution-status-passed');
  await fireEvent.click(pass);
  await vi.advanceTimersByTimeAsync(500);
  expect(surfaceError).toHaveBeenCalled();
  expect(screen.getByTestId('test-execution')).toHaveAttribute('data-current-step-id', '1');
  expect(pass).toHaveAttribute('aria-pressed', 'false');
});

it('does not skip another step after manual navigation during a save', async () => {
  const save = Promise.withResolvers();
  tests.testRuns.updateStepResult.mockReturnValueOnce(save.promise);
  await fireEvent.click(screen.getByTestId('test-execution-status-skipped'));
  expect(screen.getByTestId('test-execution-status-passed')).toBeDisabled();
  await fireEvent.click(screen.getByTestId('test-execution-step-2'));
  save.resolve();
  await vi.advanceTimersByTimeAsync(500);
  expect(screen.getByTestId('test-execution')).toHaveAttribute('data-current-step-id', '2');
});
