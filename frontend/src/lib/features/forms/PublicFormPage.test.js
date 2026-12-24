import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('runed', () => ({ useResizeObserver: vi.fn() }));
vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ path: '/forms/support', params: { slug: 'support' }, query: {} }),
    navigate: vi.fn(),
  };
});
vi.mock('./publicFormData.js', () => ({
  loadPublicFormBootstrap: vi.fn(),
}));
vi.mock('./FormRenderer.svelte', () => import('./PublicFormRendererStub.svelte'));

const { currentRoute, navigate } = await import('../../router.js');
const { loadPublicFormBootstrap } = await import('./publicFormData.js');
const { default: PublicFormPage } = await import('./PublicFormPage.svelte');

function setRoute(path, params) {
  currentRoute.set({ path, params, query: {} });
}

const twoForms = {
  channel: { name: 'Support', theme: 'light' },
  forms: [
    { id: 1, name: 'First form', config: {} },
    { id: 2, name: 'Second form', config: {} },
  ],
};

beforeEach(() => {
  navigate.mockClear();
  loadPublicFormBootstrap.mockReset();
  setRoute('/forms/support', { slug: 'support' });
});

afterEach(cleanup);

describe('PublicFormPage selection ownership', () => {
  it('navigates without mirroring the selection and follows the route back', async () => {
    loadPublicFormBootstrap.mockResolvedValue(twoForms);
    render(PublicFormPage);

    await fireEvent.click(await screen.findByTestId('public-form-option-2'));
    expect(navigate).toHaveBeenCalledWith('/forms/support/2');
    // The route has not changed yet, so the list must still be the source.
    expect(screen.queryByTestId('public-form-renderer')).not.toBeInTheDocument();

    setRoute('/forms/support/2', { slug: 'support', formId: '2' });
    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '2')
    );
    expect(screen.getByTestId('public-form-title')).toHaveTextContent('Second form');

    setRoute('/forms/support/1', { slug: 'support', formId: '1' });
    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '1')
    );
    expect(screen.getByTestId('public-form-title')).toHaveTextContent('First form');

    setRoute('/forms/support', { slug: 'support' });
    expect(await screen.findByTestId('public-form-option-2')).toBeVisible();
    setRoute('/forms/support/2', { slug: 'support', formId: '2' });
    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '2')
    );
  });

  it('reuses one channel load while form routes change', async () => {
    loadPublicFormBootstrap.mockResolvedValue(twoForms);
    setRoute('/forms/support/1', { slug: 'support', formId: '1' });
    render(PublicFormPage);

    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '1')
    );
    setRoute('/forms/support/2', { slug: 'support', formId: '2' });
    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '2')
    );

    expect(loadPublicFormBootstrap).toHaveBeenCalledTimes(1);
  });

  it('renders a sole-form channel at the channel URL with its bootstrap detail', async () => {
    loadPublicFormBootstrap.mockResolvedValue({
      channel: { name: 'Support', theme: 'light' },
      forms: [{ id: 7, name: 'Only form', config: {} }],
      form_detail: { form_id: 7, fields: [] },
    });
    render(PublicFormPage);

    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '7')
    );
    expect(screen.getByTestId('public-form-renderer')).toHaveAttribute(
      'data-detail-form-id',
      '7'
    );
  });

  it('shows the not-found state for an invalid or unknown form id', async () => {
    loadPublicFormBootstrap.mockResolvedValue(twoForms);
    setRoute('/forms/support/not-a-number', { slug: 'support', formId: 'not-a-number' });
    render(PublicFormPage);

    expect(await screen.findByText('Form not found')).toBeVisible();
    expect(screen.queryByTestId('public-form-renderer')).not.toBeInTheDocument();

    setRoute('/forms/support/99', { slug: 'support', formId: '99' });
    expect(await screen.findByText('Form not found')).toBeVisible();
  });

  it('retries a failed channel load on the next same-channel navigation', async () => {
    loadPublicFormBootstrap
      .mockRejectedValueOnce(new Error('Registry unavailable'))
      .mockResolvedValueOnce(twoForms);
    setRoute('/forms/support/1', { slug: 'support', formId: '1' });
    render(PublicFormPage);

    expect(await screen.findByText('Registry unavailable')).toBeVisible();

    setRoute('/forms/support/2', { slug: 'support', formId: '2' });
    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '2')
    );
    expect(loadPublicFormBootstrap).toHaveBeenCalledTimes(2);
  });

  it('never seeds detail from an earlier route after rapid navigation', async () => {
    loadPublicFormBootstrap.mockResolvedValue({
      ...twoForms,
      form_detail: { form_id: 1, fields: [] },
    });
    setRoute('/forms/support/1', { slug: 'support', formId: '1' });
    render(PublicFormPage);

    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute(
        'data-detail-form-id',
        '1'
      )
    );

    setRoute('/forms/support/2', { slug: 'support', formId: '2' });
    await waitFor(() =>
      expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-form-id', '2')
    );
    expect(screen.getByTestId('public-form-renderer')).toHaveAttribute('data-detail-form-id', '');
  });
});
