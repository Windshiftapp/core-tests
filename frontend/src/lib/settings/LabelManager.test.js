import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { labelCatalog } from '../api/configuration.js';
import LabelManager from './LabelManager.svelte';

vi.mock('../api/configuration.js', () => ({
  labelCatalog: { getAll: vi.fn(), update: vi.fn() },
}));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

test('recoloring an imported label omits its overlength name from the patch', async () => {
  const name = 'imported-'.repeat(15);
  labelCatalog.getAll.mockResolvedValue([{ id: 7, name, color: '#123456', item_count: 1 }]);
  render(LabelManager);
  await fireEvent.click(await screen.findByTestId('label-edit-7'));
  expect(document.querySelector('#label-name')).toHaveValue(name);
  await fireEvent.click(screen.getByTestId('label-color-trigger'));
  const [swatch] = await screen.findAllByTestId('label-color-color');
  await fireEvent.click(swatch);
  await fireEvent.click(screen.getByTestId('entity-form-confirm'));
  await waitFor(() => expect(labelCatalog.update).toHaveBeenCalledWith(7, { color: swatch.title }));
});
