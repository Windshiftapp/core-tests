import { cleanup, render } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { getProxyTrust } from '../../api/diagnostics.js';
import ProxyTrustSection from './ProxyTrustSection.svelte';

vi.mock('../../api/diagnostics.js', () => ({ getProxyTrust: vi.fn() }));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

test('an upgraded installation with legacy trust shows the risk and the opt-in guidance', async () => {
  getProxyTrust.mockResolvedValue({
    status: 'vulnerable',
    use_proxy: true,
    proxy_auto_detected: true,
    trust_mode: 'legacy',
    affected: true,
    summary: 'Legacy proxy trust is active.',
    hint: 'Set PROXY_TRUST_MODE=strict and list confirmed proxies in ADDITIONAL_PROXIES.',
  });

  const { findByText, getByText, queryByText } = render(ProxyTrustSection);
  await findByText('Auto-detected');
  expect(getByText('Legacy')).toBeTruthy();
  expect(getByText('Legacy proxy trust is active.')).toBeTruthy();
  expect(getByText(/PROXY_TRUST_MODE=strict/)).toBeTruthy();
  expect(queryByText(/Proxy mode is disabled/)).toBeNull();
});
