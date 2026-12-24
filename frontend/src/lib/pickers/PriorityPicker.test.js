import { render, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { workspaces } from '../api/workspaces.js';

vi.mock('../api/workspaces.js', () => ({
  workspaces: {
    // WI-1351 / layered-fallback audit: the picker resolves priorities through
    // the workspace-priorities API for the target workspace id.
    getPriorities: vi.fn(),
  },
}));

vi.mock('../api/configuration.js', () => ({
  configurationSets: { get: vi.fn() },
  priorities: { getAll: vi.fn() },
}));

vi.mock('../stores/i18n.svelte.js', () => ({
  i18n: { locale: 'en', getLocale: () => 'en' },
  t: (key) => key,
}));

const { default: PriorityPicker } = await import('./PriorityPicker.svelte');

describe('PriorityPicker', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('loads priorities from the target workspace, not the active one', async () => {
    workspaces.getPriorities.mockResolvedValue([
      { id: 1, name: 'Critical', sort_order: 1 },
      { id: 3, name: 'Medium', sort_order: 2 },
    ]);

    render(PriorityPicker, { props: { workspaceId: 9 } });

    await waitFor(() => {
      expect(workspaces.getPriorities).toHaveBeenCalledWith(9);
    });
  });
});
