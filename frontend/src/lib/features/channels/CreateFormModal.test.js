import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import { requestTypes } from '../../api/channels.js';
import { itemTypes } from '../../api/configuration.js';
import CreateFormModal from './CreateFormModal.svelte';

vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));
vi.mock('../../api/channels.js', () => ({
  requestTypes: { create: vi.fn().mockResolvedValue({}) },
}));
vi.mock('../../stores/workspaces.svelte.js', () => ({
  workspacesStore: {
    load: async () => [{ id: 1, name: 'Cached workspace' }],
    searchWorkspaces: async (query) => ({
      workspaces:
        query === 'Support' ? [{ id: 306, name: 'Support', configuration_set_id: 9 }] : [],
      total: query === 'Support' ? 1 : 0,
    }),
  },
}));
vi.mock('../../api/configuration.js', () => ({
  configurationSets: {
    getAll: async () => ({ configuration_sets: [{ id: 2, is_default: true }] }),
  },
  itemTypes: { getAll: vi.fn().mockResolvedValue([{ id: 14, name: 'Request' }]) },
}));

it('uses the configuration set of a workspace found beyond the cached directory page', async () => {
  const onPrepare = vi.fn().mockResolvedValue(undefined);
  render(CreateFormModal, { isOpen: true, channelId: 5, onPrepare });
  await fireEvent.input(document.getElementById('form-name'), { target: { value: 'Help' } });
  const input = document.getElementById('form-workspace');
  await fireEvent.click(input);
  expect(await screen.findByTestId('form-workspace-1')).toBeVisible();
  await fireEvent.input(input, { target: { value: 'Support' } });
  await fireEvent.click(await screen.findByTestId('form-workspace-306'));
  await waitFor(() => expect(itemTypes.getAll).toHaveBeenCalledWith({ configuration_set_id: 9 }));
  expect(input).toHaveValue('Support');
  const confirm = screen.getByTestId('form-create-confirm');
  expect(confirm).toBeDisabled();
  await fireEvent.click(document.getElementById('form-item-type'));
  const option = await screen.findByTestId('form-item-type-14');
  expect(option).toHaveTextContent('Request');
  await fireEvent.click(option);
  expect(confirm).toBeEnabled();
  await fireEvent.click(confirm);
  await waitFor(() =>
    expect(requestTypes.create).toHaveBeenCalledWith(
      5,
      expect.objectContaining({ name: 'Help', workspace_id: 306, item_type_id: 14 })
    )
  );
  expect(onPrepare).toHaveBeenCalledWith(306);
});
