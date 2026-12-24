import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import Harness from './__test-fixtures__/ViewBackgroundHarness.svelte';
import StaticViewBackground from './StaticViewBackground.svelte';
import { paneBackground } from './viewBackgroundPane.svelte.js';

afterEach(cleanup);

describe('shared view background ownership', () => {
  it('leaves image and gradient painting to the persistent shell pane', () => {
    render(Harness);
    const root = screen.getByTestId('nested-background');

    expect(root.style.backgroundImage).toBe('');
    expect(root.style.getPropertyValue('--ctx-text')).toBe('white');
    expect(root).toHaveTextContent('View content');
    expect(root.classList.contains('view-dot-grid')).toBe(false);
    expect(paneBackground('test-view')).toBeNull();
  });

  it('registers an explicit override for the shell pane and releases it on unmount', async () => {
    const { rerender } = render(Harness, { override: true });

    const request = paneBackground('test-view');
    expect(request).not.toBeNull();
    expect(request.style()).toContain('linear-gradient');
    expect(request.dotGrid()).toBe(true);
    expect(screen.getByTestId('nested-background').style.backgroundImage).toBe('');

    await rerender({ override: false });
    expect(paneBackground('test-view')).toBeNull();
  });

  it('paints its own background when no shell owns it', () => {
    render(StaticViewBackground, {
      backgroundStyle: 'background: linear-gradient(red, blue);',
      testid: 'standalone-background',
    });
    const root = screen.getByTestId('standalone-background');
    expect(root.style.backgroundImage).toContain('linear-gradient');
    expect(root.classList.contains('view-dot-grid')).toBe(true);
  });
});
