import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { items } from '../api/items.js';
import { iterations, milestones } from '../api/planning.js';
import { itemModalStore } from '../stores/itemModalStore.svelte.js';
import IterationTimelineWidget from './IterationTimelineWidget.svelte';
import MilestoneProgressWidget from './MilestoneProgressWidget.svelte';
import OverdueItemsWidget from './OverdueItemsWidget.svelte';
import UpcomingDeadlinesWidget from './UpcomingDeadlinesWidget.svelte';

vi.mock('../api/items.js', () => ({ items: { getAll: vi.fn() } }));
vi.mock('../api/planning.js', () => ({
  milestones: { getAll: vi.fn() },
  iterations: { getAll: vi.fn(), getProgressMany: vi.fn() },
}));
vi.mock('../stores/itemModalStore.svelte.js', () => ({ itemModalStore: { open: vi.fn() } }));

const props = { workspaceId: 9 };
beforeEach(() => {
  vi.clearAllMocks();
  vi.setSystemTime(new Date('2026-09-07T12:00:00Z'));
  const tomorrow = '2026-09-08';
  iterations.getAll.mockResolvedValue([{ id: 8, name: 'Sprint', end_date: tomorrow, status: 'active' }]);
  milestones.getAll.mockResolvedValue([{ id: 5, name: 'Release', target_date: tomorrow }]);
  items.getAll.mockResolvedValue({ data: [{ id: 3, title: 'Ship', due_date: tomorrow }] });
});
afterEach(() => vi.useRealTimers());

it.each([
  ['overdue', OverdueItemsWidget],
  ['upcoming', UpcomingDeadlinesWidget],
])('opens %s items in the workspace modal', async (_, Widget) => {
  if (Widget === OverdueItemsWidget) {
    items.getAll.mockResolvedValue({ data: [{ id: 3, title: 'Ship', due_date: '2000-01-01' }] });
  }
  render(Widget, { props });
  const link = await screen.findByTestId('workspace-widget-item-3');
  expect(link).toHaveTextContent('Ship');
  expect(link).toHaveAttribute('href', '/workspaces/9/items/3');
  await fireEvent.click(link);
  expect(itemModalStore.open).toHaveBeenCalledExactlyOnceWith(3, 9);
});

it.each([
  ['upcoming deadlines', 'Sprint', 'iteration-8', 'iterations/8', UpcomingDeadlinesWidget],
  ['upcoming deadlines', 'Release', 'milestone-5', 'milestones/5', UpcomingDeadlinesWidget],
  ['iteration timeline', 'Sprint', 'iteration-8', 'iterations/8', IterationTimelineWidget],
  ['milestone progress', 'Release', 'milestone-5', 'milestones/5', MilestoneProgressWidget],
])('links %s to %s in the dashboard workspace', async (_, name, record, path, Widget) => {
  render(Widget, { props: { ...props, milestones: [{ milestone_id: 5, milestone_name: 'Release' }] } });
  const link = await screen.findByTestId(`workspace-widget-${record}`);
  expect(link).toHaveTextContent(name);
  expect(link).toHaveAttribute('href', `/${path}?workspaceId=9`);
  expect(link.tabIndex).toBe(0);
});
