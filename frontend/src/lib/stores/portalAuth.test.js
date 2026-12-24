import { beforeEach, describe, expect, it, vi } from 'vitest';
import { portal, portalAuth, portalPasskey } from '../api/portal.js';

const mocks = vi.hoisted(() => ({
  getUserBootstrap: vi.fn(),
  getCurrentCustomer: vi.fn(),
}));

vi.mock('../api/portal.js', () => ({
  portal: { getUserBootstrap: mocks.getUserBootstrap },
  portalAuth: { getCurrentCustomer: mocks.getCurrentCustomer },
  portalPasskey: {},
}));

vi.mock('../utils/webauthn-utils.js', () => ({
  isWebAuthnSupported: vi.fn(() => false),
  prepareCredentialRequestOptions: vi.fn(),
  processCredentialRequestResponse: vi.fn(),
}));

const { portalAuthStore } = await import('./portalAuth.svelte.js');

describe('portal auth cold bootstrap', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    portalAuthStore.reset();
  });

  it('hydrates authentication and badge data with one user-bootstrap request', async () => {
    const response = {
      authenticated: true,
      is_internal: true,
      user: { id: 4 },
      my_requests: [{ id: 10 }],
      my_approvals: [{ id: 11 }],
    };
    mocks.getUserBootstrap.mockResolvedValue(response);

    await expect(portalAuthStore.checkAuth('support')).resolves.toBe(response);

    expect(mocks.getUserBootstrap).toHaveBeenCalledOnce();
    expect(mocks.getUserBootstrap).toHaveBeenCalledWith('support');
    expect(mocks.getCurrentCustomer).not.toHaveBeenCalled();
    expect(portalAuthStore.isAuthenticated).toBe(true);
    expect(portalAuthStore.isInternal).toBe(true);
  });

  it('does not restore the prior identity after reset or a newer portal check', async () => {
    let finish;
    mocks.getUserBootstrap.mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      })
    );
    const old = portalAuthStore.checkAuth('old-portal');
    portalAuthStore.reset();
    mocks.getUserBootstrap.mockResolvedValueOnce({
      authenticated: true,
      is_internal: false,
      customer: { id: 12, name: 'Current viewer' },
    });
    await portalAuthStore.checkAuth('new-portal');
    finish({
      authenticated: true,
      is_internal: false,
      customer: { id: 4, name: 'Previous viewer' },
    });
    await old;
    expect(portalAuthStore.customer.id).toBe(12);
    expect(portalAuthStore.isAuthenticated).toBe(true);
  });
});
