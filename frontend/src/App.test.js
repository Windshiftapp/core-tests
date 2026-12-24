import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
// Compile lazy-view test stubs before UI assertions start their deadlines.
import './test-fixtures/AppReadyStub.svelte';
import './test-fixtures/AppDialogStub.svelte';

vi.mock('./lib/router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ view: 'mobile-my-work', path: '/m', params: {} }),
    initRouter: vi.fn(),
    isMobileRoute: vi.fn((view) => String(view).startsWith('mobile-')),
    navigate: vi.fn(),
  };
});

vi.mock('./lib/stores/auth.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  const authStore = writable({
    isAuthenticated: false,
    loading: false,
    currentUser: null,
  });
  authStore.init = vi.fn();
  Object.defineProperty(authStore, 'currentUser', {
    get: () => null,
  });
  return {
    authStore,
  };
});

vi.mock('./lib/stores/moduleSettings.js', () => ({
  moduleSettings: { ensureLoaded: vi.fn().mockResolvedValue(undefined), reload: vi.fn() },
}));

vi.mock('./lib/api/admin.js', () => ({
  setup: { getStatus: vi.fn() },
  themes: { getActive: vi.fn() },
}));

vi.mock('./lib/stores/theme.svelte.js', () => ({
  themeStore: {
    resolvedTheme: 'light',
    init: vi.fn(),
    setActiveTheme: vi.fn(),
  },
}));

vi.mock('./lib/stores/brand.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  brandStore: {
    siteTitle: 'Test instance',
    load: vi.fn().mockResolvedValue(undefined),
  },
}));

vi.mock('./lib/stores/i18n.svelte.js', () => ({
  t: vi.fn(
    (key) =>
      ({
        'common.loading': 'Loading...',
        'common.loadingSlow': 'This can take a moment on a slow connection.',
        'common.retry': 'Retry',
        'common.skipToMainContent': 'Skip to main content',
        'errors.failedToLoad': 'Failed to load',
        'errors.NETWORK_ERROR': 'Network error. Please check your connection.',
        'errors.TIMEOUT': 'The request timed out. Please try again.',
      })[key] ?? key
  ),
  i18n: {
    locale: 'en',
    direction: 'ltr',
    init: vi.fn().mockResolvedValue(undefined),
    setLocale: vi.fn(),
  },
  SUPPORTED_LOCALES: [{ code: 'en' }],
}));

vi.mock('./lib/services/authenticatedShellUI.js', () => ({
  loadAuthenticatedShellUI: vi.fn().mockResolvedValue(true),
  resetAuthenticatedShellUILoad: vi.fn(),
}));

vi.mock('./lib/mobile/MobileShell.svelte', async () => ({
  default: (await import('./test-fixtures/AppReadyStub.svelte')).default,
}));

