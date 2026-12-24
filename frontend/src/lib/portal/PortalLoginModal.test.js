import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, it, vi } from 'vitest';

const { status, login } = vi.hoisted(() => ({ status: vi.fn(), login: vi.fn() }));
vi.mock('../api/customerAccess.js', () => ({ customerAccess: { status, login } }));
vi.mock('../stores/auth.svelte.js', () => ({
  authStore: { loading: false, error: '', clearError: vi.fn(), login: vi.fn() },
}));

import PortalLoginModal from './PortalLoginModal.svelte';

beforeEach(() => {
  vi.clearAllMocks();
  status.mockResolvedValue({ providers: [], passkeys: false });
  history.replaceState(null, '', '/board/customers');
});

it('binds GitHub sign-in to the surface and sends a board magic link', async () => {
  status.mockResolvedValue({
    providers: [{ slug: 'github-customers', name: 'GitHub customers' }],
    passkeys: false,
  });
  login.mockResolvedValue({ success: true });
  render(PortalLoginModal, { kind: 'board', slug: 'customers', open: true });
  const link = await screen.findByTestId('customer-github-github-customers');
  expect(link.getAttribute('href')).toBe(
    '/api/sso/login/github-customers?resource_kind=board&resource_slug=customers'
  );
  await fireEvent.input(document.querySelector('#email'), {
    target: { value: 'customer@example.com' },
  });
  await fireEvent.click(screen.getByTestId('portal-login-request-magic-link'));
  await waitFor(() =>
    expect(login).toHaveBeenCalledExactlyOnceWith('board', 'customers', 'request', {
      email: 'customer@example.com',
    })
  );
  expect(await screen.findByTestId('portal-login-email-sent')).toBeInTheDocument();
});

it('shows a resource login failure without offering backend authentication', async () => {
  render(PortalLoginModal, { kind: 'board', slug: 'customers', open: true });
  await screen.findByTestId('portal-login-request-magic-link');
  expect(document.querySelector('input[type=password]')).not.toBeInTheDocument();
  login.mockRejectedValue(new Error('Too many attempts'));
  await fireEvent.input(document.querySelector('#email'), {
    target: { value: 'customer@example.com' },
  });
  await fireEvent.click(screen.getByTestId('portal-login-request-magic-link'));
  expect(await screen.findByText('Too many attempts')).toBeInTheDocument();
});

it('does not read status while the modal is closed', () => {
  render(PortalLoginModal, { kind: 'portal', slug: 'support', open: false });
  expect(status).not.toHaveBeenCalled();
});

it('reads provider availability when the modal opens', async () => {
  render(PortalLoginModal, { kind: 'portal', slug: 'support', open: true });
  await waitFor(() => expect(status).toHaveBeenCalledWith('portal', 'support'));
});
