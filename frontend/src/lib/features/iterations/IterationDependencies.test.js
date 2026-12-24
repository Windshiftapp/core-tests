import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

vi.mock('../../api/ai.js', () => ({
  ai: {
    analyzeDependencies: vi.fn(),
    acceptDependencies: vi.fn(),
  },
  llmProviders: {
    getEnabled: vi.fn().mockResolvedValue([]),
  },
}));

vi.mock('../../api/planning.js', () => ({
  iterations: {
    get: vi.fn().mockResolvedValue({ id: 1, name: 'Sprint 1' }),
    getAll: vi.fn().mockResolvedValue([]),
  },
}));

vi.mock('../../router.js', () => ({ navigate: vi.fn() }));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../stores/toasts.svelte.js', () => ({
  successToast: vi.fn(),
  errorToast: vi.fn(),
}));
vi.mock('../../stores/auth.svelte.js', () => ({
  authStore: { currentUser: { id: 7, is_system_admin: false } },
}));

import { ai } from '../../api/ai.js';
import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
import IterationDependencies from './IterationDependencies.svelte';

const SUGGESTION = {
  source_item_id: 11,
  source_item_key: 'TE-11',
  source_item_title: 'Source item',
  source_workspace_id: 20,
  target_item_id: 12,
  target_item_key: 'TE-12',
  target_item_title: 'Target item',
  target_workspace_id: 21,
  relationship: 'depends_on',
  link_type_id: 3,
};

function setPermissions({ sourceEdit = false, targetView = true } = {}) {
  workspacePermissions.permissions = new Map([
    [20, new Set(sourceEdit ? ['item.view', 'item.edit'] : ['item.view'])],
    [21, new Set(targetView ? ['item.view'] : [])],
  ]);
}

beforeEach(() => {
  workspacePermissions.clear();
  setPermissions();
  ai.analyzeDependencies.mockReset().mockResolvedValue({
    items_analyzed: 2,
    workspaces_included: ['Example'],
    suggestions: [SUGGESTION],
  });
  ai.acceptDependencies.mockReset();
});

afterEach(() => {
  cleanup();
  workspacePermissions.clear();
});

it('offers no acceptance controls when the user cannot edit source workspaces', async () => {
  render(IterationDependencies, { iterationId: 1 });
  await fireEvent.click(screen.getByRole('button', { name: 'Analyze Dependencies' }));

  const suggestion = await screen.findByTestId('dependency-suggestion-0');
  expect(suggestion).toBeDisabled();
  expect(screen.queryByRole('button', { name: /Accept Selected/ })).not.toBeInTheDocument();
  expect(screen.getByTestId('dependency-accept-unavailable')).toBeVisible();
});

it('reports permission skips instead of labeling them duplicates', async () => {
  setPermissions({ sourceEdit: true });
  ai.acceptDependencies.mockResolvedValue({
    created: 0,
    skipped: 1,
    unavailable: 1,
    duplicate: 0,
    failed: 0,
  });

  render(IterationDependencies, { iterationId: 1 });
  await fireEvent.click(screen.getByRole('button', { name: 'Analyze Dependencies' }));
  await screen.findByTestId('dependency-suggestion-0');
  await fireEvent.click(screen.getByRole('button', { name: 'Accept Selected (1)' }));

  await waitFor(() => expect(ai.acceptDependencies).toHaveBeenCalledTimes(1));
  expect(await screen.findByText(/1 not permitted or unavailable/)).toBeVisible();
  expect(screen.queryByText(/already existed/)).not.toBeInTheDocument();
});

it('keeps explicit deselection across an unchanged permission refresh', async () => {
  setPermissions({ sourceEdit: true });
  ai.analyzeDependencies.mockResolvedValue({
    items_analyzed: 3,
    workspaces_included: ['Example'],
    suggestions: [
      SUGGESTION,
      { ...SUGGESTION, target_item_id: 13, target_item_key: 'TE-13', target_item_title: 'Other' },
    ],
  });
  ai.acceptDependencies.mockResolvedValue({
    created: 1,
    skipped: 0,
    unavailable: 0,
    duplicate: 0,
    failed: 0,
  });

  render(IterationDependencies, { iterationId: 1 });
  await fireEvent.click(screen.getByRole('button', { name: 'Analyze Dependencies' }));
  await screen.findByTestId('dependency-suggestion-0');
  await fireEvent.click(screen.getByTestId('dependency-suggestion-1'));
  expect(screen.getByRole('button', { name: 'Accept Selected (1)' })).toBeInTheDocument();

  setPermissions({ sourceEdit: true });
  await tick();
  await fireEvent.click(screen.getByRole('button', { name: 'Accept Selected (1)' }));

  await waitFor(() => expect(ai.acceptDependencies).toHaveBeenCalledTimes(1));
  expect(ai.acceptDependencies.mock.calls[0][1]).toEqual([
    { source_item_id: 11, target_item_id: 12, link_type_id: 3 },
  ]);
});

it('drops revoked suggestions from the selection and submission', async () => {
  workspacePermissions.permissions = new Map([
    [20, new Set(['item.view', 'item.edit'])],
    [21, new Set(['item.view'])],
    [22, new Set(['item.view', 'item.edit'])],
  ]);
  ai.analyzeDependencies.mockResolvedValue({
    items_analyzed: 3,
    workspaces_included: ['Example'],
    suggestions: [
      SUGGESTION,
      {
        ...SUGGESTION,
        source_item_id: 14,
        source_item_key: 'TE-14',
        source_item_title: 'Other source',
        source_workspace_id: 22,
        target_item_id: 13,
        target_item_key: 'TE-13',
        target_item_title: 'Other target',
      },
    ],
  });
  ai.acceptDependencies.mockResolvedValue({
    created: 1,
    skipped: 0,
    unavailable: 0,
    duplicate: 0,
    failed: 0,
  });

  render(IterationDependencies, { iterationId: 1 });
  await fireEvent.click(screen.getByRole('button', { name: 'Analyze Dependencies' }));
  await screen.findByTestId('dependency-suggestion-0');
  expect(screen.getByRole('button', { name: 'Accept Selected (2)' })).toBeInTheDocument();

  workspacePermissions.permissions = new Map([
    [20, new Set(['item.view', 'item.edit'])],
    [21, new Set(['item.view'])],
    [22, new Set(['item.view'])],
  ]);
  await tick();
  expect(screen.getByRole('button', { name: 'Accept Selected (1)' })).toBeInTheDocument();
  expect(screen.getByText('(1 of 1 selected)')).toBeInTheDocument();
  await fireEvent.click(screen.getByRole('button', { name: 'Accept Selected (1)' }));

  await waitFor(() => expect(ai.acceptDependencies).toHaveBeenCalledTimes(1));
  expect(ai.acceptDependencies.mock.calls[0][1]).toEqual([
    { source_item_id: 11, target_item_id: 12, link_type_id: 3 },
  ]);
});
