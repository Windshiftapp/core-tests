import { afterEach, describe, expect, it, vi } from 'vitest';

const { getConfiguration } = vi.hoisted(() => ({ getConfiguration: vi.fn() }));
vi.mock('../api/collections.js', () => ({
  collections: { getBoardConfiguration: getConfiguration },
}));
vi.mock('./collectionContext.js', () => ({
  collectionStore: { peekBoardConfiguration: () => null },
}));
vi.mock('../navigation/workspaceNavigation.js', () => ({
  workspaceViewItems: [{ id: 'board' }, { id: 'list' }],
  workspaceOnlyViews: [],
  testsSection: { id: 'tests' },
  COLLECTION_VIEW_IDS: new Set(['board', 'list']),
}));
const { viewSettingsStore } = await import('./viewSettings.svelte.js');

afterEach(() => {
  viewSettingsStore.reset();
  vi.clearAllMocks();
});

describe('navigation view configuration', () => {
  it('rejects an old same-scope response after reset and keeps the destination settings', async () => {
    let finish;
    let started;
    const requested = new Promise((resolve) => {
      started = resolve;
    });
    getConfiguration
      .mockImplementationOnce(() => {
        started();
        return new Promise((resolve) => {
          finish = resolve;
        });
      })
      .mockResolvedValueOnce({ view_settings: { enabled_views: ['list'] } });
    const old = viewSettingsStore.load(1);
    await requested;
    const signal = getConfiguration.mock.calls[0][2].signal;
    viewSettingsStore.reset();
    expect(signal.aborted).toBe(true);
    await viewSettingsStore.load(1);
    finish({ view_settings: { enabled_views: ['board'] } });
    await old;
    expect(viewSettingsStore.entryFor(1)).toEqual({
      views: ['list'],
      inherited: false,
      loaded: true,
    });
  });
});
