import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

vi.mock('../api/ai.js', () => ({
  ai: {
    archiveSession: vi.fn(),
    chat: vi.fn(),
    createStandardSession: vi.fn(),
    getGeneralSession: vi.fn(),
    getSessionMessages: vi.fn(),
    listAvailableStandardAgents: vi.fn(),
    listSessions: vi.fn(),
    resetGeneralSession: vi.fn(),
    saveGeneralDraft: vi.fn(),
  },
  llmProviders: {
    getEnabled: vi.fn(),
  },
}));

vi.mock('./agentRuns.svelte.js', () => ({
  agentRuns: { emit: vi.fn() },
}));

vi.mock('./auth.svelte.js', async () => {
  const { writable } = await import('svelte/store');
  const store = writable({ user: null, session: null, isAuthenticated: false });
  const flushes = new Set();
  return {
    authStore: Object.assign(store, {
      onBeforeSignOut(flush) {
        flushes.add(flush);
        return () => flushes.delete(flush);
      },
      flushBeforeSignOut: () => Promise.all([...flushes].map((flush) => flush())),
    }),
  };
});

import { ai, llmProviders } from '../api/ai.js';
import { authStore } from './auth.svelte.js';
import { chatStore } from './chatStore.svelte.js';

const anyOptions = { signal: expect.any(AbortSignal) };

function signIn(id, sessionId) {
  authStore.set({ user: { id }, session: { id: sessionId }, isAuthenticated: true });
}

function generalSession(id, draft = '') {
  return { id, session_type: 'general', draft };
}

