import { render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, it, vi } from 'vitest';

const { experience } = vi.hoisted(() => ({ experience: vi.fn() }));
vi.mock('../api/portalBoards.js', () => ({ portalBoards: { experience } }));
vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  return { currentRoute: writable({}), navigate: vi.fn() };
});
vi.mock('../layout/Portal.svelte', async () => ({
  default: (await import('./test-fixtures/PortalExperienceModuleStub.svelte')).default,
}));
vi.mock('./CompactPortal.svelte', async () => ({
  default: (await import('./test-fixtures/PortalExperienceModuleStub.svelte')).default,
}));

import { currentRoute } from '../router.js';
import PortalExperience from './PortalExperience.svelte';

beforeEach(() => {
  vi.resetAllMocks();
  currentRoute.set({ path: '/portal/restricted', params: { slug: 'restricted' }, query: {} });
});

it('renders the portal shell for a restricted experience without a login gate', async () => {
  experience.mockResolvedValue({ slug: 'restricted', presentation: 'classic', boards: [], authenticated: false });
  render(PortalExperience);
  expect(await screen.findByTestId('portal-experience-module')).toHaveTextContent('restricted');
  expect(experience).toHaveBeenCalledExactlyOnceWith('restricted', expect.anything());
  expect(screen.queryByTestId('customer-login')).not.toBeInTheDocument();
});

it('renders the compact portal when the experience says so', async () => {
  experience.mockResolvedValue({ slug: 'compact', presentation: 'compact', boards: [] });
  render(PortalExperience);
  expect(await screen.findByTestId('portal-experience-module')).toHaveTextContent('compact');
});

it('shows an error instead of a login prompt when the experience fails', async () => {
  experience.mockRejectedValue(
    Object.assign(new Error('Insufficient permissions'), { status: 403 })
  );
  render(PortalExperience);
  expect(await screen.findByText('Insufficient permissions')).toBeVisible();
  expect(screen.queryByTestId('customer-login')).not.toBeInTheDocument();
  expect(screen.queryByTestId('portal-experience-module')).not.toBeInTheDocument();
});

it('keeps emailed verification reachable without a protected experience response', async () => {
  currentRoute.set({
    path: '/portal/restricted/verify',
    params: { slug: 'restricted' },
    query: {},
  });
  render(PortalExperience);
  expect(await screen.findByTestId('portal-experience-module')).toHaveTextContent('verification');
  expect(experience).not.toHaveBeenCalled();
});

it('ignores a stale experience response after changing portals', async () => {
  let resolveFirst;
  experience.mockReturnValueOnce(
    new Promise((resolve) => {
      resolveFirst = resolve;
    })
  );
  experience.mockResolvedValueOnce({ slug: 'other', presentation: 'compact' });
  render(PortalExperience);
  await waitFor(() => expect(experience).toHaveBeenCalledTimes(1));
  currentRoute.set({ path: '/portal/other', params: { slug: 'other' }, query: {} });
  expect(await screen.findByTestId('portal-experience-module')).toHaveTextContent('other');
  resolveFirst({ slug: 'restricted', presentation: 'classic' });
  await waitFor(() =>
    expect(screen.getByTestId('portal-experience-module')).toHaveTextContent('other')
  );
});
