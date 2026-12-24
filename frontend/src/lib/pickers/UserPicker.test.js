import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../api/users.js', () => ({
  getAssignableUsers: vi.fn(),
  getUsers: vi.fn(),
}));

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

import { getAssignableUsers, getUsers } from '../api/users.js';
import UserPicker from './UserPicker.svelte';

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

beforeEach(() => {
  vi.clearAllMocks();
  getAssignableUsers.mockResolvedValue([]);
  getUsers.mockResolvedValue([]);
});

afterEach(() => vi.restoreAllMocks());

describe('user selection', () => {
  const users = Array.from({ length: 20 }, (_, index) => ({
    id: index + 1,
    first_name: `Person ${index + 1}`,
  }));

  it('selects the matching person on Enter without clearing on an unmatched query', async () => {
    const onSelect = vi.fn();
    render(UserPicker, { props: { users, value: 1, showUnassigned: true, onSelect } });
    await fireEvent.click(screen.getByTestId('user-picker-trigger'));
    const input = screen.getByTestId('user-picker-search');
    expect(screen.getByTestId('user-picker-option-null')).toBeInTheDocument();
    await fireEvent.input(input, { target: { value: 'Nobody' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(onSelect).not.toHaveBeenCalled();
    await fireEvent.input(input, { target: { value: 'Person 12' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(onSelect).toHaveBeenCalledExactlyOnceWith(users[11]);
  });

  it('clears the selected value as well as notifying the caller', async () => {
    const onSelect = vi.fn();
    render(UserPicker, { props: { users, value: 1, onSelect } });
    const trigger = screen.getByTestId('user-picker-trigger');
    const clear = screen.getByTestId('user-picker-clear');
    await fireEvent.keyDown(clear, { key: 'Enter' });
    await fireEvent.click(clear);
    expect(screen.queryByTestId('user-picker-search')).toBeNull();
    expect(onSelect).toHaveBeenCalledExactlyOnceWith(null);
    expect(trigger).toHaveTextContent('pickers.selectUser');
  });

  it('scrolls the keyboard highlight into view but does not scroll on hover', async () => {
    render(UserPicker, { props: { users } });
    await fireEvent.click(screen.getByTestId('user-picker-trigger'));
    const input = screen.getByTestId('user-picker-search');
    const target = screen.getByTestId('user-picker-option-20');
    const scroll = vi.spyOn(target, 'scrollIntoView');
    await fireEvent.mouseEnter(target);
    expect(scroll).not.toHaveBeenCalled();
    await fireEvent.keyDown(input, { key: 'ArrowUp' });
    await fireEvent.keyDown(input, { key: 'ArrowDown' });
    expect(scroll).toHaveBeenCalledWith({ block: 'nearest' });
  });
});

describe('UserPicker provided options', () => {
  it('does not fetch assignable users on mount when users are provided', async () => {
    render(UserPicker, { props: { users: [], value: null, workspaceId: 5 } });

    await Promise.resolve();
    expect(getAssignableUsers).not.toHaveBeenCalled();
  });

  it('calls onOpen when the picker opens instead of loading on mount', async () => {
    const onOpen = vi.fn();
    render(UserPicker, { props: { users: [], value: null, workspaceId: 5, onOpen } });

    await fireEvent.click(screen.getByTestId('user-picker-trigger'));

    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(getAssignableUsers).not.toHaveBeenCalled();
  });
});

// Two people can share a display name. The username is the only stable handle,
// so every option row must show it and the trigger must add it whenever the
// selected name is duplicated in the roster.
describe('UserPicker disambiguates duplicate display names', () => {
  const roster = [
    { id: 1, username: 'jdoe', first_name: 'John', last_name: 'Doe' },
    { id: 2, username: 'john.doe', first_name: 'John', last_name: 'Doe' },
    { id: 3, username: 'asmith', first_name: 'Alice', last_name: 'Smith' },
  ];

  it('shows the username on every option row', async () => {
    render(UserPicker, { props: { users: roster, value: null, workspaceId: 5 } });

    await fireEvent.click(screen.getByTestId('user-picker-trigger'));

    expect(await screen.findByTestId('user-picker-option-1')).toHaveTextContent('@jdoe');
    expect(screen.getByTestId('user-picker-option-2')).toHaveTextContent('@john.doe');
    expect(screen.getByTestId('user-picker-option-3')).toHaveTextContent('@asmith');
  });

  it('shows the username in the trigger when the selected name is duplicated', () => {
    render(UserPicker, { props: { users: roster, value: 1, workspaceId: 5 } });

    expect(screen.getByTestId('user-picker-trigger')).toHaveTextContent('@jdoe');
  });

  it('omits the username in the trigger when the selected name is unique', () => {
    render(UserPicker, { props: { users: roster, value: 3, workspaceId: 5 } });

    const trigger = screen.getByTestId('user-picker-trigger');
    expect(trigger).toHaveTextContent('Alice Smith');
    expect(trigger).not.toHaveTextContent('@asmith');
  });
});

// The create form applies its workspace asynchronously and the user may switch
// it while the picker is mounted. The roster must always match the current
// workspace instead of the unscoped fallback (GH #420).
describe('UserPicker workspace scope', () => {
  it('reloads the roster when the workspace changes', async () => {
    getAssignableUsers.mockImplementation(async (workspaceId) =>
      workspaceId === 5
        ? [{ id: 1, username: 'five', first_name: 'Five', last_name: 'User' }]
        : [{ id: 2, username: 'six', first_name: 'Six', last_name: 'User' }]
    );

    const { rerender } = render(UserPicker, { props: { value: null, workspaceId: 5 } });
    await waitFor(() => expect(getAssignableUsers).toHaveBeenCalledWith(5));

    await rerender({ value: null, workspaceId: 6 });
    await waitFor(() => expect(getAssignableUsers).toHaveBeenCalledWith(6));

    await fireEvent.click(screen.getByTestId('user-picker-trigger'));
    expect(await screen.findByTestId('user-picker-option-2')).toBeInTheDocument();
    expect(screen.queryByTestId('user-picker-option-1')).not.toBeInTheDocument();
  });

  it('does not refetch parent-supplied options when the workspace changes', async () => {
    const { rerender } = render(UserPicker, {
      props: { users: [], value: null, workspaceId: 5 },
    });

    await rerender({ users: [], value: null, workspaceId: 6 });
    await Promise.resolve();

    expect(getAssignableUsers).not.toHaveBeenCalled();
  });
});
