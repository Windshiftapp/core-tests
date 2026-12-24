import { afterEach, describe, expect, test, vi } from 'vitest';
import {
  authenticateWithCredential,
  isConditionalMediationAvailable,
  isWebAuthnSupported,
} from './webauthn-utils.js';

afterEach(() => vi.unstubAllGlobals());

describe('passkey browser capabilities', () => {
  test('explicit login remains available without optional conditional/platform probes', async () => {
    vi.stubGlobal('PublicKeyCredential', class {});
    vi.stubGlobal('navigator', { credentials: { get: vi.fn(), create: vi.fn() } });
    expect(isWebAuthnSupported()).toBe(true);
    expect(await isConditionalMediationAvailable()).toBe(false);
  });

  test('passes the abort signal and conditional mediation to the browser', async () => {
    vi.stubGlobal('PublicKeyCredential', class {});
    const get = vi.fn().mockRejectedValue(new DOMException('Cancelled', 'AbortError'));
    vi.stubGlobal('navigator', { credentials: { get, create: vi.fn() } });
    const controller = new AbortController();
    await expect(
      authenticateWithCredential({ challenge: 'YQ' }, true, controller.signal)
    ).rejects.toMatchObject({ name: 'AbortError' });
    expect(get).toHaveBeenCalledExactlyOnceWith({
      publicKey: { challenge: new Uint8Array([97]).buffer },
      mediation: 'conditional',
      signal: controller.signal,
    });
  });
});
