import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';
import CustomFieldRenderer from './CustomFieldRenderer.svelte';

vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
  i18n: { locale: 'en-US' },
}));

vi.mock('../../api/users.js', () => ({
  getUsers: vi.fn(),
  getAssignableUsers: async () => [{ id: 2, first_name: 'Bob', last_name: 'Test' }],
}));

const entries = [
  { id: 1, name: 'Alice' },
  { id: 2, name: 'Bob' },
  { id: 3, name: 'Claire' },
];
const assets = entries.map(({ id, name }) => ({ id, title: name, asset_tag: `A-${id}` }));
const assetField = { type: 'asset', options: { asset_set_id: 5, multi: true } };
const fields = [
  {
    type: 'multiselect',
    options: { next_id: 4, items: entries.map(({ id, name }) => ({ id, label: name })) },
  },
  { type: 'multi_user' },
  { type: 'multi_milestone' },
  assetField,
];

afterEach(() => {
  cleanup();
  document.body.innerHTML = '';
});

function edit({ type, options }, props = {}) {
  const onChange = vi.fn();
  const onCancel = vi.fn();
  render(CustomFieldRenderer, {
    props: {
      field: { id: 10, name: 'Review', field_type: type, options: JSON.stringify(options) },
      value: [1],
      readonly: false,
      onStartEdit: vi.fn(),
      onChange,
      onCancel,
      users: entries.map(({ id, name }) => ({ id, first_name: name, last_name: 'Test' })),
      milestones: entries,
      loadAssetOptions: async () => ({ assets }),
      ...props,
    },
  });
  return { onChange, onCancel };
}

function option(id) {
  return document.querySelector(`[data-option-id="${id}"]`);
}

describe.each(fields)('$type picker', (field) => {
  test('toggles several values and commits the final selection once on outside click', async () => {
    const { onChange, onCancel } = edit(field);
    await waitFor(() => expect(option(1)).toHaveAttribute('aria-selected', 'true'));
    await fireEvent.click(option(2));
    expect(onChange).not.toHaveBeenCalled();
    expect(option(2)).toHaveAttribute('aria-selected', 'true');
    await fireEvent.click(option(1));
    expect(option(1)).toHaveAttribute('aria-selected', 'false');
    await fireEvent.click(option(3));
    expect(onChange).not.toHaveBeenCalled();
    await fireEvent.click(document.body);
    await fireEvent.click(document.body);
    expect(onChange).toHaveBeenCalledExactlyOnceWith(
      field.type === 'asset' ? assets.slice(1) : [2, 3]
    );
    expect(onCancel).not.toHaveBeenCalled();
  });

  test('discards pending selections on Escape after focus leaves the menu', async () => {
    const { onChange, onCancel } = edit(field);
    await waitFor(() => expect(option(2)).toBeInTheDocument());
    await fireEvent.click(option(2));
    await fireEvent.keyDown(document.body, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('picker-dropdown')).not.toBeInTheDocument());
    await fireEvent.click(document.body);
    expect(onChange).not.toHaveBeenCalled();
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  test('does not save when returning to the original set', async () => {
    const { onChange, onCancel } = edit(field, { value: [1, 2] });
    await waitFor(() => expect(option(1)).toBeInTheDocument());
    await fireEvent.click(option(1));
    await fireEvent.click(option(1));
    await fireEvent.click(document.body);
    expect(onChange).not.toHaveBeenCalled();
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});

test('removing a user chip in a closed form picker updates the value immediately', async () => {
  const { onChange } = edit({ type: 'multi_user' }, { onStartEdit: null });
  await fireEvent.click(screen.getByText('×'));
  expect(onChange).toHaveBeenCalledExactlyOnceWith([]);
});

test('labels pending users from the workspace roster before the first save', async () => {
  edit({ type: 'multi_user' }, { value: [], users: null, workspaceId: 5 });
  await fireEvent.click(await screen.findByTestId('user-picker-option-2'));
  expect(screen.getByText('×').parentElement).toHaveTextContent('Bob Test');
});

test('a form picker restores stored users when reopened after Escape', async () => {
  const { onChange } = edit({ type: 'multi_user' }, { onStartEdit: null });
  const trigger = screen.getByTestId('user-picker-trigger');
  await fireEvent.click(trigger);
  await fireEvent.click(option(2));
  await fireEvent.keyDown(screen.getByTestId('user-picker-search'), { key: 'Escape' });
  expect(option(2)).toBeNull();
  await fireEvent.click(trigger);
  expect(option(1)).toHaveAttribute('aria-selected', 'true');
  expect(option(2)).toHaveAttribute('aria-selected', 'false');
  await fireEvent.click(option(3));
  await fireEvent.click(trigger);
  expect(onChange).toHaveBeenCalledExactlyOnceWith([1, 3]);
});

test('keeps earlier asset summaries when selecting across search results', async () => {
  const { onChange } = edit(assetField, {
    value: [assets[0]],
    loadAssetOptions: async (_set, _filter, query) => ({
      assets: [query === 'Cl' ? assets[2] : assets[1]],
    }),
  });
  await waitFor(() => expect(option(2)).toBeInTheDocument());
  await fireEvent.click(option(2));
  await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'Cl' } });
  await waitFor(() => expect(option(3)).toBeInTheDocument());
  expect(screen.getByText('A-2 - Bob')).toBeVisible();
  await fireEvent.click(option(3));
  await fireEvent.click(document.body);
  expect(onChange).toHaveBeenCalledExactlyOnceWith(assets);
});
