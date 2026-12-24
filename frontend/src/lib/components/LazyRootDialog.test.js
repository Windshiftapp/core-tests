import { fireEvent, render, screen } from '@testing-library/svelte';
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

import LazyRootDialog from './LazyRootDialog.svelte';
import DialogContent from './test-fixtures/LazyRootDialogContent.svelte';
import { isBrowserOffline, reloadPage } from '../utils/lazyLoadRecovery.js';

describe('LazyRootDialog', () => {
  beforeEach(() => {
    vi.mocked(isBrowserOffline).mockReturnValue(false);
    vi.mocked(reloadPage).mockClear();
  });

  it('uses the shared themed modal loading state while its chunk is pending', () => {
    const loader = vi.fn(() => new Promise(() => {}));

    render(LazyRootDialog, { loader, label: 'sign in' });

    const loadingState = screen.getByTestId('root-dialog-loading');
    expect(loadingState).toHaveTextContent('Loading...');
    expect(loadingState).toHaveAttribute('data-root-label', 'sign in');
    expect(loadingState.getAttribute('style')).toContain(
      'background-color: var(--ds-surface-raised)'
    );
    expect(loadingState.getAttribute('style')).toContain('color: var(--ds-text)');
    expect(loadingState.querySelector('[aria-label="Loading..."]').getAttribute('style')).toContain(
      'border-color: var(--ds-interactive)'
    );
    expect(screen.getByRole('dialog')).toHaveAccessibleName('Loading...');
    const title = document.getElementById(
      screen.getByRole('dialog').getAttribute('aria-labelledby')
    );
    expect(title).toHaveTextContent('Loading...');
  });

  it('forwards callback props and the bindable open state', async () => {
    const onaction = vi.fn();
    const loader = vi.fn().mockResolvedValue({ default: DialogContent });

    render(LazyRootDialog, {
      loader,
      label: 'sign in',
      isOpen: true,
      componentProps: { onaction },
    });

    const content = await screen.findByTestId('lazy-dialog-content');
    expect(content).toHaveTextContent('Open');
    await fireEvent.click(content);

    expect(content).toHaveTextContent('Closed');
    expect(onaction).toHaveBeenCalledTimes(1);
  });

  it('recovers a failed dialog chunk from the themed error card', async () => {
    const loader = vi.fn().mockRejectedValue(new Error('chunk unavailable'));

    render(LazyRootDialog, { loader, label: 'sign in' });

    const errorState = await screen.findByTestId('root-dialog-error');
    expect(errorState).toHaveTextContent('Failed to load');
    expect(errorState).toHaveTextContent('A new version may have been deployed.');
    expect(errorState.getAttribute('style')).toContain(
      'background-color: var(--ds-surface-raised)'
    );
    expect(errorState.getAttribute('style')).toContain('color: var(--ds-text)');
    // The dialog is named by the visible error title, not by the whole card.
    expect(screen.getByRole('dialog')).toHaveAccessibleName('Failed to load');

    await fireEvent.click(screen.getByTestId('root-dialog-reload'));
    expect(reloadPage).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('root-dialog-retry')).not.toBeInTheDocument();
  });

  it('names the connection as the cause when the browser is offline', async () => {
    vi.mocked(isBrowserOffline).mockReturnValue(true);

    render(LazyRootDialog, {
      loader: vi.fn().mockRejectedValue(new Error('chunk unavailable')),
      label: 'sign in',
    });

    expect(await screen.findByTestId('root-dialog-error')).toHaveTextContent(
      'Network error. Please check your connection.'
    );
  });
});
