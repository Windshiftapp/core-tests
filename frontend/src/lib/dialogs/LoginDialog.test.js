import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, test, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  clearError: vi.fn(),
  logout: vi.fn(),
  getPublicStatus: vi.fn(),
  initStatus: vi.fn(),
  startLogin: vi.fn(),
  login: vi.fn(),
  completePasskeyLogin: vi.fn(),
  performFidoLogin: vi.fn(),
  conditionalAvailable: vi.fn(),
}));

vi.mock('../stores/auth.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  const authStore = Object.assign(writable({ loading: false, error: null }), {
    clearError: mocks.clearError,
    login: mocks.login,
    completePasskeyLogin: mocks.completePasskeyLogin,
  });
  return {
    authStore,
  };
});

vi.mock('../stores/sso.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  const ssoStore = Object.assign(
    writable({
      enabled: true,
      providerName: 'Acme SSO',
      providers: [{ slug: 'acme', name: 'Acme SSO', provider_type: 'oidc' }],
      statusLoading: false,
    }),
    {
      initStatus: mocks.initStatus,
      checkForError: vi.fn().mockReturnValue(null),
      startLogin: mocks.startLogin,
    }
  );
  return {
    ssoStore,
  };
});

vi.mock('../api/auth.js', () => ({ auth: { logout: mocks.logout } }));
vi.mock('../api/admin.js', () => ({
  authPolicy: { getPublicStatus: mocks.getPublicStatus },
}));
vi.mock('../router.js', () => ({ navigate: vi.fn() }));
vi.mock('../utils/webauthn-utils.js', () => ({
  isWebAuthnSupported: vi.fn().mockReturnValue(true),
  isConditionalMediationAvailable: mocks.conditionalAvailable,
}));
vi.mock('../utils/loginUtils.js', () => ({
  deriveFidoError: (error) => error.message,
  performFidoLogin: mocks.performFidoLogin,
}));
vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key, params = {}) => {
    if (key === 'auth.staySignedIn') return 'Keep me signed in to Windshift for 30 days';
    if (key === 'auth.continueWith') return `Continue with ${params.provider}`;
    if (key === 'auth.passwordDisabled') return 'Password login is disabled';
    return key;
  },
}));

import { ssoStore } from '../stores/sso.svelte.js';
import { performFidoLogin } from '../utils/loginUtils.js';
import { hasUsedPasskeySignIn, rememberPasskeySignIn } from '../utils/passkeyPreference.js';
import LoginDialog from './LoginDialog.svelte';

beforeEach(() => {
  window.localStorage.clear();
  ssoStore.set({
    enabled: true,
    providerName: 'Acme SSO',
    providerType: 'oidc',
    providers: [{ slug: 'acme', name: 'Acme SSO', provider_type: 'oidc' }],
    statusLoading: false,
  });
  mocks.clearError.mockClear();
  mocks.logout.mockReset().mockResolvedValue({ success: true });
  mocks.startLogin.mockClear();
  mocks.login.mockReset().mockResolvedValue({ success: false });
  mocks.completePasskeyLogin.mockReset().mockResolvedValue(true);
  mocks.performFidoLogin.mockReset().mockResolvedValue({ success: true, user: { id: 1 } });
  mocks.conditionalAvailable.mockReset().mockResolvedValue(false);
  mocks.initStatus.mockReset().mockResolvedValue(undefined);
  mocks.getPublicStatus.mockReset().mockResolvedValue({
    hide_password_form: true,
    sso_enabled: true,
    passkey_required: false,
  });
});

function passwordPolicy(overrides = {}) {
  mocks.getPublicStatus.mockResolvedValue({
    hide_password_form: false,
    sso_enabled: false,
    passkey_required: false,
    password_first_required: false,
    ...overrides,
  });
}

async function renderPassword(props = {}) {
  const view = render(LoginDialog, { props: { isOpen: true, ...props } });
  await screen.findByTestId('login-password-form');
  return view;
}

