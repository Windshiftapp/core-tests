import { get } from 'svelte/store';
import { beforeEach, expect, test, vi } from 'vitest';

vi.mock('../api/auth.js', () => ({ auth: { login: vi.fn(), getCurrentUser: vi.fn() } }));
vi.mock('../api/core.js', () => ({ setAPIRequestSessionKey: vi.fn() }));
vi.mock('../api/workspaces.js', () => ({ workspaces: { getOrCreatePersonal: vi.fn() } }));

import { auth } from '../api/auth.js';
import { authStore } from './auth.svelte.js';

beforeEach(() => {
  vi.resetAllMocks();
  authStore.clearAuth();
  authStore.clearError();
});

test('cancelled password login cannot publish a late authenticated result', async () => {
  let finish;
  auth.login.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    })
  );
  const controller = new AbortController();
  const pending = authStore.login(
    { email_or_username: 'alice', password: 'secret' },
    { signal: controller.signal }
  );
  controller.abort();
  finish({ success: true, user: { id: '1' } });

  expect(await pending).toEqual({ success: false });
  expect(auth.getCurrentUser).not.toHaveBeenCalled();
  expect(get(authStore)).toMatchObject({
    isAuthenticated: false,
    user: null,
    session: null,
    loading: false,
    error: null,
  });
});

test('cancelled passkey session confirmation cannot publish a late authenticated result', async () => {
  let finish;
  auth.getCurrentUser.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    })
  );
  const controller = new AbortController();
  const pending = authStore.completePasskeyLogin({ id: '1' }, { signal: controller.signal });
  controller.abort();
  finish({ user: { id: '1' }, session: { id: 'session' } });

  await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
  expect(get(authStore)).toMatchObject({
    isAuthenticated: false,
    user: null,
    session: null,
    loading: false,
    error: null,
  });
});
