import { render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

const { default: DashboardOnboarding } = await import('./DashboardOnboarding.svelte');

const DISMISS_KEY = 'windshift-dashboard-onboarding-dismissed';

beforeEach(() => {
  localStorage.clear();
});

describe('DashboardOnboarding readiness', () => {
  it('keeps the welcome assistant off the canvas until ready', async () => {
    const view = render(DashboardOnboarding, { props: { ready: false } });
    expect(screen.queryByText('onboarding.dismissAssistant')).not.toBeInTheDocument();

    await view.rerender({ ready: true });
    expect(screen.getByText('onboarding.dismissAssistant')).toBeInTheDocument();
  });

  it('stays hidden once the admin has a workspace and a work item', () => {
    render(DashboardOnboarding, {
      props: { ready: true, canCreateWorkspaces: true, workspaceCount: 1, itemCount: 1 },
    });
    expect(screen.queryByText('onboarding.dismissAssistant')).not.toBeInTheDocument();
  });

  it('stays hidden when the assistant was previously dismissed', () => {
    localStorage.setItem(DISMISS_KEY, 'true');
    render(DashboardOnboarding, { props: { ready: true } });
    expect(screen.queryByText('onboarding.dismissAssistant')).not.toBeInTheDocument();
  });
});
