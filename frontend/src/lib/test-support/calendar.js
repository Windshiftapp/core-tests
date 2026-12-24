import { fireEvent, screen, within } from '@testing-library/svelte';

// Select through the rendered grid, navigating months when necessary.
export async function selectCalendarDate(testId, isoDate) {
  const gridId = `${testId}-calendar`;
  if (!screen.queryByTestId(gridId)) await fireEvent.click(screen.getByTestId(testId));
  for (let month = 0; month < 120; month++) {
    const grid = await screen.findByTestId(gridId);
    const target = screen.queryByTestId(`${gridId}-day-${isoDate}`);
    if (target && !target.hasAttribute('data-outside-month')) {
      await fireEvent.click(target);
      return;
    }
    const first = within(grid)
      .getAllByTestId(/-day-/)
      .find((day) => !day.hasAttribute('data-outside-month'));
    const direction = isoDate < first.getAttribute('data-testid').slice(-10) ? 'prev' : 'next';
    await fireEvent.click(screen.getByTestId(`${gridId}-${direction}`));
  }
  throw new Error(`Date ${isoDate} is not reachable in calendar ${testId}`);
}
