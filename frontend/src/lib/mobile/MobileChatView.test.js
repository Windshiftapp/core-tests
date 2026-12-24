import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';

const chat = vi.hoisted(() => ({
  identity: '1:first',
  sessionType: 'general',
  messages: [],
  loading: false,
  ready: false,
  conversationError: 'Chat could not be loaded',
  draftError: false,
  draft: '',
  loadConnections: vi.fn(),
  loadGeneralHistory: vi.fn(),
  startNewGeneralChat: vi.fn(),
  setDraft: vi.fn(),
  flushDraft: vi.fn(),
  sendMessage: vi.fn(),
}));

vi.mock('../stores/chatStore.svelte.js', () => ({
  chatStore: chat,
  preprocessItemKeys: (text) => text,
}));

vi.mock('../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  return {
    currentRoute: writable({ path: '/m/chat', params: {} }),
    navigate: vi.fn(),
  };
});

vi.mock('../stores/itemModalStore.svelte.js', () => ({
  itemModalStore: { itemId: null, workspaceId: null },
}));

import MobileChatView from './MobileChatView.svelte';

afterEach(() => {
  vi.clearAllMocks();
});

test('offers an in-view retry when the chat history fails to load', async () => {
  render(MobileChatView);

  const retry = screen.getByTestId('mobile-chat-retry');
  expect(retry).toBeInTheDocument();
  expect(screen.getByTestId('chat-input')).toBeDisabled();
  await waitFor(() => expect(chat.loadGeneralHistory).toHaveBeenCalled());
  chat.loadGeneralHistory.mockClear();

  await fireEvent.click(retry);

  expect(chat.loadGeneralHistory).toHaveBeenCalledExactlyOnceWith(true);
});
