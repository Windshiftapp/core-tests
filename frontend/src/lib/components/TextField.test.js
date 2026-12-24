import { cleanup, render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { afterEach, expect, test, vi } from 'vitest';

vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

import TextField from './TextField.svelte';

afterEach(cleanup);

test('renders the label and the bound input value', () => {
  render(TextField, { props: { label: 'Name', id: 'name', value: 'Ada' } });

  expect(screen.getByText('Name')).toBeInTheDocument();
  expect(screen.getByLabelText(/Name/)).toHaveValue('Ada');
});

test('exposes required semantics without enabling native required validation for requiredMark', () => {
  render(TextField, { props: { label: 'Name', id: 'name', requiredMark: true } });

  expect(screen.getByText(/Name/).textContent).toContain('*');
  expect(screen.getByLabelText(/Name/)).not.toHaveAttribute('required');
  expect(screen.getByLabelText(/Name/)).toHaveAttribute('aria-required', 'true');
});

test('sets the required attribute when required', () => {
  render(TextField, { props: { label: 'Name', id: 'name', required: true } });

  expect(screen.getByLabelText(/Name/)).toBeRequired();
});

test('renders rich label content through labelSnippet', () => {
  const labelSnippet = createRawSnippet(() => ({
    render: () => '<em data-testid="rich-label">Rich</em>',
  }));

  render(TextField, { props: { labelSnippet, id: 'name' } });

  expect(screen.getByTestId('rich-label')).toBeInTheDocument();
  expect(screen.getByLabelText(/Rich/)).toBeInTheDocument();
});
