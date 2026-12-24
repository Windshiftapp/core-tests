import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  selected: null,
  decide: vi.fn(),
  closeDetail: vi.fn(),
}));

vi.mock('../stores/portalActivity.svelte.js', () => ({
  portalApprovalsStore: {
    get selected() {
      return mocks.selected;
    },
    get selectedRequest() {
      return null;
    },
    get comment() {
      return '';
    },
    set comment(_value) {},
    get deciding() {
      return false;
    },
    get approvals() {
      return [];
    },
    get loading() {
      return false;
    },
    decide: mocks.decide,
    closeDetail: mocks.closeDetail,
  },
}));

vi.mock('../stores/portalAuth.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  return { portalAuthStore: writable({}) };
});

import { setProfileTimezone } from '../stores/calendar.svelte.js';
import { i18n } from '../stores/i18n.svelte.js';
import { portalAuthStore } from '../stores/portalAuth.svelte.js';
import PortalMyApprovals from './PortalMyApprovals.svelte';

function approval(overrides = {}) {
  return {
    id: 1,
    status: 'pending',
    item_id: 5,
    created_at: '2026-01-01T00:00:00Z',
    step_instances: [],
    decisions: [],
    ...overrides,
  };
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  mocks.selected = null;
});

describe('PortalMyApprovals decision controls (WI-2333)', () => {
  it('uses the portal customer timezone independently of the internal profile', async ({ onTestFinished }) => {
    await i18n.setLocale('en-AU');
    setProfileTimezone('America/Los_Angeles');
    onTestFinished(async () => {
      portalAuthStore.set({});
      setProfileTimezone('UTC');
      await i18n.setLocale('en');
    });
    portalAuthStore.set({ customer: { timezone: 'Australia/Sydney' } });
    mocks.selected = approval({ created_at: '2026-01-05T13:30:00Z' });
    render(PortalMyApprovals);
    expect(screen.getByText(/Opened 06\/01\/2026, 12:30/i)).toBeVisible();
    portalAuthStore.set({ isInternal: true });
    expect(await screen.findByText(/Opened 05\/01\/2026, 05:30/i)).toBeVisible();
  });

  it('shows the decide controls when the server grants can_decide', () => {
    mocks.selected = approval({ can_decide: true });

    render(PortalMyApprovals);

    expect(screen.getByTestId('portal-approval-approve')).toBeInTheDocument();
    expect(screen.getByTestId('portal-approval-reject')).toBeInTheDocument();
  });

  it('hides the decide controls without can_decide', () => {
    // A historical approver, or an approver assigned through a linked customer
    // that the old client-side pool reconstruction could not match.
    mocks.selected = approval({ can_decide: false });

    render(PortalMyApprovals);

    expect(screen.queryByTestId('portal-approval-approve')).toBeNull();
    expect(screen.queryByTestId('portal-approval-reject')).toBeNull();
  });
});
