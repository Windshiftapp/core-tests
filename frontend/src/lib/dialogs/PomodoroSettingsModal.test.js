import { render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import PomodoroSettingsModal from './PomodoroSettingsModal.svelte';

const invoke = vi.hoisted(() => vi.fn());
vi.mock('@tauri-apps/api/core', () => ({ invoke }));
vi.mock('../stores/i18n.svelte.js', () => ({ t: key => key }));

it('keeps the settings error visible without retrying the desktop call', async () => {
  invoke.mockRejectedValueOnce(new Error('unavailable')).mockResolvedValue({});
  render(PomodoroSettingsModal, { show: true });
  await vi.waitFor(() => expect(invoke).toHaveBeenCalled());
  expect(invoke).toHaveBeenCalledTimes(1);
  expect(screen.getByText('time.pomodoro.loadError')).toBeVisible();
  expect(screen.getByText('time.pomodoro.saveSettings').closest('button')).toBeDisabled();
});
