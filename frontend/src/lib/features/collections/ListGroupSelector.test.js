import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import ListGroupSelector from './ListGroupSelector.svelte';
import { listGroupOptions } from './listGrouping.js';

vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));

afterEach(cleanup);

it('finds a custom grouping field beyond the initial results and selects it with Enter', async () => {
  const options = listGroupOptions([
    ...Array.from({ length: 110 }, (_, id) => ({ id, name: `Date ${id}`, field_type: 'date' })),
    { id: 120, name: 'Change risk', field_type: 'select' },
  ]);
  const onchange = vi.fn();
  render(ListGroupSelector, { props: { options, value: 'system:iteration', onchange } });

  await fireEvent.click(screen.getByTestId('list-group-selector'));
  const search = screen.getByTestId('list-group-selector-search');
  await waitFor(() => expect(search).toHaveFocus());
  expect(screen.getByTestId('list-group-by-system-iteration')).toHaveAttribute(
    'aria-selected',
    'true'
  );
  await fireEvent.input(search, { target: { value: 'RISk' } });
  expect(screen.queryByTestId('list-group-by-system-iteration')).not.toBeInTheDocument();
  expect(screen.getByTestId('list-group-by-custom-120')).toHaveTextContent('Change risk');
  await fireEvent.keyDown(search, { key: 'Enter' });
  expect(onchange).toHaveBeenCalledExactlyOnceWith({
    field_type: 'custom',
    field_identifier: '120',
  });
  expect(screen.queryByTestId('list-group-selector-menu')).not.toBeInTheDocument();
});

it('does not clear grouping on a missed search and resets the query on reopen', async () => {
  const onchange = vi.fn();
  render(ListGroupSelector, {
    props: { options: listGroupOptions(), value: 'system:priority', onchange },
  });
  const trigger = screen.getByTestId('list-group-selector');
  await fireEvent.click(trigger);
  const search = screen.getByTestId('list-group-selector-search');
  await fireEvent.input(search, { target: { value: 'missing field' } });
  await fireEvent.keyDown(search, { key: 'Enter' });
  await fireEvent.keyDown(search, { key: 'Escape' });
  expect(onchange).not.toHaveBeenCalled();
  expect(trigger).toHaveTextContent('Priority');

  await fireEvent.click(trigger);
  expect(screen.getByTestId('list-group-selector-search')).toHaveValue('');
  await fireEvent.click(screen.getByTestId('list-group-by-none'));
  expect(onchange).toHaveBeenCalledExactlyOnceWith(null);
});
