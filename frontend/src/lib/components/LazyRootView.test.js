import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) =>
    ({
      'common.loading': 'Loading...',
      'common.reload': 'Reload',
      'common.retry': 'Retry',
      'errors.failedToLoad': 'Failed to load',
      'errors.NETWORK_ERROR': 'Network error. Please check your connection.',
      'errors.loadFailedReloadHint': 'A new version may have been deployed. Reload the page to continue.',
    })[key] ?? key,
}));

// Recovery itself is covered by lazyLoadRecovery.test.js. Here the loader is
// passed straight through so the component's own states stay observable.
vi.mock('../utils/lazyLoadRecovery.js', () => ({
  isBrowserOffline: vi.fn(() => false),
  loadRootChunk: (load) => load(),
  reloadPage: vi.fn(),
}));

import LazyRootView from './LazyRootView.svelte';
import Spinner from './Spinner.svelte';
import { isBrowserOffline, reloadPage } from '../utils/lazyLoadRecovery.js';

describe('LazyRootView', () => {
  beforeEach(() => {
    vi.mocked(isBrowserOffline).mockReturnValue(false);
    vi.mocked(reloadPage).mockClear();
  });

  it('delays the loading state until the chunk load is actually slow (WI-1761)', async () => {
    vi.useFakeTimers();
    try {
      const loader = vi.fn(() => new Promise(() => {}));

      render(LazyRootView, { loader, label: 'workspace' });

      // A pending load alone must not flash the spinner.
      expect(screen.queryByTestId('root-view-loading')).not.toBeInTheDocument();

      await vi.advanceTimersByTimeAsync(200);
      await tick();

      const loadingState = screen.getByTestId('root-view-loading');
      expect(loadingState).toHaveTextContent('Loading...');
      expect(loadingState).toHaveAttribute('data-root-label', 'workspace');
      expect(loadingState.getAttribute('style')).toContain('color: var(--ds-text)');
      expect(screen.getByLabelText('Loading...').getAttribute('style')).toContain(
        'border-color: var(--ds-interactive)'
      );
      expect(loader).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it('never shows the loading state when the chunk resolves immediately', async () => {
    render(LazyRootView, {
      loader: vi.fn(async () => ({ default: Spinner })),
      label: 'workspace',
    });

    // Right after mounting, the pending state exists but shows nothing.
    expect(screen.queryByTestId('root-view-loading')).not.toBeInTheDocument();

    await waitFor(() => expect(screen.getByLabelText('Loading...')).toBeInTheDocument());
    expect(screen.queryByTestId('root-view-loading')).not.toBeInTheDocument();
  });

  it('recovers a failed route chunk by reloading the page', async () => {
    const loader = vi.fn().mockRejectedValue(new Error('chunk unavailable'));

    render(LazyRootView, { loader, label: 'workspace' });
    const errorState = await screen.findByTestId('root-view-error');

    expect(errorState).toHaveTextContent('Failed to load');
    expect(errorState).toHaveTextContent('A new version may have been deployed.');
    expect(errorState.getAttribute('style')).toContain('color: var(--ds-text)');

    // A browser keeps the failed module fetch, so only a reload can request the
    // chunk again; an in-place retry would silently do nothing.
    await fireEvent.click(screen.getByTestId('root-view-reload'));
    expect(reloadPage).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('root-view-retry')).not.toBeInTheDocument();
  });

  it('names the connection as the cause when the browser is offline', async () => {
    vi.mocked(isBrowserOffline).mockReturnValue(true);

    render(LazyRootView, {
      loader: vi.fn().mockRejectedValue(new Error('chunk unavailable')),
      label: 'workspace',
    });

    expect(await screen.findByTestId('root-view-error')).toHaveTextContent(
      'Network error. Please check your connection.'
    );
  });
});
