import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  open: vi.fn(),
  navigate: vi.fn(),
  draftCount: 0,
}));

vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ view: 'dashboard', path: '/', params: {} }),
    navigate: mocks.navigate,
  };
});

vi.mock('../stores/timerStore.svelte.js', () => ({
  timerStore: {
    activeTimer: null,
    canStart: true,
    durationFormatted: '0:00',
    start: vi.fn(),
  },
}));

vi.mock('../stores/timeLogStore.svelte.js', () => ({
  timeLogStore: {
    projects: [
      { id: 1, name: 'Alpha', status: 'Active' },
      { id: 2, name: 'Beta', status: 'Active' },
    ],
    get draftCount() {
      return mocks.draftCount;
    },
    ensurePickerData: vi.fn(),
    open: mocks.open,
  },
  resolveTimeLogContext: () => ({}),
  resolveTimerWorkspaceId: () => 1,
}));

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

vi.mock('../stores/toasts.svelte.js', () => ({
  errorToast: vi.fn(),
  infoToast: vi.fn(),
  warningToast: vi.fn(),
}));

vi.mock('../stores/ui.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  return { uiStore: writable({ navExpanded: true }) };
});

vi.mock('../features/time/stopTimerAndReview.js', () => ({
  stopTimerAndReview: vi.fn(),
}));

vi.mock('../utils/keyboardShortcuts.js', () => ({
  getShortcutDisplay: (context, action) => (action === 'startTimer' ? 'T' : 'L'),
  toHotkeyString: () => 'x',
}));

vi.mock('../components/Button.svelte', () => ({
  default: function MockButton() {
    return {};
  },
}));

import TimeNavMenu from './TimeNavMenu.svelte';

function renderMenu() {
  return render(TimeNavMenu, { props: { activeSurface: 'time' } });
}

afterEach(() => {
  cleanup();
  mocks.draftCount = 0;
  mocks.navigate.mockClear();
  // Melt UI portals the menu to document.body, which cleanup() does not remove.
  document.body.innerHTML = '';
});

describe('TimeNavMenu', () => {
  it('shows the start-timer and log-work shortcut hints', () => {
    renderMenu();

    const startTimer = screen.getByTestId('time-menu-start-timer');
    expect(startTimer.textContent).toContain('items.startTimer');
    expect(startTimer.querySelector('kbd')?.textContent).toBe('T');

    const logWork = screen.getByTestId('time-menu-log-work');
    expect(logWork.textContent).toContain('time.menu.logWork');
    expect(logWork.querySelector('kbd')?.textContent).toBe('L');
  });

  it('opens the log work modal from the Log Work item', async () => {
    renderMenu();

    await fireEvent.click(screen.getByTestId('time-menu-log-work'));

    expect(mocks.open).toHaveBeenCalledWith({ defaultProjectId: null });
  });

  it('opens the log work modal prefilled with a project instead of starting a timer', async () => {
    renderMenu();

    await fireEvent.click(screen.getByTestId('time-menu-project-1'));

    expect(mocks.open).toHaveBeenCalledWith({ defaultProjectId: 1 });
  });

  it('keeps only Time & Projects in the navigation group', () => {
    renderMenu();

    const menu = screen.getByTestId('time-nav-trigger-menu');
    expect(within(menu).getByText('nav.timeAndProjects')).not.toBeNull();
    expect(within(menu).queryByText('commandPalette.commands.timeReports.label')).toBeNull();
    expect(within(menu).queryByText('commandPalette.commands.timeProjects.label')).toBeNull();
  });

  it('deep-links to the drafts subtab from the drafts item', async () => {
    mocks.draftCount = 1;
    renderMenu();

    await fireEvent.click(screen.getByTestId('time-menu-drafts'));

    expect(mocks.navigate).toHaveBeenCalledWith('/time?subtab=drafts');
  });

  it('lists projects without repeating the clock icon', () => {
    renderMenu();

    const projectRow = screen.getByTestId('time-menu-project-1');
    expect(projectRow.firstElementChild.className).toContain('flex-1');
    expect(projectRow.querySelector('svg')).toBeNull();
  });
});
