import { afterEach, describe, expect, test, vi } from 'vitest';

vi.mock('../api/auth.js', () => ({
  auth: { startFIDOLogin: vi.fn(), completeFIDOLogin: vi.fn() },
}));
vi.mock('./webauthn-utils.js', () => ({
  authenticateWithCredential: vi.fn(),
  getWebAuthnErrorMessage: (error) => error.message,
}));

import { auth } from '../api/auth.js';
import { performFidoLogin } from './loginUtils.js';
import { authenticateWithCredential } from './webauthn-utils.js';

afterEach(() => vi.resetAllMocks());

describe('passkey login ceremony', () => {
  test.each(['', ' alice '])(
    'supports discoverable and username-based login (%j)',
    async (identifier) => {
      const controller = new AbortController();
      const onCredential = vi.fn();
      auth.startFIDOLogin.mockResolvedValue({
        publicKey: { challenge: 'challenge' },
        sessionId: 'session',
      });
      authenticateWithCredential.mockResolvedValue({
        id: 'credential',
        response: { userHandle: 'Mg' },
      });
      auth.completeFIDOLogin.mockResolvedValue({ status: 'success', user: { id: 2 } });

      const result = await performFidoLogin(identifier, true, {
        signal: controller.signal,
        conditional: true,
        onCredential,
      });

      expect(auth.startFIDOLogin).toHaveBeenCalledExactlyOnceWith(identifier.trim(), {
        signal: controller.signal,
      });
      expect(authenticateWithCredential).toHaveBeenCalledExactlyOnceWith(
        { challenge: 'challenge' },
        true,
        controller.signal
      );
      expect(onCredential).toHaveBeenCalledTimes(1);
      expect(auth.completeFIDOLogin).toHaveBeenCalledExactlyOnceWith(
        {
          sessionId: 'session',
          response: { id: 'credential', response: { userHandle: 'Mg' } },
          remember_me: true,
        },
        { signal: controller.signal }
      );
      expect(result).toEqual({ status: 'success', user: { id: 2 } });
    }
  );

  test('does not commit a credential returned after cancellation', async () => {
    const controller = new AbortController();
    auth.startFIDOLogin.mockResolvedValue({
      publicKey: { challenge: 'challenge' },
      sessionId: 'session',
    });
    authenticateWithCredential.mockImplementation(async () => {
      controller.abort();
      return { id: 'credential' };
    });

    await expect(performFidoLogin('', false, { signal: controller.signal })).rejects.toMatchObject({
      name: 'AbortError',
    });
    expect(auth.completeFIDOLogin).not.toHaveBeenCalled();
  });

  test('does not commit if another authentication method owns the attempt', async () => {
    auth.startFIDOLogin.mockResolvedValue({
      publicKey: { challenge: 'challenge' },
      sessionId: 'session',
    });
    authenticateWithCredential.mockResolvedValue({ id: 'credential' });
    await expect(
      performFidoLogin('', false, {
        onCredential: () => {
          throw new DOMException('Cancelled', 'AbortError');
        },
      })
    ).rejects.toMatchObject({ name: 'AbortError' });
    expect(auth.completeFIDOLogin).not.toHaveBeenCalled();
  });

  test('conditional login uses the remember-me choice at credential selection', async () => {
    auth.startFIDOLogin.mockResolvedValue({
      publicKey: { challenge: 'challenge' },
      sessionId: 'session',
    });
    authenticateWithCredential.mockResolvedValue({ id: 'credential' });
    await performFidoLogin('', false, { conditional: true, getRememberMe: () => true });
    expect(auth.completeFIDOLogin.mock.calls[0][0]).toEqual({
      sessionId: 'session',
      response: { id: 'credential' },
      remember_me: true,
    });
  });
});
