import { get } from 'svelte/store';
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/workspaces.js', () => ({
  workspaces: {
    getHomepageLayout: vi.fn(),
  },
}));

vi.mock('./workspaceDataStore.svelte.js', () => ({
  workspaceDataStore: {
    workspaceId: 12,
    initialized: true,
    homepageLayout: { gradient: 3, applyToAllViews: true },
    initialize: vi.fn(),
    hydrateHomepageLayout: vi.fn(),
  },
}));

import { workspaces } from '../api/workspaces.js';
import { workspaceDataStore } from './workspaceDataStore.svelte.js';
import {
  applyToAllViews,
  clearWorkspaceGradient,
  loadWorkspaceGradient,
  useGradientStyles,
  workspaceBackgroundImageUrl,
  workspaceGradientIndex,
} from './workspaceGradient.svelte.js';

describe('workspace gradient loading', () => {
  beforeEach(() => {
    clearWorkspaceGradient();
    vi.clearAllMocks();
    workspaceDataStore.initialize.mockReset().mockResolvedValue();
    workspaces.getHomepageLayout.mockReset();
  });

  it('single-flights and caches a workspace layout', async () => {
    let resolveInitialization;
    workspaceDataStore.initialize.mockReturnValue(
      new Promise((resolve) => {
        resolveInitialization = resolve;
      })
    );

    const first = loadWorkspaceGradient(12);
    const second = loadWorkspaceGradient('12');

    expect(workspaceDataStore.initialize).toHaveBeenCalledTimes(1);
    resolveInitialization();
    await Promise.all([first, second]);

    await loadWorkspaceGradient(12);
    expect(workspaceDataStore.initialize).toHaveBeenCalledTimes(1);
    expect(workspaces.getHomepageLayout).not.toHaveBeenCalled();
    expect(get(workspaceGradientIndex)).toBe(3);
  });

  it('can explicitly refresh the layout outside the cached bootstrap snapshot', async () => {
    workspaces.getHomepageLayout.mockResolvedValue({
      gradient: 4,
      applyToAllViews: false,
    });

    await loadWorkspaceGradient(12, { force: true });

    expect(workspaces.getHomepageLayout).toHaveBeenCalledWith(12);
    expect(workspaceDataStore.hydrateHomepageLayout).toHaveBeenCalledWith(
      12,
      expect.objectContaining({ gradient: 4 })
    );
    expect(get(workspaceGradientIndex)).toBe(4);
  });

  it('does not restore a previous workspace image after its pending load finishes', async () => {
    let finishPrevious;
    workspaces.getHomepageLayout
      .mockReturnValueOnce(
        new Promise((resolve) => {
          finishPrevious = resolve;
        })
      )
      .mockResolvedValueOnce({ gradient: 4, applyToAllViews: true, backgroundImageUrl: '' });
    const previous = loadWorkspaceGradient(12, { force: true });

    clearWorkspaceGradient();
    await loadWorkspaceGradient(13, { force: true });
    finishPrevious({
      gradient: 3,
      applyToAllViews: true,
      backgroundImageUrl: '/previous-workspace.png',
    });
    await previous;

    expect(get(workspaceGradientIndex)).toBe(4);
    expect(get(workspaceBackgroundImageUrl)).toBe('');
    expect(workspaceDataStore.hydrateHomepageLayout).toHaveBeenCalledTimes(1);
    expect(workspaceDataStore.hydrateHomepageLayout).toHaveBeenCalledWith(13, {
      gradient: 4,
      applyToAllViews: true,
      backgroundImageUrl: '',
    });
  });

  it('keeps the cleared appearance when an abandoned load completes after teardown', async () => {
    let finish;
    workspaces.getHomepageLayout.mockReturnValue(
      new Promise((resolve) => {
        finish = resolve;
      })
    );
    const pending = loadWorkspaceGradient(12, { force: true });
    clearWorkspaceGradient();
    finish({ gradient: 3, applyToAllViews: true, backgroundImageUrl: '/abandoned.png' });
    await pending;

    expect(get(workspaceGradientIndex)).toBe(0);
    expect(get(applyToAllViews)).toBe(false);
    expect(get(workspaceBackgroundImageUrl)).toBeNull();
    expect(workspaceDataStore.hydrateHomepageLayout).not.toHaveBeenCalled();
  });

  it('does not issue a fallback layout read for a superseded workspace initialization', async () => {
    let finishInitialization;
    workspaceDataStore.initialize.mockReturnValueOnce(
      new Promise((resolve) => {
        finishInitialization = resolve;
      })
    );
    const previousWorkspaceId = workspaceDataStore.workspaceId;
    const pending = loadWorkspaceGradient(12);
    try {
      clearWorkspaceGradient();
      workspaceDataStore.workspaceId = 13;
      workspaces.getHomepageLayout.mockResolvedValue({ gradient: 4, applyToAllViews: true });
      await loadWorkspaceGradient(13, { force: true });
      finishInitialization();
      await pending;

      expect(workspaces.getHomepageLayout.mock.calls).toEqual([[13]]);
      expect(get(workspaceGradientIndex)).toBe(4);
    } finally {
      finishInitialization();
      workspaceDataStore.workspaceId = previousWorkspaceId;
    }
  });
});

describe('workspace gradient styles', () => {
  beforeEach(() => {
    clearWorkspaceGradient();
  });

  it('keeps the raised card surface while allowing backdrop blur to be disabled', () => {
    workspaceGradientIndex.set(3);
    applyToAllViews.set(true);
    const styles = useGradientStyles();

    expect(styles.cardStyle(0)).toBe(
      'background-color: var(--ds-surface-raised); border-color: var(--ds-glass-border);'
    );
    expect(styles.columnStyle(12)).toContain('backdrop-filter: blur(12px);');
  });

  it('uses the strong glass wash for content surfaces on a custom background', () => {
    workspaceGradientIndex.set(3);
    applyToAllViews.set(true);
    const styles = useGradientStyles();

    expect(styles.cardStyle(8)).toBe(
      'background-color: var(--ds-glass-bg-strong); backdrop-filter: blur(8px); border-color: var(--ds-glass-border);'
    );
    expect(styles.tableStyle(12)).toBe(
      'background-color: var(--ds-glass-bg-strong); backdrop-filter: blur(12px); border-color: var(--ds-glass-border);'
    );
    expect(styles.contextVars).toContain('--ctx-surface-strong: var(--ds-glass-bg-strong)');
  });

  it('keeps the opaque content surface without a custom background', () => {
    applyToAllViews.set(false);

    expect(useGradientStyles().contextVars).toContain('--ctx-surface-strong: var(--ds-surface)');
  });

  it('uses a lighter glass hover on a custom background', () => {
    workspaceGradientIndex.set(3);
    applyToAllViews.set(true);

    expect(useGradientStyles().contextVars).toContain('--ctx-hover-bg: rgba(255, 255, 255, 0.85)');
  });

  it('uses the neutral surface hover without a custom background', () => {
    applyToAllViews.set(false);

    expect(useGradientStyles().contextVars).toContain('--ctx-hover-bg: var(--ds-surface-hovered)');
  });
});
