import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';

const listPacks = vi.hoisted(() => vi.fn());
const applyPack = vi.hoisted(() => vi.fn());
const verifyPack = vi.hoisted(() => vi.fn());

vi.mock('../api/packs.js', () => ({
  packs: { list: listPacks, apply: applyPack, verify: verifyPack },
}));

vi.mock('../stores/workspaces.svelte.js', async () => {
  const { writable: writableStore } = await import('svelte/store');
  return {
    workspacesStore: Object.assign(
          writableStore({ regularWorkspaces: [{ id: 4, name: 'Support', key: 'SUP' }] }),
          { load: vi.fn(), reload: vi.fn() },
        ),
  };
});

vi.mock('../stores/i18n.svelte.js', () => ({
  i18n: { locale: 'en', getLocale: () => 'en' },
  t: (key) => key,
}));

vi.mock('../stores/toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  errorToast: vi.fn(),
  successToast: vi.fn(),
}));

import PackManager from './PackManager.svelte';
import { packs } from '../api/packs.js';

afterEach(() => {
  document.body.innerHTML = '';
  vi.clearAllMocks();
});

describe('PackManager', () => {
  test('lists the built-in packs with version, description and content badge', async () => {
    listPacks.mockResolvedValue([
      {
        name: 'helpdesk',
        version: '1.0.0',
        description: 'Support',
        has_content: true,
        plugins: ['zammad'],
      },
      {
        name: 'blank',
        version: '1.0.0',
        description: '',
        has_content: false,
        plugins: [],
      },
    ]);

    render(PackManager);

    const row = await screen.findByTestId('pack-row-helpdesk');
    expect(row).toHaveTextContent('helpdesk');
    expect(row).toHaveTextContent('1.0.0');
    expect(row).toHaveTextContent('Support');
    expect(row).toHaveTextContent('settings.featurePacks.content');
    expect(row).toHaveTextContent('zammad');

    // Packs are applied while creating a workspace (CreateModal), so the
    // catalog screen never calls the apply or verify endpoints.
    expect(screen.getByTestId('pack-row-blank')).toHaveTextContent(
      'settings.featurePacks.noContent'
    );
    expect(applyPack).not.toHaveBeenCalled();
    expect(verifyPack).not.toHaveBeenCalled();
  });

  test('renders an empty state when the server ships no packs', async () => {
    listPacks.mockResolvedValue([]);

    render(PackManager);

    expect(await screen.findByText('settings.featurePacks.empty')).toBeInTheDocument();
  });

  test('reports a catalog load failure', async () => {
    listPacks.mockRejectedValue(new Error('offline'));

    render(PackManager);

    const error = await screen.findByTestId('pack-load-error');
    expect(error).toHaveTextContent('settings.featurePacks.loadFailed');
  });
});