vi.mock('./lib/dialogs/LoginDialog.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/pages/WelcomeAssistant.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/layout/Portal.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/features/forms/PublicFormPage.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/pages/SetPassword.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/pages/MainApp.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/pages/Security.svelte', async () => ({
  default: (await import('./test-fixtures/AppReadyStub.svelte')).default,
}));
vi.mock('./lib/pages/PublicBoard.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));
vi.mock('./lib/features/pages/PagePrintView.svelte', async () => ({
  default: (await import('./test-fixtures/AppDialogStub.svelte')).default,
}));

import App from './App.svelte';
import { setup, themes } from './lib/api/admin.js';
import { currentRoute, navigate } from './lib/router.js';
import { loadAuthenticatedShellUI } from './lib/services/authenticatedShellUI.js';
import { authStore } from './lib/stores/auth.svelte.js';
import { brandStore } from './lib/stores/brand.svelte.js';
import { i18n, t } from './lib/stores/i18n.svelte.js';
import { themeStore } from './lib/stores/theme.svelte.js';

const authenticatedState = {
  isAuthenticated: true,
  loading: false,
  currentUser: { id: 1, language: 'en' },
};

describe('App startup recovery', () => {
  let originalTitle;

  beforeEach(() => {
    originalTitle = document.title;
    currentRoute.set({ view: 'mobile-my-work', path: '/m', params: {} });
    loadAuthenticatedShellUI.mockReset().mockResolvedValue(true);
    authStore.set({ isAuthenticated: false, loading: false, currentUser: null });
    authStore.init.mockReset().mockImplementation(async () => {
      authStore.set(authenticatedState);
      return { status: 'authenticated' };
    });
    setup.getStatus.mockReset().mockResolvedValue({ setup_completed: true });
    themes.getActive.mockReset().mockResolvedValue({});
    themeStore.init.mockClear();
    themeStore.setActiveTheme.mockClear();
    i18n.init.mockReset().mockResolvedValue(undefined);
    t.mockReset();
    brandStore.load.mockReset().mockResolvedValue(undefined);
  });

  afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = '';
    document.title = originalTitle;
  });

  it('renders required enrollment on a deep link without requesting protected shell data', async () => {
    currentRoute.set({ view: 'security', path: '/security', params: {}, query: {} });
    authStore.init.mockImplementation(async () => {
      authStore.set({
        ...authenticatedState,
        session: { enrollment_required: true, auth_pending_type: 'passkey_enrollment' },
      });
      return { status: 'authenticated' };
    });
    loadAuthenticatedShellUI.mockResolvedValue(false);

    render(App);

    expect(await screen.findByTestId('app-shell-ready')).toBeInTheDocument();
    expect(loadAuthenticatedShellUI).not.toHaveBeenCalled();
    expect(themes.getActive).not.toHaveBeenCalled();
    expect(screen.queryByTestId('shell-bootstrap-error')).not.toBeInTheDocument();
  });

  it('shows the branded loader centered in the viewport during startup', () => {
    i18n.init.mockReturnValue(new Promise(() => {}));

    render(App);

    const loader = screen.getByTestId('branded-loader');
    expect(loader).toHaveClass('min-h-dvh');
    expect(within(loader).getByTestId('branded-loader-logo')).toHaveAttribute(
      'src',
      'windshift-3.svg'
    );
    expect(within(loader).getByText('Loading...')).toBeInTheDocument();
  });

  it('renders the authenticated shell without waiting for theme loading', async () => {
    themes.getActive.mockReturnValue(new Promise(() => {}));

    render(App);

    expect(await screen.findByTestId('app-shell-ready')).toBeInTheDocument();
    expect(themes.getActive).toHaveBeenCalledWith({ timeout: 10_000 });
  });

  it('loads the active theme after an interactive login', async () => {
    const activeTheme = {
      nav_background_color_light: '#112233',
      nav_text_color_light: '#fefefe',
      nav_background_color_dark: '#010203',
      nav_text_color_dark: '#eeeeee',
    };
    authStore.init.mockResolvedValue({ status: 'unauthenticated' });
    themes.getActive.mockResolvedValue(activeTheme);

    render(App);

    expect(await screen.findByTestId('dialog-stub')).toBeInTheDocument();
    expect(themes.getActive).not.toHaveBeenCalled();

    authStore.set(authenticatedState);

    await waitFor(() => expect(themes.getActive).toHaveBeenCalledWith({ timeout: 10_000 }));
    expect(themeStore.setActiveTheme).toHaveBeenLastCalledWith(activeTheme);
  });

  it('consumes the login return path when auth publishes before the dialog callback', async () => {
    const previousURL = window.location.href;
    navigate.mockClear();
    window.history.replaceState(null, '', '/login?return_to=%2Fforms%2Fsupport%2F7');
    currentRoute.set({ view: 'login', path: '/login', params: {} });
    authStore.init.mockResolvedValue({ status: 'unauthenticated' });
    try {
      render(App);
      await screen.findByTestId('dialog-stub');
      authStore.set(authenticatedState);
      await waitFor(() => expect(navigate).toHaveBeenCalledWith('/forms/support/7'));
    } finally {
      window.history.replaceState(null, '', previousURL);
    }
  });

  it('ignores an authenticated theme response that arrives after logout', async () => {
    const activeTheme = {
      nav_background_color_light: '#112233',
      nav_text_color_light: '#fefefe',
      nav_background_color_dark: '#010203',
      nav_text_color_dark: '#eeeeee',
    };
    let resolveTheme;
    const themeRequest = new Promise((resolve) => {
      resolveTheme = resolve;
    });
    themes.getActive.mockReturnValue(themeRequest);

    render(App);

    expect(await screen.findByTestId('app-shell-ready')).toBeInTheDocument();
    await waitFor(() => expect(themes.getActive).toHaveBeenCalledOnce());

    authStore.set({ isAuthenticated: false, loading: false, currentUser: null });
    await waitFor(() =>
      expect(themeStore.setActiveTheme).toHaveBeenLastCalledWith(
        expect.objectContaining({ nav_background_color_light: '#ffffff' })
      )
    );

    resolveTheme(activeTheme);
    await themeRequest;
    await Promise.resolve();

    expect(themeStore.setActiveTheme).not.toHaveBeenCalledWith(activeTheme);
  });

  it('shows a connection error and retries bootstrap in place', async () => {
    setup.getStatus
      .mockRejectedValueOnce(Object.assign(new Error('offline'), { code: 'NETWORK_ERROR' }))
      .mockResolvedValueOnce({ setup_completed: true });

    render(App);

    expect(await screen.findByTestId('startup-error')).toHaveTextContent(
      'Network error. Please check your connection.'
    );
    await fireEvent.click(screen.getByTestId('startup-retry'));

    await waitFor(() => expect(screen.getByTestId('app-shell-ready')).toBeInTheDocument());
    expect(setup.getStatus).toHaveBeenCalledTimes(2);
  });

  it('times out a stalled locale chunk instead of loading forever', async () => {
    vi.useFakeTimers();
    i18n.init.mockReturnValue(new Promise(() => {}));

    render(App);
    await vi.advanceTimersByTimeAsync(10_000);

    expect(screen.getByTestId('startup-error')).toHaveTextContent(
      'The request timed out. Please try again.'
    );
    // Setup status is independent of the locale catalog and is requested in
    // parallel, so it is already in flight when the locale deadline expires.
    expect(setup.getStatus).toHaveBeenCalled();
  });

  it('checks setup status while the locale catalog is still loading', async () => {
    let resolveLocale;
    i18n.init.mockReturnValue(
      new Promise((resolve) => {
        resolveLocale = resolve;
      })
    );

    render(App);

    await waitFor(() => expect(setup.getStatus).toHaveBeenCalled());
    expect(loadAuthenticatedShellUI).not.toHaveBeenCalled();

    resolveLocale();
    expect(await screen.findByTestId('app-shell-ready')).toBeInTheDocument();
  });

  it.each(['before', 'after'])(
    'applies startup copy when locale loads %s a setup failure',
    async (order) => {
      let resolveLocale;
      let rejectSetup;
      i18n.init.mockReturnValue(
        new Promise((resolve) => {
          resolveLocale = resolve;
        })
      );
      setup.getStatus.mockReturnValue(
        new Promise((_, reject) => {
          rejectSetup = reject;
        })
      );
      t.mockImplementation(
        (key) =>
          ({
            'common.loading': 'Wird geladen...',
            'common.retry': 'Erneut versuchen',
            'errors.NETWORK_ERROR': 'Netzwerkfehler',
          })[key] ?? key
      );

      render(App);
      await waitFor(() => expect(setup.getStatus).toHaveBeenCalledOnce());

      if (order === 'before') {
        resolveLocale();
        await waitFor(() =>
          expect(screen.getByTestId('branded-loader')).toHaveTextContent('Wird geladen...')
        );
      }
      rejectSetup(Object.assign(new Error('offline'), { code: 'NETWORK_ERROR' }));
      await screen.findByTestId('startup-error');
      if (order === 'after') {
        expect(screen.getByTestId('startup-retry')).toHaveTextContent('Retry');
        resolveLocale();
      }

      await waitFor(() =>
        expect(screen.getByTestId('startup-error')).toHaveTextContent('Netzwerkfehler')
      );
      expect(screen.getByTestId('startup-retry')).toHaveTextContent('Erneut versuchen');
      expect(document.title).toBe('Test instance');
      expect(authStore.init).not.toHaveBeenCalled();
    }
  );

  it('waits for locale and branding before showing the setup wizard', async () => {
    let resolveLocale;
    let resolveBranding;
    i18n.init.mockReturnValue(
      new Promise((resolve) => {
        resolveLocale = resolve;
      })
    );
    brandStore.load.mockReturnValue(
      new Promise((resolve) => {
        resolveBranding = resolve;
      })
    );
    setup.getStatus.mockResolvedValue({ setup_completed: false });

    render(App);
    await waitFor(() => expect(setup.getStatus).toHaveBeenCalledOnce());
    expect(brandStore.load).toHaveBeenCalledOnce();
    expect(screen.queryByTestId('dialog-stub')).not.toBeInTheDocument();

    resolveLocale();
    await i18n.init.mock.results[0].value;
    expect(screen.queryByTestId('dialog-stub')).not.toBeInTheDocument();
    resolveBranding();

    expect(await screen.findByTestId('dialog-stub')).toBeInTheDocument();
    expect(authStore.init).not.toHaveBeenCalled();
    expect(loadAuthenticatedShellUI).not.toHaveBeenCalled();
  });
});