describe('LoginDialog passkey and password contracts', () => {
  beforeEach(() => passwordPolicy());

  test.each(['input', 'change'])(
    'offers passkeys before username %s or blur, even with a password',
    async (event) => {
      await renderPassword();
      const passkey = screen.getByTestId('login-passkey');
      expect(passkey).toBeEnabled();
      const username = document.querySelector('#emailOrUsername');
      username.focus();
      await fireEvent[event](username, { target: { value: 'alice' } });
      await fireEvent.input(document.querySelector('#password'), { target: { value: 'secret' } });
      await fireEvent.click(passkey);
      expect(mocks.performFidoLogin).toHaveBeenCalledWith(
        'alice',
        false,
        expect.objectContaining({ signal: expect.any(AbortSignal) })
      );
      expect(mocks.login).not.toHaveBeenCalled();
    }
  );

  test('username Enter without a password starts passkey login once', async () => {
    await renderPassword();
    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    const event = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
    document.querySelector('#emailOrUsername').dispatchEvent(event);
    await waitFor(() => expect(mocks.performFidoLogin).toHaveBeenCalledTimes(1));
    expect(event.defaultPrevented).toBe(true);
    expect(mocks.login).not.toHaveBeenCalled();
  });

  test('password Enter validates and focuses the missing password with one announced error', async () => {
    await renderPassword();
    const username = document.querySelector('#emailOrUsername');
    const password = document.querySelector('#password');
    await fireEvent.input(username, { target: { value: 'alice' } });
    await fireEvent.keyDown(password, { key: 'Enter' });
    await waitFor(() => expect(password).toHaveFocus());
    expect(password).toHaveAttribute('aria-invalid', 'true');
    expect(password).toHaveAttribute('aria-describedby', 'login-validation-error');
    expect(screen.getByRole('alert')).toHaveAttribute('id', 'login-validation-error');
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    expect(mocks.performFidoLogin).not.toHaveBeenCalled();
  });

  test('invalid submission associates the username error and focuses it', async () => {
    await renderPassword();
    await fireEvent.submit(screen.getByTestId('login-password-form'));
    const username = document.querySelector('#emailOrUsername');
    await waitFor(() => expect(username).toHaveFocus());
    expect(username).toHaveAttribute('aria-invalid', 'true');
    expect(username).toHaveAttribute('aria-describedby', 'login-validation-error');
    expect(mocks.login).not.toHaveBeenCalled();
  });

  test('password visibility has a localized name and exposes its toggle state', async () => {
    await renderPassword();
    const toggle = screen.getByTestId('login-password-visibility');
    expect(toggle).toHaveAccessibleName('auth.showPassword');
    expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await fireEvent.click(toggle);
    expect(toggle).toHaveAccessibleName('auth.hidePassword');
    expect(toggle).toHaveAttribute('aria-pressed', 'true');
    expect(document.querySelector('#password')).toHaveAttribute('type', 'text');
  });

  test('a pending passkey locks credential edits and competing actions until failure', async () => {
    let reject;
    mocks.performFidoLogin.mockReturnValue(
      new Promise((_, fail) => {
        reject = fail;
      })
    );
    await renderPassword();
    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    await fireEvent.input(document.querySelector('#password'), { target: { value: 'secret' } });
    await fireEvent.click(screen.getByTestId('login-passkey'));
    expect(document.querySelector('#emailOrUsername')).toBeDisabled();
    expect(document.querySelector('#password')).toBeDisabled();
    expect(screen.getByTestId('login-submit')).toBeDisabled();
    expect(screen.getByTestId('login-sso')).toBeDisabled();
    await fireEvent.submit(screen.getByTestId('login-password-form'));
    expect(mocks.login).not.toHaveBeenCalled();
    reject(new Error('Passkey cancelled'));
    await waitFor(() => expect(screen.getByTestId('login-passkey')).toBeEnabled());
    expect(document.querySelector('#password')).toBeEnabled();
    expect(screen.getAllByRole('alert')).toHaveLength(1);
  });

  test('starting SSO locks password and passkey attempts until the redirect', async () => {
    await renderPassword();
    await fireEvent.click(screen.getByTestId('login-sso'));
    expect(screen.getByTestId('login-passkey')).toBeDisabled();
    expect(screen.getByTestId('login-submit')).toBeDisabled();
    await fireEvent.submit(screen.getByTestId('login-password-form'));
    expect(mocks.startLogin).toHaveBeenCalledExactlyOnceWith(false);
    expect(mocks.login).not.toHaveBeenCalled();
    expect(mocks.performFidoLogin).not.toHaveBeenCalled();
  });

  test('a failed SSO launch releases the login controls for another attempt', async () => {
    mocks.startLogin.mockImplementationOnce(() => {
      throw new Error('SSO launch failed');
    });
    await renderPassword();
    await fireEvent.click(screen.getByTestId('login-sso'));
    expect(screen.getByRole('alert')).toHaveTextContent('SSO launch failed');
    expect(screen.getByTestId('login-passkey')).toBeEnabled();
    expect(screen.getByTestId('login-submit')).toBeEnabled();
  });

  test('cancel aborts the credential request and ignores its late completion', async () => {
    let resolve;
    mocks.performFidoLogin.mockReturnValue(
      new Promise((done) => {
        resolve = done;
      })
    );
    const onsuccess = vi.fn();
    await renderPassword({ onsuccess });
    await fireEvent.click(screen.getByTestId('login-passkey'));
    const { signal } = mocks.performFidoLogin.mock.calls[0][2];
    await fireEvent.click(screen.getByTestId('login-cancel-passkey'));
    expect(signal.aborted).toBe(true);
    resolve({ success: true, user: { id: 1 } });
    await waitFor(() => expect(screen.getByTestId('login-passkey')).toBeEnabled());
    expect(mocks.completePasskeyLogin).not.toHaveBeenCalled();
    expect(onsuccess).not.toHaveBeenCalled();
  });

  test('teardown aborts a pending passkey and ignores its result', async () => {
    let resolve;
    mocks.performFidoLogin.mockReturnValue(
      new Promise((done) => {
        resolve = done;
      })
    );
    const onsuccess = vi.fn();
    const view = await renderPassword({ onsuccess });
    await fireEvent.click(screen.getByTestId('login-passkey'));
    const { signal } = mocks.performFidoLogin.mock.calls[0][2];
    view.unmount();
    expect(signal.aborted).toBe(true);
    resolve({ success: true, user: { id: 1 } });
    await Promise.resolve();
    expect(mocks.completePasskeyLogin).not.toHaveBeenCalled();
    expect(onsuccess).not.toHaveBeenCalled();
  });

  async function cancelSecondFactor({ timed = false } = {}) {
    passwordPolicy({ passkey_required: true, password_first_required: true });
    mocks.login.mockResolvedValue({ success: false, passkey_required: true, passkey_timeout_seconds: 300 });
    mocks.performFidoLogin.mockRejectedValueOnce(new DOMException('Dismissed', 'NotAllowedError'));
    await renderPassword();
    await fireEvent.input(document.querySelector('#emailOrUsername'), { target: { value: 'alice' } });
    await fireEvent.input(document.querySelector('#password'), { target: { value: 'secret' } });
    if (timed) vi.useFakeTimers();
    await fireEvent.submit(screen.getByTestId('login-password-form'));
    expect(mocks.performFidoLogin).toHaveBeenCalledOnce();
    expect(mocks.completePasskeyLogin).not.toHaveBeenCalled();
    expect(screen.queryByTestId('login-password-form')).toBeNull();
    return screen.getByTestId('login-retry-passkey');
  }

  test('retries a dismissed second factor without another password request', async () => {
    await fireEvent.click(await cancelSecondFactor());
    await waitFor(() => expect(mocks.completePasskeyLogin).toHaveBeenCalledOnce());
    expect(mocks.login).toHaveBeenCalledOnce();
    expect(mocks.performFidoLogin).toHaveBeenLastCalledWith('alice', false, expect.any(Object));
  });

  test('Back ends the restricted session and clears the password', async () => {
    await cancelSecondFactor();
    await fireEvent.click(screen.getByTestId('login-back-password'));
    expect(mocks.logout).toHaveBeenCalledOnce();
    expect(document.querySelector('#password')).toHaveValue('');
    expect(screen.queryByTestId('login-retry-passkey')).toBeNull();
  });

  test('denied verification returns to password login with an expiration message', async () => {
    const retry = await cancelSecondFactor();
    mocks.performFidoLogin.mockRejectedValueOnce(Object.assign(new Error('Unauthorized'), { status: 401 }));
    await fireEvent.click(retry);
    expect(screen.getByRole('alert')).toHaveTextContent('auth.sessionExpired');
    expect(document.querySelector('#password')).toHaveValue('');
    expect(mocks.completePasskeyLogin).not.toHaveBeenCalled();
  });

  test('expires the verification step even if the user never retries', async () => {
    try {
      await cancelSecondFactor({ timed: true });
      await vi.advanceTimersByTimeAsync(300000);
      expect(screen.getByRole('alert')).toHaveTextContent('auth.sessionExpired');
      expect(screen.queryByTestId('login-retry-passkey')).toBeNull();
      expect(document.querySelector('#password')).toHaveValue('');
      expect(mocks.completePasskeyLogin).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  test('password-first policy never offers standalone or conditional passkeys', async () => {
    passwordPolicy({ passkey_required: true, password_first_required: true });
    mocks.conditionalAvailable.mockResolvedValue(true);
    await renderPassword();
    expect(screen.queryByTestId('login-passkey')).not.toBeInTheDocument();
    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    await fireEvent.keyDown(document.querySelector('#emailOrUsername'), { key: 'Enter' });
    expect(mocks.performFidoLogin).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent('auth.passwordRequired');
  });

  test('hides the passkey option while no passkey is enrolled', async () => {
    passwordPolicy({ passkey_available: false });
    mocks.conditionalAvailable.mockResolvedValue(true);
    await renderPassword();
    expect(screen.queryByTestId('login-passkey')).not.toBeInTheDocument();
    expect(document.querySelector('#emailOrUsername')).toHaveAttribute('autocomplete', 'username');
    expect(mocks.performFidoLogin).not.toHaveBeenCalled();
    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    await fireEvent.keyDown(document.querySelector('#emailOrUsername'), { key: 'Enter' });
    expect(mocks.performFidoLogin).not.toHaveBeenCalled();
    expect(mocks.login).not.toHaveBeenCalled();
  });

  test('keeps the passkey call to action below the password until this browser has used one', async () => {
    await renderPassword();
    const passkey = screen.getByTestId('login-passkey');
    const submit = screen.getByTestId('login-submit');
    expect(
      submit.compareDocumentPosition(passkey) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });

  test('moves the passkey call to action above the password after a passkey sign-in here', async () => {
    rememberPasskeySignIn();
    await renderPassword();
    const passkey = screen.getByTestId('login-passkey');
    const password = document.querySelector('#password');
    expect(
      passkey.compareDocumentPosition(password) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });

  test('remembers this browser once a passkey sign-in succeeds', async () => {
    const onsuccess = vi.fn();
    await renderPassword({ onsuccess });
    expect(hasUsedPasskeySignIn()).toBe(false);
    await fireEvent.click(screen.getByTestId('login-passkey'));
    await waitFor(() => expect(onsuccess).toHaveBeenCalledTimes(1));
    expect(hasUsedPasskeySignIn()).toBe(true);
  });

  test('points at the password form when the passkey request finds no credential', async () => {
    const dismissed = new Error('NotAllowedError');
    dismissed.name = 'NotAllowedError';
    mocks.performFidoLogin.mockRejectedValue(dismissed);
    await renderPassword();
    await fireEvent.click(screen.getByTestId('login-passkey'));
    expect(await screen.findByRole('alert')).toHaveTextContent('auth.passkeyNotFound');
    expect(document.querySelector('#password')).toBeEnabled();
    expect(screen.getByTestId('login-submit')).toBeEnabled();
  });

  test('passkey-only without any enrolled passkey falls back to the password form', async () => {
    passwordPolicy({ passkey_required: true, passkey_available: false });
    mocks.login.mockResolvedValue({ success: true, enrollment_required: true });
    const { navigate } = await import('../router.js');
    await renderPassword();
    expect(screen.queryByTestId('login-passkey')).not.toBeInTheDocument();
    expect(screen.queryByTestId('login-enrollment')).not.toBeInTheDocument();
    expect(screen.getByTestId('login-submit')).toHaveTextContent('auth.signIn');
    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    await fireEvent.input(document.querySelector('#password'), { target: { value: 'secret' } });
    await fireEvent.submit(screen.getByTestId('login-password-form'));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/security?enroll=passkey'));
  });

  test('passkey-only makes passkeys primary and labels password as first enrollment', async () => {
    passwordPolicy({ passkey_required: true });
    mocks.login.mockResolvedValue({ success: true, enrollment_required: true });
    const { navigate } = await import('../router.js');
    render(LoginDialog, { props: { isOpen: true } });
    const passkey = await screen.findByTestId('login-passkey');
    expect(passkey).toHaveTextContent('auth.signInWithPasskey');
    expect(document.querySelector('#password')).not.toBeInTheDocument();
    await fireEvent.click(screen.getByTestId('login-enrollment'));
    expect(screen.getByTestId('login-submit')).toHaveTextContent('auth.enrollFirstPasskey');
    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    await fireEvent.input(document.querySelector('#password'), { target: { value: 'secret' } });
    await fireEvent.submit(screen.getByTestId('login-password-form'));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/security?enroll=passkey'));
  });

  test('conditional autofill is cancelled before an explicit passkey request', async () => {
    mocks.conditionalAvailable.mockResolvedValue(true);
    mocks.performFidoLogin.mockReturnValue(new Promise(() => {}));
    await renderPassword();
    await waitFor(() => expect(mocks.performFidoLogin).toHaveBeenCalledTimes(1));
    const [, , options] = mocks.performFidoLogin.mock.calls[0];
    expect(options.conditional).toBe(true);
    expect(document.querySelector('#emailOrUsername')).toHaveAttribute(
      'autocomplete',
      'username webauthn'
    );
    await fireEvent.click(screen.getByTestId('login-passkey'));
    expect(options.signal.aborted).toBe(true);
    expect(mocks.performFidoLogin).toHaveBeenCalledTimes(2);
    expect(mocks.performFidoLogin.mock.calls[1][2].conditional).not.toBe(true);
  });

  test('conditional autofill locks competing actions only after credential selection', async () => {
    mocks.conditionalAvailable.mockResolvedValue(true);
    let finish;
    mocks.performFidoLogin.mockReturnValue(
      new Promise((resolve) => {
        finish = resolve;
      })
    );
    const onsuccess = vi.fn();
    await renderPassword({ onsuccess });
    await waitFor(() => expect(mocks.performFidoLogin).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId('login-submit')).toBeEnabled();
    const options = mocks.performFidoLogin.mock.calls[0][2];
    options.onCredential();
    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeDisabled());
    expect(screen.queryByTestId('login-cancel-passkey')).not.toBeInTheDocument();
    finish({ success: true, user: { id: 1 } });
    await waitFor(() => expect(onsuccess).toHaveBeenCalledTimes(1));
    expect(mocks.completePasskeyLogin).toHaveBeenCalledExactlyOnceWith(
      { id: 1 },
      { signal: options.signal }
    );
  });
});

describe('LoginDialog SSO discovery recovery', () => {
  test('keeps SSO-only policy on repeated failure and restores providers after retry', async () => {
    ssoStore.set({ enabled: false, providers: [], statusLoading: false, statusError: 'offline' });
    render(LoginDialog, { props: { isOpen: true } });
    const retry = await screen.findByTestId('login-options-retry');
    expect(screen.getByRole('alert')).toHaveTextContent('auth.loginOptionsError');
    expect(screen.queryByTestId('login-password-form')).not.toBeInTheDocument();
    await fireEvent.click(retry);
    expect(screen.queryByTestId('login-password-form')).not.toBeInTheDocument();
    expect(await screen.findByTestId('login-options-retry')).toBeEnabled();
    mocks.initStatus.mockImplementation(async () => {
      ssoStore.set({
        enabled: true,
        providerName: 'Acme SSO',
        providers: [],
        statusLoading: false,
        statusError: null,
      });
    });
    await fireEvent.click(screen.getByTestId('login-options-retry'));
    expect(await screen.findByTestId('login-sso')).toBeEnabled();
    expect(screen.queryByTestId('login-options-retry')).not.toBeInTheDocument();
    expect(screen.queryByTestId('login-password-form')).not.toBeInTheDocument();
  });
});

describe('LoginDialog SSO remember-me', () => {
  test('does not offer standalone passkey login when a password is required first', async () => {
    ssoStore.set({ enabled: false, statusLoading: false, providers: [] });
    mocks.getPublicStatus.mockResolvedValue({
      hide_password_form: false,
      passkey_required: true,
      password_first_required: true,
    });
    render(LoginDialog, { props: { isOpen: true } });
    await screen.findByTestId('login-password-form');

    await fireEvent.input(document.querySelector('#emailOrUsername'), {
      target: { value: 'alice' },
    });
    await fireEvent.blur(document.querySelector('#emailOrUsername'));

    expect(screen.queryByTestId('login-passkey')).not.toBeInTheDocument();
    expect(performFidoLogin).not.toHaveBeenCalled();
  });
  test('gives each GitHub provider a unique icon selector and its own login action', async () => {
    ssoStore.set({
      enabled: true,
      providers: [
        { slug: 'github-company', name: 'Company GitHub', provider_type: 'github' },
        { slug: 'github-community', name: 'Community GitHub', provider_type: 'github' },
      ],
      statusLoading: false,
    });
    const view = render(LoginDialog, { props: { isOpen: true } });
    const company = await screen.findByTestId('login-sso-github-company');
    expect(screen.getByTestId('login-github-icon-github-company')).toBeInTheDocument();
    expect(screen.getByTestId('login-github-icon-github-community')).toBeInTheDocument();
    expect(screen.queryByTestId('login-github-icon')).not.toBeInTheDocument();
    await fireEvent.click(company);
    expect(mocks.startLogin).toHaveBeenLastCalledWith('github-company', 'github', false);
    view.unmount();
    render(LoginDialog, { props: { isOpen: true } });
    await fireEvent.click(await screen.findByTestId('login-sso-github-community'));
    expect(mocks.startLogin).toHaveBeenLastCalledWith('github-community', 'github', false);
  });

  test('styles a single GitHub provider with its icon and forwards remember-me', async () => {
    ssoStore.set({
      enabled: true,
      providerName: 'GitHub',
      providerType: 'github',
      providers: [{ slug: 'github', name: 'GitHub', provider_type: 'github' }],
      statusLoading: false,
    });
    render(LoginDialog, { props: { isOpen: true } });
    const button = await screen.findByTestId('login-sso');
    expect(button).toHaveTextContent('Continue with GitHub');
    expect(button).toHaveClass('github-login');
    expect(screen.getByTestId('login-github-icon')).toBeInTheDocument();
    await fireEvent.click(screen.getByTestId('login-remember-me'));
    await fireEvent.click(button);
    expect(mocks.startLogin).toHaveBeenCalledExactlyOnceWith(true);
  });

  test('shows distinct GitHub and OIDC buttons and routes to the selected provider', async () => {
    ssoStore.set({
      enabled: true,
      providers: [
        { slug: 'acme', name: 'Acme SSO', provider_type: 'oidc' },
        { slug: 'github', name: 'GitHub', provider_type: 'github' },
      ],
      statusLoading: false,
    });
    render(LoginDialog, { props: { isOpen: true } });
    const github = await screen.findByTestId('login-sso-github');
    expect(github).toHaveTextContent('Continue with GitHub');
    expect(github).toHaveClass('github-login');
    expect(screen.getByTestId('login-sso-acme')).not.toHaveClass('github-login');
    await fireEvent.click(github);
    expect(mocks.startLogin).toHaveBeenCalledExactlyOnceWith('github', 'github', false);
  });

  test('keeps the password form unavailable until login options finish loading', async () => {
    let resolvePolicy;
    let resolveSSO;
    mocks.getPublicStatus.mockReturnValue(
      new Promise((resolve) => {
        resolvePolicy = resolve;
      })
    );
    mocks.initStatus.mockReturnValue(
      new Promise((resolve) => {
        resolveSSO = resolve;
      })
    );

    render(LoginDialog, { props: { isOpen: true } });

    expect(screen.getByTestId('login-options-loading')).toBeInTheDocument();
    expect(document.querySelector('#password')).not.toBeInTheDocument();

    resolvePolicy({
      hide_password_form: false,
      sso_enabled: false,
      passkey_required: false,
    });
    resolveSSO();

    await waitFor(() => expect(screen.getByTestId('login-password-form')).toBeInTheDocument());
  });

  test('shows the 30-day choice before SSO and forwards it in SSO-only mode', async () => {
    render(LoginDialog, { props: { isOpen: true } });

    const rememberMe = await screen.findByRole('checkbox', {
      name: 'Keep me signed in to Windshift for 30 days',
    });
    const ssoButton = screen.getByRole('button', { name: 'Continue with Acme SSO' });

    expect(
      rememberMe.compareDocumentPosition(ssoButton) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    await waitFor(() => expect(screen.getByText('Password login is disabled')).toBeInTheDocument());

    await fireEvent.click(rememberMe);
    await fireEvent.click(ssoButton);

    expect(mocks.startLogin).toHaveBeenCalledWith(true);
  });
});
