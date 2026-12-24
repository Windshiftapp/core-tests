import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('runed', async (importOriginal) => ({
  ...(await importOriginal()),
  useResizeObserver: vi.fn(),
}));
vi.mock('../../stores/i18n.svelte.js', async (importOriginal) => ({
  ...(await importOriginal()),
  t: (key) => key,
}));
vi.mock('../../runtime/contextPath.js', () => ({ toExternal: (path) => path }));
vi.mock('../../api/forms.js', () => ({ forms: { submit: vi.fn() } }));
vi.mock('../../router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ path: '/forms/support', params: { slug: 'support' }, query: {} }),
    navigate: vi.fn(),
  };
});
vi.mock('./publicFormData.js', () => ({
  loadPublicFormBootstrap: vi.fn(),
  loadPublicFormDetail: vi.fn(),
}));

const { currentRoute } = await import('../../router.js');
const { loadPublicFormBootstrap, loadPublicFormDetail } = await import('./publicFormData.js');
const { savePublicFormDraft } = await import('./publicFormDrafts.js');
const { default: PublicFormPage } = await import('./PublicFormPage.svelte');

function setRoute(formId) {
  currentRoute.set({
    path: formId == null ? '/forms/support' : `/forms/support/${formId}`,
    params: formId == null ? { slug: 'support' } : { slug: 'support', formId: String(formId) },
    query: {},
  });
}

function formDetail(formId) {
  return {
    form_id: formId,
    fields: [
      {
        field_identifier: 'title',
        field_type: 'default',
        display_name: 'Summary',
        is_required: true,
        step_number: 1,
      },
    ],
    custom_field_definitions: [],
  };
}

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  setRoute(null);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  localStorage.clear();
  sessionStorage.clear();
});

describe('PublicFormPage draft isolation between forms', () => {
  it('does not let a pending autosave from the previous form overwrite the next form draft', async () => {
    loadPublicFormBootstrap.mockResolvedValue({
      channel: { name: 'Support', theme: 'light' },
      forms: [
        { id: 1, name: 'First form', config: {} },
        { id: 2, name: 'Second form', config: {} },
      ],
    });
    const secondDetail = Promise.withResolvers();
    loadPublicFormDetail.mockImplementation((_slug, formId) =>
      formId === 1 ? Promise.resolve(formDetail(1)) : secondDetail.promise
    );
    savePublicFormDraft(sessionStorage, 'support', 2, {
      title: 'Second draft survives',
      description: '',
      custom_fields: {},
      current_step: 1,
    });

    setRoute(1);
    render(PublicFormPage);

    const firstTitle = await screen.findByLabelText(/^Summary/);
    vi.useFakeTimers();
    await fireEvent.input(firstTitle, { target: { value: 'Unsaved edit on first form' } });

    // Switch before the 300 ms draft debounce, then keep the destination
    // detail request pending past that debounce.
    setRoute(2);
    await vi.advanceTimersByTimeAsync(300);
    expect(loadPublicFormDetail.mock.lastCall[1]).toBe(2);
    vi.useRealTimers();
    secondDetail.resolve(formDetail(2));

    await waitFor(() =>
      expect(screen.getByLabelText(/^Summary/)).toHaveValue('Second draft survives')
    );
  });
});
