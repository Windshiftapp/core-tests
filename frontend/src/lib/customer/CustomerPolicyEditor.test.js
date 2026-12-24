import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, it, vi } from 'vitest';
const { getPolicy, savePolicy } = vi.hoisted(() => ({ getPolicy: vi.fn(), savePolicy: vi.fn() }));
vi.mock('../api/customerAccess.js', () => ({ customerAccess: { getPolicy, savePolicy } }));
import CustomerPolicyEditor from './CustomerPolicyEditor.svelte';

beforeEach(() => vi.clearAllMocks());

it('saves an empty restricted allowlist explicitly as deny-all and restores it on remount', async () => {
  getPolicy.mockResolvedValue({ mode: 'public', organisation_ids: [] });
  savePolicy.mockResolvedValue({ mode: 'organisations', organisation_ids: [] });
  const view = render(CustomerPolicyEditor, { kind: 'board', resourceId: 12 });
  await waitFor(() => expect(document.querySelector('#customer-policy-mode')).toBeInTheDocument());
  await fireEvent.click(document.querySelector('#customer-policy-mode'));
  await fireEvent.click(screen.getByText('Selected customer organisations'));
  expect(screen.getByText('No organisations selected: nobody can access this resource.')).toBeInTheDocument();
  await fireEvent.click(screen.getByTestId('customer-policy-save'));
  await waitFor(() => expect(savePolicy).toHaveBeenCalledExactlyOnceWith('board', 12, { mode: 'organisations', organisation_ids: [] }));
  expect(await screen.findByTestId('customer-policy-saved')).toHaveTextContent('Customer access saved.');
  view.unmount();
  getPolicy.mockResolvedValue({ mode: 'organisations', organisation_ids: [] });
  render(CustomerPolicyEditor, { kind: 'board', resourceId: 12 });
  await waitFor(() => expect(document.querySelector('#customer-policy-mode')).toHaveTextContent('Selected customer organisations'));
});
