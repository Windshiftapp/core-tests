import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import Select from './Select.svelte';

const OPTIONS = [
  { value: 'CHF', label: 'CHF', keywords: 'Swiss Franc' },
  { value: 'EUR', label: 'EUR', keywords: 'Euro' },
  { value: 'USD', label: 'USD', keywords: 'US Dollar' },
];

afterEach(cleanup);

describe('Select', () => {
  it('renders the option label without the search keyword', () => {
    render(Select, { value: 'CHF', options: OPTIONS, dataTestid: 'currency', searchPlaceholder: 'Search currencies' });
    const trigger = screen.getByTestId('currency');
    expect(trigger).toHaveTextContent('CHF');
    expect(trigger).not.toHaveTextContent('Swiss Franc');
  });

  it('omits the search field unless searchable is set', async () => {
    render(Select, { value: 'USD', options: OPTIONS, dataTestid: 'currency', searchPlaceholder: 'Search currencies' });
    await fireEvent.click(screen.getByTestId('currency'));
    expect(screen.queryByPlaceholderText('Search currencies')).not.toBeInTheDocument();
  });

  it('filters options by their label when searchable', async () => {
    render(Select, {
      value: 'USD',
      options: OPTIONS,
      dataTestid: 'currency',
      searchable: true,
      searchPlaceholder: 'Search currencies',
    });
    await fireEvent.click(screen.getByTestId('currency'));

    const search = screen.getByPlaceholderText('Search currencies');
    await fireEvent.input(search, { target: { value: 'eu' } });

    const listbox = screen.getByRole('listbox');
    expect(within(listbox).getByText('EUR')).toBeInTheDocument();
    expect(within(listbox).queryByText('CHF')).not.toBeInTheDocument();
    expect(within(listbox).queryByText('USD')).not.toBeInTheDocument();
  });

  it('matches the localized name carried as a search keyword', async () => {
    render(Select, {
      value: 'USD',
      options: OPTIONS,
      dataTestid: 'currency',
      searchable: true,
      searchPlaceholder: 'Search currencies',
    });
    await fireEvent.click(screen.getByTestId('currency'));

    const search = screen.getByPlaceholderText('Search currencies');
    await fireEvent.input(search, { target: { value: 'swiss' } });

    const listbox = screen.getByRole('listbox');
    expect(within(listbox).getByText('CHF')).toBeInTheDocument();
    expect(within(listbox).queryByText('EUR')).not.toBeInTheDocument();
  });

  it('selects an option from the filtered list', async () => {
    let selected = 'USD';
    render(Select, {
      value: selected,
      options: OPTIONS,
      dataTestid: 'currency',
      searchable: true,
      searchPlaceholder: 'Search currencies',
      onchange: (value) => {
        selected = value;
      },
    });
    await fireEvent.click(screen.getByTestId('currency'));

    const search = screen.getByPlaceholderText('Search currencies');
    await fireEvent.input(search, { target: { value: 'swiss' } });
    await fireEvent.click(within(screen.getByRole('listbox')).getByText('CHF'));

    expect(selected).toBe('CHF');
  });
});
