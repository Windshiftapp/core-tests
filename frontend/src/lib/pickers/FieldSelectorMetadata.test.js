import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { i18n } from '../stores/i18n.svelte.js';
import FieldSelector from './FieldSelector.svelte';

beforeEach(() => i18n.setLocale('en'));
afterEach(cleanup);

it('uses supplied fields that arrive after the picker mounted', async () => {
  const view = render(FieldSelector, { customFieldItems: [] });
  await view.rerender({
    customFieldItems: [
      { id: 'cf_8', customFieldId: 8, name: 'Loaded risk', type: 'text', isCustom: true },
    ],
  });
  await fireEvent.click(screen.getByTestId('field-selector-trigger'));
  expect(await screen.findByTestId('field-option-cf_8')).toHaveTextContent('Loaded risk');
});
