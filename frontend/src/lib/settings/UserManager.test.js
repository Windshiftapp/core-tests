import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

vi.mock('../api/users.js', () => ({
  createUser: vi.fn(),
  getAdminUsers: vi.fn(async () => []),
}));
vi.mock('../stores/auth.svelte.js', () => ({ authStore: { currentUser: { id: 1 } } }));
vi.mock('../stores/scopeCatalog.svelte.js', () => ({
  scopeCatalogStore: { catalog: [], load: vi.fn() },
}));

import { createUser } from '../api/users.js';
import { i18n, t } from '../stores/i18n.svelte.js';
import { removeToast, toasts } from '../stores/toasts.svelte.js';
import UserManager from './UserManager.svelte';

beforeEach(async () => {
  await i18n.setLocale('en');
  render(UserManager);
  await fireEvent.click(screen.getByRole('button', { name: /Add User/i }));
});

afterEach(() => {
  cleanup();
  for (const toast of [...toasts.value]) removeToast(toast.id);
  vi.restoreAllMocks();
  vi.clearAllMocks();
  localStorage.clear();
});

test('a keyless event in the email field leaves the form intact and Escape still closes it', async () => {
  const input = document.getElementById('email');
  await fireEvent.input(input, { target: { value: 'alex@example.org' } });
  const errors = [];
  const recordError = (event) => {
    errors.push(event.message);
    event.preventDefault();
  };
  window.addEventListener('error', recordError);
  try {
    await fireEvent(input, new Event('keydown', { bubbles: true }));
  } finally {
    window.removeEventListener('error', recordError);
  }
  expect(errors).toEqual([]);
  expect(input).toHaveValue('alex@example.org');
  expect(createUser).not.toHaveBeenCalled();
  await fireEvent.keyDown(input, { key: 'Escape' });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test.each([
  [
    new TypeError("Cannot read properties of undefined (reading 'toLowerCase')"),
    'Failed to save user',
  ],
  [
    Object.assign(new Error('Email already exists'), { code: 'CONFLICT', status: 409 }),
    'Email already exists',
  ],
])('shows a useful save failure for %s without losing input', async (failure, expected) => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
  createUser.mockRejectedValueOnce(failure);
  for (const [id, value] of Object.entries({
    first_name: 'Alex',
    last_name: 'Smith',
    email: 'alex@example.org',
    username: 'alex',
    password: 'example-password',
  })) {
    await fireEvent.input(document.getElementById(id), { target: { value } });
  }
  await fireEvent.click(screen.getByTestId('dialog-confirm'));
  await waitFor(() => expect(toasts.value).toHaveLength(1));
  expect(toasts.value[0]).toMatchObject({ variant: 'error', message: expected });
  expect(screen.getByText(expected)).toBeInTheDocument();
  expect(document.getElementById('email')).toHaveValue('alex@example.org');
  expect(screen.getByText(t('users.createUser'))).toBeInTheDocument();
});