describe('General chat persistence', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    authStore.set({ user: null, session: null, isAuthenticated: false });
    signIn(1, 'first');
    llmProviders.getEnabled.mockResolvedValue([]);
    ai.listSessions.mockResolvedValue([]);
    ai.listAvailableStandardAgents.mockResolvedValue([]);
    ai.getGeneralSession.mockResolvedValue(generalSession(11));
    ai.getSessionMessages.mockResolvedValue([
      { id: 12, role: 'assistant', content: 'Stored General history' },
    ]);
    ai.saveGeneralDraft.mockResolvedValue(undefined);
    ai.resetGeneralSession.mockResolvedValue(generalSession(21));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  test('restores the stored transcript and draft when the chat opens', async () => {
    ai.getGeneralSession.mockResolvedValue(generalSession(11, 'Unsent saved draft'));

    await expect(chatStore.loadGeneralHistory()).resolves.toBe(true);

    expect(chatStore.sessionId).toBe(11);
    expect(chatStore.sessionType).toBe('general');
    expect(chatStore.draft).toBe('Unsent saved draft');
    expect(chatStore.messages).toEqual([
      { id: 12, role: 'assistant', content: 'Stored General history' },
    ]);
    expect(chatStore.ready).toBe(true);
    expect(ai.getGeneralSession).toHaveBeenCalledWith(anyOptions);
    expect(ai.getSessionMessages).toHaveBeenCalledWith(11, anyOptions);
  });

  test('saves the draft after the debounce and clears the error on success', async () => {
    vi.useFakeTimers();
    await chatStore.loadGeneralHistory();

    chatStore.setDraft('First pass');
    expect(ai.saveGeneralDraft).not.toHaveBeenCalled();
    chatStore.setDraft('Second pass');
    await vi.advanceTimersByTimeAsync(299);
    expect(ai.saveGeneralDraft).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(1);

    expect(ai.saveGeneralDraft).toHaveBeenCalledExactlyOnceWith(
      11,
      'Second pass',
      expect.objectContaining({ timeout: 2500, signal: expect.any(AbortSignal) })
    );
    expect(chatStore.draft).toBe('Second pass');
    expect(chatStore.draftError).toBe(false);
  });

  test('keeps the draft and reports a failed save', async () => {
    vi.useFakeTimers();
    await chatStore.loadGeneralHistory();
    ai.saveGeneralDraft.mockRejectedValue(new Error('Draft could not be saved'));

    chatStore.setDraft('Keep this text');
    await vi.advanceTimersByTimeAsync(300);

    expect(chatStore.draft).toBe('Keep this text');
    expect(chatStore.draftError).toBe(true);
  });

  test('keeps unsaved text recoverable without overwriting a replacement General draft', async () => {
    await chatStore.loadGeneralHistory();
    chatStore.setDraft('Local edits');
    ai.saveGeneralDraft.mockRejectedValueOnce(Object.assign(new Error('Replaced'), { status: 404 }));
    ai.getGeneralSession.mockResolvedValue(generalSession(22, 'Other device'));
    await expect(chatStore.flushDraft()).resolves.toBe(false);
    await vi.waitFor(() => expect(chatStore.sessionId).toBe(22));
    expect(chatStore.draft).toBe('Other device');
    expect(chatStore.recoveredDraft).toBe('Local edits');
    await chatStore.flushDraft();
    expect(ai.saveGeneralDraft).toHaveBeenCalledExactlyOnceWith(11, 'Local edits', expect.objectContaining(anyOptions));
    chatStore.dismissRecoveredDraft();
    expect(chatStore.recoveredDraft).toBe('');
    expect(chatStore.draft).toBe('Other device');
  });

  test('does not send a turn that could not persist its draft', async () => {
    await chatStore.loadGeneralHistory();
    chatStore.setDraft('Unpersisted question');
    ai.saveGeneralDraft.mockRejectedValue(new Error('Draft could not be saved'));

    await chatStore.sendMessage('Unpersisted question');

    expect(ai.chat).not.toHaveBeenCalled();
    expect(ai.saveGeneralDraft).toHaveBeenCalledOnce();
    expect(chatStore.messages).toEqual([
      { id: 12, role: 'assistant', content: 'Stored General history' },
    ]);
    expect(chatStore.draftError).toBe(true);
  });

  test('never carries a recovered draft into another account', async () => {
    await chatStore.loadGeneralHistory();
    chatStore.setDraft('Private text');
    ai.getGeneralSession.mockResolvedValue(generalSession(22));
    await chatStore.loadGeneralHistory();
    expect(chatStore.recoveredDraft).toBe('Private text');
    signIn(2, 'second');
    expect(chatStore.recoveredDraft).toBe('');
  });

  test('flushes a pending draft before sign-out', async () => {
    await chatStore.loadGeneralHistory();
    chatStore.setDraft('Signing out now');

    await authStore.flushBeforeSignOut();

    expect(ai.saveGeneralDraft).toHaveBeenCalledExactlyOnceWith(
      11,
      'Signing out now',
      expect.objectContaining({ timeout: 2500, signal: expect.any(AbortSignal) })
    );
  });

  test('starts a new chat from a replacement session without prior context', async () => {
    await chatStore.loadGeneralHistory();
    ai.getGeneralSession.mockResolvedValue(generalSession(21));
    ai.getSessionMessages.mockResolvedValue([]);
    ai.chat.mockResolvedValue({ session_id: 21, message_id: 24, answer: 'Fresh answer' });

    await expect(chatStore.startNewGeneralChat()).resolves.toBe(true);

    expect(ai.resetGeneralSession).toHaveBeenCalledWith(11, anyOptions);
    expect(ai.getGeneralSession).toHaveBeenLastCalledWith(anyOptions);
    expect(chatStore.sessionId).toBe(21);
    expect(chatStore.messages).toEqual([]);
    expect(chatStore.draft).toBe('');

    await chatStore.sendMessage('Fresh question');

    expect(ai.chat).toHaveBeenCalledWith('Fresh question', undefined, 21, undefined, 0);
    expect(chatStore.messages).toEqual([
      { role: 'user', content: 'Fresh question' },
      expect.objectContaining({ role: 'assistant', content: 'Fresh answer' }),
    ]);
  });

  test('keeps the current conversation when the reset fails', async () => {
    await chatStore.loadGeneralHistory();
    ai.resetGeneralSession.mockRejectedValue(new Error('Conversation could not be started'));

    await expect(chatStore.startNewGeneralChat()).resolves.toBe(false);

    expect(chatStore.sessionId).toBe(11);
    expect(chatStore.conversationError).toBe('Conversation could not be started');
    expect(chatStore.messages).toEqual([
      { id: 12, role: 'assistant', content: 'Stored General history' },
    ]);
  });

  test('recovers when the saved General session was replaced elsewhere', async () => {
    ai.getSessionMessages.mockImplementation(async (id) => {
      if (id === 11) {
        throw Object.assign(new Error('agent session not found'), { status: 404 });
      }
      return [{ id: 31, role: 'assistant', content: 'Replaced elsewhere' }];
    });
    ai.getGeneralSession
      .mockResolvedValueOnce(generalSession(11))
      .mockResolvedValueOnce(generalSession(30));

    await expect(chatStore.loadGeneralHistory()).resolves.toBe(true);

    expect(chatStore.sessionId).toBe(30);
    expect(chatStore.messages).toEqual([
      { id: 31, role: 'assistant', content: 'Replaced elsewhere' },
    ]);
  });

  test('reloads the active chat when a turn targets a replaced session', async () => {
    await chatStore.loadGeneralHistory();
    ai.chat.mockRejectedValueOnce(
      Object.assign(new Error('agent session is archived'), { status: 409 })
    );

    await chatStore.sendMessage('Stale question');

    expect(ai.getGeneralSession).toHaveBeenLastCalledWith(anyOptions);
    expect(chatStore.conversationError).toBe('agent session is archived');
    expect(chatStore.messages).toEqual([
      { id: 12, role: 'assistant', content: 'Stored General history' },
    ]);
  });

  test('surfaces the admin-only provider error on a failed turn', async () => {
    await chatStore.loadGeneralHistory();
    const failure = new Error('The AI service could not complete this request.');
    failure.details = { provider_error: 'temperature is deprecated for this model' };
    ai.chat.mockRejectedValueOnce(failure);

    await chatStore.sendMessage('Please answer');

    expect(chatStore.messages.at(-1)).toMatchObject({
      role: 'assistant',
      error: 'The AI service could not complete this request.',
      errorDetail: 'temperature is deprecated for this model',
    });
  });

  test('leaves the provider detail empty when the server omits it', async () => {
    await chatStore.loadGeneralHistory();
    ai.chat.mockRejectedValueOnce(new Error('The AI service could not complete this request.'));

    await chatStore.sendMessage('Please answer');

    expect(chatStore.messages.at(-1)).toMatchObject({
      role: 'assistant',
      error: 'The AI service could not complete this request.',
      errorDetail: '',
    });
  });

  test('clears all chat data across sign-out and discards the previous account’s late reply', async () => {
    await chatStore.loadGeneralHistory();
    const oldReply = Promise.withResolvers();
    const newReply = Promise.withResolvers();
    ai.chat.mockReturnValueOnce(oldReply.promise).mockReturnValueOnce(newReply.promise);
    const oldTurn = chatStore.sendMessage('First account private question');
    expect(chatStore.messages).toEqual([
      { id: 12, role: 'assistant', content: 'Stored General history' },
      { role: 'user', content: 'First account private question' },
    ]);

    authStore.set({ user: null, session: null, isAuthenticated: false });
    expect(chatStore.messages).toEqual([]);
    expect(chatStore.sessionId).toBe(0);
    expect(chatStore.draft).toBe('');

    signIn(2, 'second');
    ai.getGeneralSession.mockResolvedValueOnce(generalSession(22));
    ai.getSessionMessages.mockResolvedValueOnce([]);
    await chatStore.loadGeneralHistory();
    const newTurn = chatStore.sendMessage('Second account question');
    oldReply.resolve({ session_id: 11, answer: 'First account private reply' });
    await oldTurn;
    expect(chatStore.loading).toBe(true);
    expect(chatStore.sessionId).toBe(22);
    expect(chatStore.messages).toEqual([{ role: 'user', content: 'Second account question' }]);

    newReply.resolve({ session_id: 22, answer: 'Second account reply' });
    await newTurn;
    expect(chatStore.messages.at(-1)).toMatchObject({ content: 'Second account reply' });
  });

  test('does not fetch or apply history from a superseded account', async () => {
    const oldSession = Promise.withResolvers();
    ai.getGeneralSession.mockReturnValueOnce(oldSession.promise);
    const oldHistory = chatStore.loadGeneralHistory();

    signIn(2, 'second');
    ai.getGeneralSession.mockResolvedValueOnce(generalSession(22));
    ai.getSessionMessages.mockResolvedValue([{ id: 24, role: 'assistant', content: 'Current history' }]);
    await chatStore.loadGeneralHistory();
    oldSession.resolve(generalSession(11));
    await oldHistory;

    expect(chatStore.sessionId).toBe(22);
    expect(chatStore.messages).toEqual([{ id: 24, role: 'assistant', content: 'Current history' }]);
    expect(ai.getSessionMessages).not.toHaveBeenCalledWith(11, anyOptions);
  });
});

