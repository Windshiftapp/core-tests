import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest';

vi.mock('../api/misc.js', () => ({
  labels: {
    getAll: vi.fn(),
    create: vi.fn(),
  },
}));

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key, params = {}) => {
    if (key === 'pickers.noLabelsFoundFor') return `No labels found for "${params.query}"`;
    if (key === 'pickers.createItem') return `Create "${params.value}"`;
    return key;
  },
}));

vi.mock('../stores/toasts.svelte.js', () => ({
  surfaceError: vi.fn(),
  errorToast: vi.fn(),
}));

beforeAll(() => {
  if (!Element.prototype.scrollIntoView) Element.prototype.scrollIntoView = () => {};
  if (!globalThis.ResizeObserver) {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

import { labels } from '../api/misc.js';
import WorkspaceLabelCombobox from './WorkspaceLabelCombobox.svelte';

beforeEach(() => {
  labels.getAll.mockReset().mockResolvedValue([]);
  labels.create.mockReset();
});

afterEach(() => {
  cleanup();
  document.body.innerHTML = '';
});

describe('WorkspaceLabelCombobox', () => {
  test('loads the workspace label catalog', async () => {
    labels.getAll.mockResolvedValue([{ id: 7, name: 'github' }]);

    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, value: [] },
    });

    await waitFor(() => expect(labels.getAll).toHaveBeenCalledWith(23));
  });

  test('creates a global label using the selected workspace authorization context', async () => {
    const createdLabel = { id: 41, name: 'scm', color: '#3b82f6' };
    const onSelect = vi.fn();
    labels.create.mockResolvedValue(createdLabel);

    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: 'scm' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Create "scm"' }));

    await waitFor(() => expect(onSelect).toHaveBeenCalledOnce());
    expect(labels.create).toHaveBeenCalledWith({ name: 'scm', workspace_id: 23 });
    expect(onSelect).toHaveBeenCalledWith({ value: ['scm'], labels: [createdLabel] });
    expect(input).toHaveValue('');
    expect(screen.getByTestId('picker-dropdown')).toBeVisible();
  });

  test('a comma selects an existing label once and leaves the picker ready for more', async () => {
    const core = { id: 7, name: 'core' };
    const onSelect = vi.fn();
    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [core], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    for (const name of ['', 'CORE', 'core']) {
      await fireEvent.input(input, { target: { value: name } });
      await fireEvent.keyDown(input, { key: ',' });
      expect(input).toHaveValue('');
      expect(screen.getByTestId('picker-dropdown')).toBeVisible();
    }
    expect(onSelect).toHaveBeenCalledExactlyOnceWith({ value: ['core'], labels: [core] });
    expect(labels.create).not.toHaveBeenCalled();
  });

  test('Enter resolves a pasted list in order and creates each missing name once', async () => {
    const api = { id: 7, name: 'api' };
    const docs = { id: 8, name: 'docs' };
    const qa = { id: 9, name: 'qa' };
    const onSelect = vi.fn();
    labels.create.mockResolvedValueOnce(docs).mockResolvedValueOnce(qa);
    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [api], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: ' API, docs, , qa, DOCS ' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(input).toHaveValue(''));
    await waitFor(() => expect(onSelect).toHaveBeenCalled());
    expect(labels.create.mock.calls).toEqual([
      [{ name: 'docs', workspace_id: 23 }],
      [{ name: 'qa', workspace_id: 23 }],
    ]);
    expect(onSelect).toHaveBeenCalledExactlyOnceWith({
      value: ['api', 'docs', 'qa'],
      labels: [api, docs, qa],
    });
  });

  test('a slow create preserves the next query and intervening selections', async () => {
    const pending = Promise.withResolvers();
    const qa = { id: 9, name: 'qa' };
    const docs = { id: 8, name: 'docs' };
    const onSelect = vi.fn();
    labels.create.mockReturnValueOnce(pending.promise);
    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [docs], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: 'qa' } });
    await fireEvent.keyDown(input, { key: ',' });
    expect(input).toHaveValue('');
    await fireEvent.input(input, { target: { value: 'docs' } });
    await fireEvent.keyDown(input, { key: ',' });
    await fireEvent.input(input, { target: { value: 'next' } });
    pending.resolve(qa);
    await waitFor(() => expect(onSelect).toHaveBeenCalledTimes(2));
    expect(onSelect).toHaveBeenLastCalledWith({ value: ['docs', 'qa'], labels: [docs, qa] });
    expect(input).toHaveValue('next');
  });

  test('repeating a pending label with different casing sends one create', async () => {
    const pending = Promise.withResolvers();
    const qa = { id: 9, name: 'qa' };
    const onSelect = vi.fn();
    labels.create.mockReturnValue(pending.promise);
    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    for (const name of ['qa', 'QA']) {
      await fireEvent.input(input, { target: { value: name } });
      await fireEvent.keyDown(input, { key: ',' });
    }
    pending.resolve(qa);
    await waitFor(() => expect(onSelect).toHaveBeenCalled());
    expect(labels.create).toHaveBeenCalledExactlyOnceWith({ name: 'qa', workspace_id: 23 });
    expect(onSelect).toHaveBeenCalledExactlyOnceWith({ value: ['qa'], labels: [qa] });
  });

  test('a workspace change stops an in-flight batch before it can create in the new workspace', async () => {
    const pending = Promise.withResolvers();
    const onSelect = vi.fn();
    labels.create.mockReturnValueOnce(pending.promise);
    const { rerender } = render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: 'qa, docs' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    await rerender({ workspaceId: 24 });
    pending.resolve({ id: 9, name: 'qa' });
    await pending.promise;
    await fireEvent.click(input);
    expect(labels.create).toHaveBeenCalledExactlyOnceWith({ name: 'qa', workspace_id: 23 });
    expect(onSelect).not.toHaveBeenCalled();
    expect(input).toHaveValue('');
  });

  test('a failed create leaves the query available for retry without emitting a selection', async () => {
    const onSelect = vi.fn();
    labels.create.mockResolvedValue(null);
    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: 'qa' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(labels.create).toHaveBeenCalledOnce();
    await waitFor(() => expect(input).toHaveValue('qa'));
    expect(onSelect).not.toHaveBeenCalled();
  });

  test('retrying a partially failed paste only creates the missing label', async () => {
    const docs = { id: 8, name: 'docs' };
    const qa = { id: 9, name: 'qa' };
    const onSelect = vi.fn();
    labels.create.mockResolvedValueOnce(docs).mockResolvedValueOnce(null).mockResolvedValueOnce(qa);
    render(WorkspaceLabelCombobox, {
      props: { workspaceId: 23, labels: [], value: [], onSelect },
    });

    const input = screen.getByRole('combobox');
    await fireEvent.click(input);
    await fireEvent.input(input, { target: { value: 'docs, qa' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(input).toHaveValue('docs, qa'));
    expect(onSelect).toHaveBeenCalledExactlyOnceWith({ value: ['docs'], labels: [docs] });
    await fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(onSelect).toHaveBeenCalledTimes(2));
    expect(onSelect).toHaveBeenLastCalledWith({ value: ['docs', 'qa'], labels: [docs, qa] });
    expect(labels.create.mock.calls.map(([label]) => label.name)).toEqual(['docs', 'qa', 'qa']);
    expect(input).toHaveValue('');
  });
});
