import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../api/agentRuns.js', () => ({
  agentRuns: { listForItem: vi.fn() },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({
  i18n: { locale: 'en' },
  t: (key) => key,
}));

import { agentRuns } from '../../api/agentRuns.js';
import ItemAgentRunIndicator from './ItemAgentRunIndicator.svelte';

beforeEach(() => {
  agentRuns.listForItem.mockResolvedValue([]);
});

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.clearAllMocks();
});

describe('ItemAgentRunIndicator', () => {
  it('stays hidden when every run is terminal', async () => {
    agentRuns.listForItem.mockResolvedValue([
      { id: 1, status: 'succeeded' },
      { id: 2, status: 'failed' },
    ]);

    render(ItemAgentRunIndicator, { props: { itemId: 7 } });
    await waitFor(() => expect(agentRuns.listForItem).toHaveBeenCalled());
    await tick();

    expect(screen.queryByTestId('item-agent-run-indicator')).not.toBeInTheDocument();
  });

  it('shows a green dot and running label while a run is running', async () => {
    agentRuns.listForItem.mockResolvedValue([{ id: 1, status: 'running' }]);

    render(ItemAgentRunIndicator, { props: { itemId: 7 } });
    const indicator = await screen.findByTestId('item-agent-run-indicator');

    expect(indicator).toHaveTextContent('items.agentRunning');
    expect(indicator.querySelector('[style*="--ds-status-success-solid"]')).toBeTruthy();
  });

  it('shows a grey dot and queued label while a run is queued', async () => {
    agentRuns.listForItem.mockResolvedValue([{ id: 1, status: 'queued' }]);

    render(ItemAgentRunIndicator, { props: { itemId: 7 } });
    const indicator = await screen.findByTestId('item-agent-run-indicator');

    expect(indicator).toHaveTextContent('items.agentQueued');
    expect(indicator.querySelector('[style*="--ds-accent-gray"]')).toBeTruthy();
  });

  it('opens the agent log when clicked', async () => {
    const onOpenLog = vi.fn();
    agentRuns.listForItem.mockResolvedValue([{ id: 1, status: 'running' }]);

    render(ItemAgentRunIndicator, { props: { itemId: 7, onOpenLog } });
    await fireEvent.click(await screen.findByTestId('item-agent-run-indicator'));

    expect(onOpenLog).toHaveBeenCalledTimes(1);
  });

  it('clears once the run reaches a terminal state', async () => {
    vi.useFakeTimers();
    agentRuns.listForItem
      .mockResolvedValueOnce([{ id: 1, status: 'running' }])
      .mockResolvedValue([{ id: 1, status: 'succeeded' }]);

    render(ItemAgentRunIndicator, { props: { itemId: 7 } });
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByTestId('item-agent-run-indicator')).toBeInTheDocument();

    await vi.advanceTimersByTimeAsync(10_000);
    expect(screen.queryByTestId('item-agent-run-indicator')).not.toBeInTheDocument();
  });

  it('stops polling after unmount', async () => {
    vi.useFakeTimers();
    agentRuns.listForItem.mockResolvedValue([{ id: 1, status: 'running' }]);

    const { unmount } = render(ItemAgentRunIndicator, { props: { itemId: 7 } });
    await vi.advanceTimersByTimeAsync(0);
    const callsBefore = agentRuns.listForItem.mock.calls.length;

    unmount();
    await vi.advanceTimersByTimeAsync(60_000);

    expect(agentRuns.listForItem.mock.calls.length).toBe(callsBefore);
  });

  it('hides instead of erroring when the probe fails', async () => {
    agentRuns.listForItem.mockRejectedValue(new Error('offline'));

    render(ItemAgentRunIndicator, { props: { itemId: 7 } });
    await waitFor(() => expect(agentRuns.listForItem).toHaveBeenCalled());
    await tick();

    expect(screen.queryByTestId('item-agent-run-indicator')).not.toBeInTheDocument();
  });
});