describe('Standard chat selection', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    authStore.set({ user: null, session: null, isAuthenticated: false });
    signIn(1, 'first');
    llmProviders.getEnabled.mockResolvedValue([]);
    ai.listSessions.mockResolvedValue([]);
    ai.listAvailableStandardAgents.mockResolvedValue([
      { id: 41, name: 'Workspace Guide', handle: 'workspace-guide' },
    ]);
    ai.createStandardSession.mockResolvedValue({
      id: 81,
      session_type: 'standard',
      workspace_id: 7,
      agent_profile_id: 41,
      title: 'Workspace Guide',
    });
    ai.getSessionMessages.mockImplementation(async (id) => {
      if (id === 81) {
        return [{ id: 91, role: 'assistant', content: 'Stored Standard history' }];
      }
      return [{ id: 12, role: 'assistant', content: 'Stored General history' }];
    });
    ai.chat.mockResolvedValue({
      session_id: 81,
      message_id: 93,
      answer: 'Standard answer',
    });
    ai.archiveSession.mockResolvedValue(undefined);
    ai.getGeneralSession.mockResolvedValue(generalSession(11));
  });

  test('creates, resumes, executes, and archives a participant Standard session', async () => {
    await chatStore.resumeConversation(7, true, () => true);
    await chatStore.selectConversation('new:41', 7);

    expect(ai.createStandardSession).toHaveBeenCalledWith(
      7,
      { agent_profile_id: 41, title: 'Workspace Guide' },
      anyOptions
    );
    expect(chatStore.sessionType).toBe('standard');
    expect(chatStore.sessionId).toBe(81);
    expect(chatStore.messages).toEqual([
      { id: 91, role: 'assistant', content: 'Stored Standard history' },
    ]);

    chatStore.connectionId = 99;
    await chatStore.sendMessage('Please triage this', { workspace_id: 7 });
    expect(ai.chat).toHaveBeenCalledWith('Please triage this', undefined, 81, {
      workspace_id: 7,
    }, undefined);
    expect(chatStore.messages.at(-1)).toMatchObject({
      role: 'assistant',
      content: 'Standard answer',
    });

    await chatStore.archiveCurrentSession();
    expect(ai.archiveSession).toHaveBeenCalledWith(81, anyOptions);
    expect(chatStore.sessionType).toBe('general');
    expect(chatStore.sessionId).toBe(11);
    expect(chatStore.messages).toEqual([
      { id: 12, role: 'assistant', content: 'Stored General history' },
    ]);
  });

  test('does not send saved General history after a failed workspace fallback', async () => {
    await chatStore.resumeConversation(7, true, () => true);
    await chatStore.selectConversation('new:41', 7);
    ai.getGeneralSession.mockRejectedValueOnce(new Error('General session unavailable'));
    await chatStore.resumeConversation(8, true, () => true);
    expect(chatStore.messages).toEqual([]);

    // Sending stays blocked while the fallback has no loaded conversation.
    await chatStore.sendMessage('Keep this draft private');
    expect(ai.chat).not.toHaveBeenCalled();

    ai.chat.mockResolvedValueOnce({ session_id: 11, message_id: 14, answer: 'New answer' });
    await chatStore.startNewGeneralChat();
    await chatStore.sendMessage('Fresh workspace question');
    expect(ai.chat).toHaveBeenCalledExactlyOnceWith(
      'Fresh workspace question',
      undefined,
      11,
      undefined,
      12
    );
    expect(chatStore.messages.map(({ content }) => content)).toEqual([
      'Fresh workspace question',
      'New answer',
    ]);
  });
});
