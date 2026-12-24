/** @vitest-environment jsdom */

import '@testing-library/jest-dom/vitest';
import { cleanup, render } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import DiagnosticsSection from './DiagnosticsSection.svelte';

function setVisibility(state) {
  Object.defineProperty(document, 'visibilityState', {
    configurable: true,
    get: () => state,
  });
  document.dispatchEvent(new Event('visibilitychange'));
}

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  setVisibility('visible');
});

describe('DiagnosticsSection refresh scheduling', () => {
  it('polls on the interval while the tab is visible', async () => {
    vi.useFakeTimers();
    const onLoad = vi.fn();
    render(DiagnosticsSection, { props: { title: 'Queue', onLoad, refreshInterval: 1000 } });

    expect(onLoad).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(3000);
    expect(onLoad).toHaveBeenCalledTimes(4);
  });

  it('starts the first request from the production initial state and coalesces ticks until it settles', async () => {
    vi.useFakeTimers();
    let resolveLoad;
    const onLoad = vi.fn(
      () =>
        new Promise((resolve) => {
          resolveLoad = resolve;
        })
    );
    render(DiagnosticsSection, {
      props: { title: 'Queue', onLoad, refreshInterval: 1000, loading: true },
    });

    expect(onLoad).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(3000);
    expect(onLoad).toHaveBeenCalledTimes(1);

    resolveLoad();
    await Promise.resolve();
    await vi.advanceTimersByTimeAsync(1000);
    expect(onLoad).toHaveBeenCalledTimes(2);
  });

  it('stays paused when mounted while hidden', async () => {
    vi.useFakeTimers();
    setVisibility('hidden');
    const onLoad = vi.fn();
    render(DiagnosticsSection, { props: { title: 'Queue', onLoad, refreshInterval: 1000 } });

    expect(onLoad).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(3000);
    expect(onLoad).not.toHaveBeenCalled();

    setVisibility('visible');
    expect(onLoad).toHaveBeenCalledTimes(1);
  });

  it('pauses polling while hidden and refreshes once when visible again', async () => {
    vi.useFakeTimers();
    const onLoad = vi.fn();
    render(DiagnosticsSection, { props: { title: 'Queue', onLoad, refreshInterval: 1000 } });
    expect(onLoad).toHaveBeenCalledTimes(1);

    setVisibility('hidden');
    await vi.advanceTimersByTimeAsync(5000);
    expect(onLoad).toHaveBeenCalledTimes(1);

    setVisibility('visible');
    expect(onLoad).toHaveBeenCalledTimes(2);

    await vi.advanceTimersByTimeAsync(1000);
    expect(onLoad).toHaveBeenCalledTimes(3);
  });
});
