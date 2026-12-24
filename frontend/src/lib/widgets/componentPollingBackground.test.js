import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installBackgroundSyncEnvironment } from '../utils/backgroundSyncTestEnvironment.js';

vi.mock('../api/integrations.js', () => ({ zammadTickets: { workspaceOverview: vi.fn() } }));
vi.mock('../api/publicBoard.js', () => ({ publicBoard: { get: vi.fn() } }));
vi.mock('../api/sla.js', () => ({ sla: { getItemSLA: vi.fn() } }));
vi.mock('../stores/auth.svelte.js', () => ({ authStore: { currentUser: null } }));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../stores/theme.svelte.js', () => ({
  themeStore: { init: vi.fn(), resolvedTheme: 'light' },
}));
import { zammadTickets } from '../api/integrations.js';
import { publicBoard } from '../api/publicBoard.js';
import { sla } from '../api/sla.js';
import { resetSLAState } from '../features/sla/slaState.js';
import ItemSLAPanel from '../features/items/ItemSLAPanel.svelte';
import PublicBoard from '../pages/PublicBoard.svelte';
import ZammadSupportWidget from './ZammadSupportWidget.svelte';

const ongoing = [
  {
    metric_id: 1,
    metric_name: 'Response',
    completed: [],
    ongoing: { goal_duration_ms: 1000, remaining_ms: 1000 },
  },
];
const board = { collection: { name: 'Roadmap' }, columns: [], card_fields: [] };

describe('component background polling (WI-2126)', () => {
  let environment;
  beforeEach(() => {
    vi.useFakeTimers();
    vi.resetAllMocks();
    resetSLAState();
    environment = installBackgroundSyncEnvironment();
    sla.getItemSLA.mockResolvedValue(ongoing);
    publicBoard.get.mockResolvedValue(board);
    zammadTickets.workspaceOverview.mockResolvedValue({ total: 1 });
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it.each([
    ['SLA', ItemSLAPanel, { itemId: 42 }, () => sla.getItemSLA, 30_000],
    ['public board', PublicBoard, { slug: 'roadmap' }, () => publicBoard.get, 60_000],
    [
      'Zammad',
      ZammadSupportWidget,
      { workspaceId: 5 },
      () => zammadTickets.workspaceOverview,
      120_000,
    ],
  ])(
    '%s pauses physical reads and recovers once when visible and online',
    async (_name, Component, props, api, cadence) => {
      const { unmount } = render(Component, { props });
      await vi.advanceTimersByTimeAsync(0);
      expect(api()).toHaveBeenCalledTimes(1);
      environment.visibility(true);
      environment.connectivity(false);
      await vi.advanceTimersByTimeAsync(cadence * 3);
      expect(api()).toHaveBeenCalledTimes(1);
      environment.visibility(false);
      await vi.advanceTimersByTimeAsync(cadence);
      expect(api()).toHaveBeenCalledTimes(1);
      environment.connectivity(true);
      await vi.advanceTimersByTimeAsync(0);
      expect(api()).toHaveBeenCalledTimes(2);
      await vi.advanceTimersByTimeAsync(cadence);
      expect(api()).toHaveBeenCalledTimes(3);
      environment.visibility(true);
      unmount();
      environment.visibility(false);
      await vi.advanceTimersByTimeAsync(cadence * 2);
      expect(api()).toHaveBeenCalledTimes(3);
    }
  );

  it('coalesces Zammad ticks with a pending read and cancels obsolete workspaces', async () => {
    let finish;
    zammadTickets.workspaceOverview.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const { rerender, unmount } = render(ZammadSupportWidget, { workspaceId: 5 });
    await vi.advanceTimersByTimeAsync(0);
    const signal = zammadTickets.workspaceOverview.mock.calls[0][1].signal;
    await vi.advanceTimersByTimeAsync(360_000);
    expect(zammadTickets.workspaceOverview).toHaveBeenCalledTimes(1);
    await rerender({ workspaceId: 6 });
    await vi.advanceTimersByTimeAsync(0);
    expect(signal.aborted).toBe(true);
    expect(zammadTickets.workspaceOverview).toHaveBeenCalledTimes(2);
    finish({ total: 999 });
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByTestId('zammad-support-overview').textContent).not.toContain('999');
    unmount();
    expect(zammadTickets.workspaceOverview.mock.calls[1][1].signal.aborted).toBe(true);
  });

  it('does not poll completed SLA history but refreshes a mutation deferred while hidden', async () => {
    sla.getItemSLA.mockResolvedValue([{ ...ongoing[0], ongoing: null }]);
    render(ItemSLAPanel, { itemId: 42 });
    await vi.advanceTimersByTimeAsync(0);
    environment.visibility(true);
    window.dispatchEvent(new CustomEvent('refresh-work-items'));
    await vi.advanceTimersByTimeAsync(120_000);
    expect(sla.getItemSLA).toHaveBeenCalledTimes(1);
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(0);
    expect(sla.getItemSLA).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(120_000);
    expect(sla.getItemSLA).toHaveBeenCalledTimes(2);
  });

  it('preserves the explicit Zammad refresh action', async () => {
    render(ZammadSupportWidget, { workspaceId: 5 });
    await vi.advanceTimersByTimeAsync(0);
    await fireEvent.click(screen.getByRole('button', { name: 'zammad.overview.refresh' }));
    await vi.advanceTimersByTimeAsync(0);
    expect(zammadTickets.workspaceOverview).toHaveBeenCalledTimes(2);
  });

  it.each([
    ['SLA', ItemSLAPanel, { itemId: 42 }, () => sla.getItemSLA, ongoing],
    ['public board', PublicBoard, { slug: 'roadmap' }, () => publicBoard.get, board],
    [
      'Zammad',
      ZammadSupportWidget,
      { workspaceId: 5 },
      () => zammadTickets.workspaceOverview,
      { total: 1 },
    ],
  ])(
    '%s retains one recovery refresh behind an already-running read',
    async (_name, Component, props, api, response) => {
      let finish;
      api().mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finish = resolve;
          })
      );
      render(Component, { props });
      await vi.advanceTimersByTimeAsync(0);
      environment.visibility(true);
      environment.visibility(false);
      await vi.advanceTimersByTimeAsync(0);
      expect(api()).toHaveBeenCalledTimes(1);
      finish(response);
      await vi.advanceTimersByTimeAsync(0);
      expect(api()).toHaveBeenCalledTimes(2);
    }
  );

  it('bypasses a still-fresh SLA cache on recovery', async () => {
    render(ItemSLAPanel, { itemId: 42 });
    await vi.advanceTimersByTimeAsync(0);
    environment.visibility(true);
    environment.visibility(false);
    await vi.advanceTimersByTimeAsync(0);
    expect(sla.getItemSLA).toHaveBeenCalledTimes(2);
  });
});
