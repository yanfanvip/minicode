import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import {
  type Session,
  type MessageWithParts,
  type ModelInfo,
  listSessions,
  createSession,
  getMessages,
  getMessagesAfter,
  getMessage,
  sendPrompt,
  retryPrompt,
  getModels,
  updateSession,
  abortSession,
  setModelPreference,
  deleteModelPreference,
} from '../api/client';
import { useServer } from './server';
import {
  type SessionMode,
  sessionTypeToMode,
  modeToAgent,
  loadStoredSessionMode,
  SESSION_MODE_STORAGE_KEY,
} from '../lib/session-mode';
import { setPersistedWorkspace } from '../lib/workspace';
import {
  readStoredModelId,
  resolveSelectedModelId,
  writeStoredModelId,
} from '../lib/model-selection';
import {
  MESSAGE_PAGE_SIZE,
  hasMoreFromLatestFetch,
  oldestMessageId,
} from '../lib/message-pagination';
import { reasoningUI, type ReasoningMode, DEFAULT_REASONING_MODE } from '../lib/reasoning-mode';

function shallowEqualPart(a: any, b: any): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  if (a.type !== b.type) return false;
  if (a.updatedAt !== b.updatedAt) return false;
  // When timestamps match, the server hasn't modified the part — skip deep
  // data comparison to avoid JSON.stringify stack overflow on large tool output.
  return true;
}

function shallowEqualMessage(a: MessageWithParts, b: MessageWithParts): boolean {
  if (a === b) return true;
  if (a.info.id !== b.info.id) return false;
  if (a.info.finish !== b.info.finish) return false;
  if (a.info.error !== b.info.error) return false;
  const ap = a.parts || [];
  const bp = b.parts || [];
  if (ap.length !== bp.length) return false;
  for (let i = 0; i < ap.length; i++) {
    if (!shallowEqualPart(ap[i], bp[i])) return false;
  }
  return true;
}

interface SessionContextValue {
  sessions: () => Session[];
  activeSession: () => Session | null;
  messages: () => MessageWithParts[];
  loading: () => boolean;
  hasRunningTools: () => boolean;
  compacted: () => boolean;
  models: () => ModelInfo[];
  selectedModel: () => string;
  selectModel: (modelId: string) => void;
  sessionMode: () => SessionMode;
  selectMode: (mode: SessionMode) => void;
  reasoningMode: () => ReasoningMode;
  setReasoningMode: (mode: ReasoningMode) => void;
  reasoningUI: () => 'toggle' | 'effort' | null;
  selectSession: (id: string) => Promise<void>;
  newSession: (model?: string, sessionType?: string) => Promise<Session>;
  prompt: (content: string) => Promise<void>;
  retryMessage: (messageId: string) => Promise<void>;
  abort: () => Promise<void>;
  refreshModels: () => Promise<void>;
  toggleModel: (model: ModelInfo, enabled: boolean) => Promise<void>;
  addCustomModel: (id: string, providerId: string, displayName: string) => Promise<void>;
  removeCustomModel: (id: string) => Promise<void>;
  refresh: () => void;
  memorySavedTokens: () => number;
  hasMoreMessages: () => boolean;
  loadingMore: () => boolean;
  loadMoreMessages: () => Promise<void>;
}

const SessionContext = createContext<SessionContextValue>();

export const SessionProvider: ParentComponent = (props) => {
  const server = useServer();
  const [sessions, setSessions] = createSignal<Session[]>([]);
  const [activeSession, setActiveSession] = createSignal<Session | null>(null);
  const [memorySavedTokens, setMemorySavedTokens] = createSignal(0);
  const [messagesRaw, setMessagesRaw] = createSignal<MessageWithParts[]>([]);
  const messages = messagesRaw;
  // Pagination: track whether there are more (older) messages to load.
  const [hasMore, setHasMore] = createSignal(true);
  const [loadingMore, setLoadingMore] = createSignal(false);

  function syncHasMoreFromLatestFetch(msgs: MessageWithParts[]) {
    const sessionId = activeSession()?.id;
    if (!sessionId) return;
    setHasMore(hasMoreFromLatestFetch(messagesRaw(), msgs, sessionId));
  }
  // Version counter: incremented on each session selection.
  // SSE handler ignores any event whose version doesn't match — this prevents
  // a race where an SSE event from a previous selection arrives after the new
  // session's API response overwrites the value.

  // Merge incoming messages with the existing array, keeping object references
  // for unchanged entries so SolidJS's <For> doesn't re-render the whole list
  // on every poll tick. Never merge across sessions — always verify we're updating
  // the same session before merging.
  // Uses functional updater to avoid stale reads when polling and SSE update concurrently.
  const mergeMessages = (prev: MessageWithParts[], incoming: MessageWithParts[]): MessageWithParts[] => {
    const currentSessionId = activeSession()?.id;

    // Safety check: if session changed or no messages yet, don't merge — just use incoming
    if (!prev || prev.length === 0 || !currentSessionId) {
      return incoming.map((m) => ({ info: m.info, parts: m.parts || [] }));
    }

    // Verify all messages are for the current session before merging
    for (const msg of incoming) {
      if (msg.info.sessionId !== currentSessionId) {
        // Message is for a different session — don't merge, return as-is
        return incoming.map((m) => ({ info: m.info, parts: m.parts || [] }));
      }
    }

    // Safe to merge now — all messages are for current session
    const incomingIds = new Set(incoming.map((m) => m.info.id));
    const prevById = new Map(prev.map((m) => [m.info.id, m]));
    const merged = incoming.map((m) => {
      const normalized = { info: m.info, parts: m.parts || [] };
      const existing = prevById.get(m.info.id);
      if (!existing) return normalized;
      if (shallowEqualMessage(existing, normalized)) return existing;
      // Preserve part references for parts that didn't change
      const newParts = normalized.parts.map((p) => {
        const prevPart = (existing.parts || []).find((pp) => pp.id === p.id);
        if (prevPart && shallowEqualPart(prevPart, p)) return prevPart;
        return p;
      });
      return { info: m.info, parts: newParts };
    });

    // Preserve older messages loaded by the user (via scroll-up / loadMore)
    // that aren't included in the current fetch (which only returns the latest page).
    // Filter out temp messages (from optimistic prompt) — they'll be replaced by
    // the real message in the incoming set.
    const olderMsgs = prev.filter(
      (m) => !incomingIds.has(m.info.id) && !m.info.id.startsWith('temp-'),
    );
    if (olderMsgs.length > 0) {
      // Ensure correct ordering: split olderMsgs into messages that are genuinely
      // older than the oldest incoming message, and any stragglers that are newer
      // (e.g. added via mergeSingleMessage during a race with the full fetch).
      if (incoming.length > 0) {
        const oldestIncomingId = incoming[0].info.id;
        const trulyOlder: MessageWithParts[] = [];
        const newerStragglers: MessageWithParts[] = [];
        for (const m of olderMsgs) {
          if (m.info.id < oldestIncomingId) {
            trulyOlder.push(m);
          } else {
            newerStragglers.push(m);
          }
        }
        return [...trulyOlder, ...merged, ...newerStragglers];
      }
      return [...olderMsgs, ...merged];
    }
    return merged;
  };

  const setMessages = (next: MessageWithParts[] | ((prev: MessageWithParts[]) => MessageWithParts[])) => {
    if (typeof next === 'function') {
      // Use functional updater so mergeMessages reads the latest state
      setMessagesRaw((prev) => mergeMessages(prev, (next as (prev: MessageWithParts[]) => MessageWithParts[])(prev)));
    } else {
      setMessagesRaw((prev) => mergeMessages(prev, next));
    }
  };

  // Incremental merge: replace a single message in-place by ID, or append if new.
  // Also filters out any temp messages (optimistic placeholders) once a real message
  // with the same role arrives — this prevents the temp and real user messages from
  // coexisting during races between SSE/polling and the prompt flow.
  const mergeSingleMessage = (updated: MessageWithParts) => {
    setMessagesRaw((prev) => {
      // When a real user message arrives, remove any temp user messages
      let filtered = prev;
      if (updated.info.role === 'user' && !updated.info.id.startsWith('temp-')) {
        filtered = prev.filter((m) => !m.info.id.startsWith('temp-'));
      }
      const idx = filtered.findIndex((m) => m.info.id === updated.info.id);
      if (idx >= 0) {
        if (shallowEqualMessage(filtered[idx], updated)) return filtered;
        const next = [...filtered];
        next[idx] = updated;
        return next;
      }
      return [...filtered, updated];
    });
  };

  // Incremental merge: append only messages whose IDs don't already exist.
  // Also filters out temp messages (optimistic placeholders) when real messages arrive,
  // preventing the temp and real user messages from coexisting.
  const mergeNewMessages = (newMsgs: MessageWithParts[]) => {
    if (newMsgs.length === 0) return;
    setMessagesRaw((prev) => {
      // If any real (non-temp) messages are being added, remove temp placeholders
      const hasReal = newMsgs.some((m) => !m.info.id.startsWith('temp-'));
      const cleaned = hasReal
        ? prev.filter((m) => !m.info.id.startsWith('temp-'))
        : prev;
      const existingIds = new Set(cleaned.map((m) => m.info.id));
      const toAppend = newMsgs.filter((m) => !existingIds.has(m.info.id));
      if (toAppend.length === 0) return cleaned;
      return [...cleaned, ...toAppend];
    });
  };
  // Track which session is currently loading (not a global flag)
  const [loadingSessionId, setLoadingSessionId] = createSignal<string>('');
  // Compute loading state: true only if active session is the one loading
  const loading = () => loadingSessionId() === activeSession()?.id && loadingSessionId() !== '';

  // Helper: check if a single message has tool parts with running/pending status.
  function hasToolPartsRunning(msg: MessageWithParts): boolean {
    if (!msg.parts) return false;
    for (const part of msg.parts) {
      if (part.type === 'tool') {
        try {
          const toolData = JSON.parse(typeof part.data === 'string' ? part.data : JSON.stringify(part.data));
          const status = toolData?.state?.status;
          if (status === 'running' || status === 'pending') {
            return true;
          }
        } catch (_e) {
          // Ignore parse errors
        }
      }
    }
    return false;
  }

  // Check if any tools are currently running or pending.
  // Only the last assistant message's tool parts are checked when finish is set
  // (stop/error/aborted), because earlier iterations' tool parts are always
  // completed before the loop continues. This prevents stale "pending" statuses
  // from earlier iterations (e.g. missed SSE events) from keeping the UI stuck
  // in a "thinking" state after the loop is done.
  const hasRunningTools = (): boolean => {
    const msgs = messagesRaw();
    // Find the last assistant message
    for (let i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].info.role === 'assistant') {
        const finish = msgs[i].info.finish;
        // If the last assistant message finished with error or aborted,
        // all tool statuses are stale — the loop won't update them.
        if (finish === 'error' || finish === 'aborted') return false;
        // If finish is set (stop), check only this message's tool parts.
        // Earlier iterations' tools are guaranteed completed before the next
        // assistant message is created.
        if (finish === 'stop') return hasToolPartsRunning(msgs[i]);
        // No finish yet (still streaming) — fall through to check all messages
        break;
      }
    }
    // Still streaming: check all messages for running/pending tools
    for (const msg of msgs) {
      if (hasToolPartsRunning(msg)) return true;
    }
    return false;
  };

  // Transient flag: true for 5 s after the server auto-compacts the context window
  const [compacted, setCompacted] = createSignal(false);
  let compactedTimer: ReturnType<typeof setTimeout> | null = null;

  const [models, setModels] = createSignal<ModelInfo[]>([]);
  // In-memory override while the user changes model on the active session.
  // Persisted preference lives in localStorage (read via readStoredModelId).
  const [pendingModel, setPendingModel] = createSignal<string>('');
  const [pendingMode, setPendingMode] = createSignal<SessionMode>(loadStoredSessionMode());
  // Two-tier polling:
  //   fastPollInterval — 3 s, runs only while the agent loop is active
  //   bgPollInterval   — 15 s, always runs for the active session so the UI
  //                      stays in sync even when the loop is idle or SSE drops
  let fastPollInterval: ReturnType<typeof setInterval> | null = null;
  let bgPollInterval: ReturnType<typeof setInterval> | null = null;
  let lastSSEUpdate = 0; // timestamp of last SSE-driven message refresh

  // Load models on mount
  getModels()
    .then((list) => setModels(list || []))
    .catch((e) => console.error('load models failed:', e));

  const selectedModel = (): string =>
    resolveSelectedModelId({
      models: models(),
      pendingModel: pendingModel(),
      entityModel: activeSession()?.model,
      storedModel: readStoredModelId(),
    });

  const sessionMode = (): SessionMode => {
    const sess = activeSession();
    if (sess?.sessionType) return sessionTypeToMode(sess.sessionType);
    return pendingMode();
  };

  const [reasoningMode, setReasoningMode] = createSignal<ReasoningMode>(DEFAULT_REASONING_MODE);

  const reasoningUIForModel = (): 'toggle' | 'effort' | null => {
    const id = selectedModel();
    const model = models().find((m) => m.id === id);
    return reasoningUI(model?.providerType);
  };

  function reasoningModeParam(): string | undefined {
    if (!reasoningUIForModel()) return undefined;
    return reasoningMode();
  }

  async function selectMode(mode: SessionMode) {
    setPendingMode(mode);
    try { localStorage.setItem(SESSION_MODE_STORAGE_KEY, mode); } catch (_e) { /* ignore */ }
    const sess = activeSession();
    if (!sess) return;
    try {
      const updated = await updateSession(sess.id, { sessionType: mode });
      setActiveSession(updated);
    } catch (e) {
      console.error('update session mode failed:', e);
    }
  }

  async function selectModel(modelId: string) {
    // Set pendingModel immediately (optimistic) so selectedModel() reflects the change
    // before the network request completes — prevents the old model from being sent if
    // the user sends a prompt quickly after changing the model.
    setPendingModel(modelId);
    writeStoredModelId(modelId);
    const sess = activeSession();
    if (!sess) return;
    try {
      const updated = await updateSession(sess.id, { model: modelId });
      setActiveSession(updated);
    } catch (e) {
      console.error('update model failed:', e);
    }
  }

  async function refresh() {
    const dir = server.directory();
    if (!dir) return;
    try {
      const list = await listSessions(dir);
      setSessions(list);
    } catch (e) {
      console.error('refresh sessions failed:', e);
    }
  }

  async function abort() {
    const sess = activeSession();
    if (!sess) return;

    // Stop the fast poll and clear loading state immediately.
    // The background poll keeps running so the session stays in sync.
    stopFastPoll();
    setLoadingSessionId('');

    try {
      // Tell server to cancel the request and all tool calls
      await abortSession(sess.id);
      console.info('abort request sent to server');
    } catch (e) {
      console.error('abort request failed:', e);
    }

    // Refresh messages to pick up the "aborted" finish state and cancelled tool calls
    try {
      const msgs = await getMessages(sess.id);
      setMessages(msgs);
      syncHasMoreFromLatestFetch(msgs);
    } catch (e) {
      console.error('refresh after abort failed:', e);
    }
  }

  async function refreshModels() {
    try {
      const list = await getModels();
      setModels(list || []);
    } catch (e) {
      console.error('refresh models failed:', e);
    }
  }

  async function toggleModel(model: ModelInfo, enabled: boolean) {
    try {
      const updated = await setModelPreference({
        id: model.id,
        providerId: model.providerId,
        displayName: model.name,
        enabled,
        isCustom: model.isCustom,
      });
      setModels(updated || []);
    } catch (e) {
      console.error('toggle model failed:', e);
    }
  }

  async function addCustomModel(id: string, providerId: string, displayName: string) {
    try {
      const updated = await setModelPreference({
        id,
        providerId,
        displayName: displayName || id,
        enabled: true,
        isCustom: true,
      });
      setModels(updated || []);
    } catch (e) {
      console.error('add custom model failed:', e);
    }
  }

  async function removeCustomModel(id: string) {
    try {
      await deleteModelPreference(id);
      await refreshModels();
    } catch (e) {
      console.error('remove custom model failed:', e);
    }
  }

  async function selectSession(id: string) {
    const prevId = activeSession()?.id;
    const switching = prevId != null && prevId !== id;

    // Cancel any pending SSE refresh from previous session
    if (sseRefreshDebounce) {
      clearTimeout(sseRefreshDebounce);
      sseRefreshDebounce = null;
    }

    // Find in local list, or create a stub
    let session = sessions().find((s) => s.id === id);
    if (!session) {
      const current = activeSession();
      session = current?.id === id
        ? current
        : { id, projectId: '', directory: server.directory(), title: '加载中...', createdAt: Date.now(), updatedAt: Date.now() };
    }
    setActiveSession(session);
    if (session.directory) {
      setPersistedWorkspace(session.directory);
    }

    // Clear in-memory override when switching to a different session.
    if (switching) {
      setMemorySavedTokens(session.memoryTokensSaved ?? 0);
      setPendingModel('');
      setPendingMode(sessionTypeToMode(session.sessionType));
    }

    // Stop any existing polling from previous session when switching
    if (switching) {
      stopPolling();
      setLoadingSessionId('');
      setCompacted(false);
      if (compactedTimer) { clearTimeout(compactedTimer); compactedTimer = null; }
      setMessagesRaw([]);
      setHasMore(true);
    }
    // Re-entering the same session keeps cached messages and refreshes in place.
    try {
      const msgs = await getMessages(id);
      setMessages(msgs);
      syncHasMoreFromLatestFetch(msgs);

      // Fetch the authoritative session record so we have the real memoryTokensSaved,
      // not the potentially-stale cached value.
      const sessionsList = await listSessions(server.directory());
      setSessions(sessionsList);
      const fresh = sessionsList.find((s) => s.id === id);
      if (fresh) {
        setActiveSession(fresh);
        setMemorySavedTokens(fresh.memoryTokensSaved ?? 0);
        setPendingMode(sessionTypeToMode(fresh.sessionType));
      }

      // Always keep a background poll so the session stays in sync
      startBgPoll(id);

      // Upgrade to fast poll if the agent loop is still running
      if (isAgentLoopActive(msgs)) {
        setLoadingSessionId(id);
        startPolling(id);
      }
    } catch (e) {
      console.error('load messages failed:', e);
    }
  }

  async function loadMoreMessages() {
    const sess = activeSession();
    if (!sess || loadingMore() || !hasMore()) return;
    const oldestId = oldestMessageId(messagesRaw(), sess.id);
    if (!oldestId) return;
    setLoadingMore(true);
    try {
      const older = await getMessages(sess.id, oldestId);
      // Guard: if the session changed while we were fetching, discard the result
      // to avoid cross-session contamination.
      if (activeSession()?.id !== sess.id) return;
      if (older.length === 0) {
        setHasMore(false);
        return;
      }
      // Prepend older messages, deduplicating against the current state
      // (which may have been updated by a poll/SSE during the await).
      let appended = 0;
      setMessagesRaw((prev) => {
        const existingIds = new Set(prev.map((m) => m.info.id));
        const deduped = older.filter((m) => !existingIds.has(m.info.id));
        appended = deduped.length;
        if (deduped.length === 0) return prev;
        return [...deduped, ...prev];
      });
      if (appended === 0) {
        setHasMore(false);
        return;
      }
      // If we got fewer than a full page, no more messages to load.
      if (older.length < MESSAGE_PAGE_SIZE) {
        setHasMore(false);
      }
    } catch (e) {
      console.error('load more messages failed:', e);
    } finally {
      setLoadingMore(false);
    }
  }

  async function newSession(model?: string, sessionType?: string) {
    stopPolling();
    setLoadingSessionId('');
    setCompacted(false);
    if (compactedTimer) { clearTimeout(compactedTimer); compactedTimer = null; }
    const mode = sessionType || pendingMode();
    const session = await createSession(server.directory(), model || selectedModel(), mode);
    setSessions((prev) => [session, ...prev]);
    setActiveSession(session);
    if (session.directory) {
      setPersistedWorkspace(session.directory);
    }
    setPendingMode(sessionTypeToMode(session.sessionType));
    setMessagesRaw([]);
    return session;
  }

  function stopFastPoll() {
    if (fastPollInterval) {
      clearInterval(fastPollInterval);
      fastPollInterval = null;
    }
  }

  function stopBgPoll() {
    if (bgPollInterval) {
      clearInterval(bgPollInterval);
      bgPollInterval = null;
    }
  }

  function stopPolling() {
    stopFastPoll();
    stopBgPoll();
  }

  // Background poll: always active for the current session (15 s interval).
  // Keeps the message list in sync when SSE events are missed or the loop is idle.
  // Uses incremental fetching: only fetches new messages since last known.
  function startBgPoll(sessionId: string) {
    stopBgPoll();
    bgPollInterval = setInterval(async () => {
      if (activeSession()?.id !== sessionId) {
        stopBgPoll();
        return;
      }
      try {
        const currentMsgs = messagesRaw();
        const lastId = currentMsgs.at(-1)?.info.id;
        if (lastId) {
          const newMsgs = await getMessagesAfter(sessionId, lastId);
          if (activeSession()?.id !== sessionId) return;
          mergeNewMessages(newMsgs);
        } else {
          const msgs = await getMessages(sessionId);
          if (activeSession()?.id !== sessionId) return;
          setMessages(msgs);
        }
      } catch (_e) {
        // background — non-critical, ignore errors
      }
    }, 15_000);
  }

  // Check if the agent loop is still active by looking at the last assistant message
  // and whether any tools are still running. A tool-result user message (role=user
  // with tool parts) is created BETWEEN loop iterations — the loop is still running,
  // it just hasn't created the next assistant message yet.
  function isAgentLoopActive(msgs: MessageWithParts[]): boolean {
    // Any running/pending tools means the loop is active
    if (messagesHaveRunningTools(msgs)) return true;
    // If the last message is a user text message (not a tool-result message), the loop
    // has received the prompt but hasn't created an assistant response yet — still active.
    if (msgs.length > 0) {
      const last = msgs[msgs.length - 1];
      if (last.info.role === 'user') {
        const hasText = (last.parts || []).some((p) => p.type === 'text');
        if (hasText) return true;
      }
    }
    // Scan from the end for the last assistant message
    for (let i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].info.role === 'assistant') {
        // Unfinished assistant = still streaming
        if (!msgs[i].info.finish && !msgs[i].info.error) return true;
        // Finished with "stop" or "error" = loop is done
        // Finished with "tool_calls" = loop will continue (but tools should have been caught above)
        if (msgs[i].info.finish === 'tool_calls') return true;
        // finish === "stop" or "error" or "aborted" — loop is done
        return false;
      }
    }
    // No assistant message yet — loop might not have started
    return false;
  }

  // Check if any message in the list has a tool part that is still running or pending.
  // Uses the same logic as hasRunningTools: only the last assistant message's tool
  // parts are checked when finish is set, preventing stale tool statuses from
  // earlier iterations from blocking the loop-active detection.
  function messagesHaveRunningTools(msgs: MessageWithParts[]): boolean {
    // Find the last assistant message
    for (let i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].info.role === 'assistant') {
        const finish = msgs[i].info.finish;
        if (finish === 'error' || finish === 'aborted') return false;
        if (finish === 'stop') return hasToolPartsRunning(msgs[i]);
        // No finish yet (still streaming) — fall through to check all messages
        break;
      }
    }
    // Still streaming: check all messages for running/pending tools
    for (const msg of msgs) {
      if (hasToolPartsRunning(msg)) return true;
    }
    return false;
  }

  // Fast poll: 3 s, runs only while the agent loop is active.
  // Stops itself (reverts to background poll) when the loop is done.
  // Uses incremental fetching: only fetches new messages and the latest state
  // of the last message (for finish state / part updates during streaming).
  function startPolling(sessionId: string) {
    stopFastPoll();
    fastPollInterval = setInterval(async () => {
      try {
        if (activeSession()?.id !== sessionId) {
          stopFastPoll();
          return;
        }
        // Skip if SSE delivered a fresh update in the last 2 s
        if (Date.now() - lastSSEUpdate < 2000) {
          return;
        }

        const currentMsgs = messagesRaw();
        const lastId = currentMsgs.at(-1)?.info.id;

        if (lastId) {
          // Fetch only new messages since last known
          const newMsgs = await getMessagesAfter(sessionId, lastId);
          if (activeSession()?.id !== sessionId) return;
          mergeNewMessages(newMsgs);

          // Fetch latest state of the last message (for finish state / streaming parts)
          try {
            const lastMsg = await getMessage(sessionId, lastId);
            if (activeSession()?.id !== sessionId) return;
            mergeSingleMessage(lastMsg);
          } catch { /* message may not exist yet */ }
        } else {
          // No messages yet — do a full fetch
          const msgs = await getMessages(sessionId);
          if (activeSession()?.id !== sessionId) return;
          setMessages(msgs);
        }

        // Re-check loop state after merges
        const loopActive = isAgentLoopActive(messagesRaw());

        if (!loopActive) {
          setLoadingSessionId('');
          stopFastPoll(); // background poll keeps running
        } else {
          if (loadingSessionId() !== sessionId) {
            setLoadingSessionId(sessionId);
          }
        }
      } catch (e) {
        console.error('poll messages failed:', e);
      }
    }, 3000);
  }

  async function prompt(content: string) {
    const session = activeSession();
    if (!session) return;
    setLoadingSessionId(session.id);

    // Optimistic: add user message immediately
    const tempUserMsg: MessageWithParts = {
      info: {
        id: 'temp-' + Date.now(),
        sessionId: session.id,
        role: 'user',
        createdAt: Date.now(),
      },
      parts: [{
        id: 'temp-part-' + Date.now(),
        messageId: 'temp-' + Date.now(),
        sessionId: session.id,
        type: 'text',
        data: { text: content },
        createdAt: Date.now(),
        updatedAt: Date.now(),
      }],
    };
    setMessages((prev) => [...prev, tempUserMsg]);

    try {
      await sendPrompt(
        session.id,
        content,
        selectedModel(),
        window.innerWidth,
        window.innerHeight,
        modeToAgent(sessionMode()),
        reasoningModeParam(),
      );
      // Immediately fetch to get the real user message + start seeing assistant
      const msgs = await getMessages(session.id);
      setMessages(msgs);
      syncHasMoreFromLatestFetch(msgs);
      // Ensure background poll is running, then start the fast poll for the loop
      startBgPoll(session.id);
      startPolling(session.id);
    } catch (e) {
      console.error('send prompt failed:', e);
      setLoadingSessionId('');
      // Remove the optimistic temp message on error — if the prompt was actually
      // sent to the server, the real message will arrive via SSE/polling.
      setMessagesRaw((prev) => {
        const filtered = prev.filter((m) => !m.info.id.startsWith('temp-'));
        return filtered.length === prev.length ? prev : filtered;
      });
    }
  }

  async function retryMessage(messageId: string) {
    const session = activeSession();
    if (!session) return;
    setLoadingSessionId(session.id);
    try {
      await retryPrompt(session.id, messageId, {
        model: selectedModel(),
        agent: modeToAgent(sessionMode()),
        viewportWidth: window.innerWidth,
        viewportHeight: window.innerHeight,
        reasoningMode: reasoningModeParam(),
      });
      const msgs = await getMessages(session.id);
      setMessages(msgs);
      syncHasMoreFromLatestFetch(msgs);
      startBgPoll(session.id);
      startPolling(session.id);
    } catch (e) {
      console.error('retry prompt failed:', e);
      setLoadingSessionId('');
    }
  }

  // Load sessions on mount
  createEffect(on(server.directory, (dir) => {
    if (dir) refresh();
  }));

  // On SSE reconnect, immediately re-fetch the active session so any messages
  // that arrived while the connection was down are not missed.
  createEffect(on(server.connected, (isConnected) => {
    if (!isConnected) return;
    const sess = activeSession();
    if (!sess) return;
    getMessages(sess.id).then((msgs) => {
      if (activeSession()?.id !== sess.id) return;
      setMessages(msgs);
      syncHasMoreFromLatestFetch(msgs);
      lastSSEUpdate = Date.now();
    }).catch(() => {});
  }));

  // SSE-driven real-time updates: when the backend publishes message.updated
  // or message.part.updated events for the active session, fetch fresh messages
  // immediately instead of waiting for the next poll tick.
  let sseRefreshDebounce: ReturnType<typeof setTimeout> | null = null;
  // Accumulate message IDs across rapid SSE events within the debounce window.
  // Without this, only the LAST event's messageId is fetched, causing intermediate
  // message updates to be lost (messages appear "cut in half" during streaming).
  let pendingSSEMessageIds: Set<string> = new Set();
  let pendingSSESessionId: string = '';
  createEffect(on([server.eventTick, activeSession], ([_tick, sess]) => {
    // Cancel any pending SSE refresh from a previous session
    if (sseRefreshDebounce) {
      clearTimeout(sseRefreshDebounce);
      sseRefreshDebounce = null;
    }
    if (!sess) return;
    const last = server.lastEvent();
    if (!last) return;

    // Handle loop.done: the backend explicitly signals that the agent loop finished.
    // This is the most reliable way to detect completion — clear loading state immediately.
    if (last.type === 'loop.done') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        // Fetch final messages then clear loading
        getMessages(sess.id).then((msgs) => {
          if (activeSession()?.id !== sess.id) return;
          setMessages(msgs);
          syncHasMoreFromLatestFetch(msgs);
          lastSSEUpdate = Date.now();
          setLoadingSessionId('');
          stopFastPoll(); // background poll keeps running
        }).catch((e) => {
          console.error('loop.done refresh failed:', e);
          // Clear loading even on fetch failure — the loop IS done
          setLoadingSessionId('');
          stopFastPoll(); // background poll keeps running
        });
      }
      return;
    }

    // Handle loop.compacted: context was auto-trimmed to fit the model's window
    if (last.type === 'loop.compacted') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        if (compactedTimer) clearTimeout(compactedTimer);
        setCompacted(true);
        compactedTimer = setTimeout(() => setCompacted(false), 5000);
      }
      return;
    }

    if (last.type !== 'message.updated' && last.type !== 'message.part.updated') return;
    // Only refresh if the event is for the active session
    const evtSessionId = last.properties?.sessionId || last.properties?.id;
    if (evtSessionId && evtSessionId !== sess.id) return;
    // Extract the specific message ID from the event for incremental fetch
    const evtMessageId = last.type === 'message.updated'
      ? (last.properties?.id as string | undefined)
      : (last.properties?.messageId as string | undefined);

    // Accumulate message IDs across the debounce window so we fetch ALL changed
    // messages, not just the last one.  Reset the set when the session changes.
    if (pendingSSESessionId !== sess.id) {
      pendingSSEMessageIds = new Set();
      pendingSSESessionId = sess.id;
    }
    if (evtMessageId) {
      pendingSSEMessageIds.add(evtMessageId);
    }

    // Capture current session ID to detect if session changes before timer fires
    const targetSessionId = sess.id;
    // Debounce: coalesce rapid bursts of events into a single fetch
    sseRefreshDebounce = setTimeout(async () => {
      // Guard: if the user switched sessions while the timer was pending, discard
      if (activeSession()?.id !== targetSessionId) return;
      try {
        const ids = [...pendingSSEMessageIds];
        pendingSSEMessageIds = new Set();
        if (ids.length > 0) {
          if (ids.length <= 3) {
            // Few messages changed — fetch each individually
            for (const id of ids) {
              try {
                const msg = await getMessage(targetSessionId, id);
                if (activeSession()?.id !== targetSessionId) return;
                mergeSingleMessage(msg);
              } catch {
                // individual message may have been deleted; skip
              }
            }
          } else {
            // Many messages changed — fall back to a full fetch
            const msgs = await getMessages(targetSessionId);
            if (activeSession()?.id !== targetSessionId) return;
            setMessages(msgs);
            syncHasMoreFromLatestFetch(msgs);
          }
        }
        lastSSEUpdate = Date.now();
        // Don't clear loading here — loop.done is the authoritative completion signal.
        // Clearing on message.updated causes premature unblocking when the server
        // writes finish="stop" to the assistant message before executing tool calls.
      } catch (e) {
        console.error('SSE-triggered refresh failed:', e);
      }
    }, 150);
  }));

  // SSE handler for memory.savings.  Use the numeric event-tick to guard against
  // re-reactive firings (e.g. on activeSession change) that would otherwise
  // double-count a delta against the freshly-fetched persisted value.
  let lastProcessedMemoryTick = 0;
  createEffect(on(server.eventTick, (tick) => {
    if (tick === lastProcessedMemoryTick) return;
    lastProcessedMemoryTick = tick;

    const sess = activeSession();
    if (!sess) return;
    const last = server.lastEvent();
    if (!last || last.type !== 'memory.savings') return;
    const evtSessionId = (last.properties as any)?.sessionId;
    if (!evtSessionId || evtSessionId !== sess.id) return;
    const saved = Number((last.properties as any)?.savedTokens ?? 0);
    setMemorySavedTokens((prev) => prev + saved);
  }));

  const value: SessionContextValue = {
    sessions,
    activeSession,
    messages,
    loading,
    hasRunningTools,
    compacted,
    models,
    selectedModel,
    selectModel,
    sessionMode,
    selectMode,
    reasoningMode,
    setReasoningMode,
    reasoningUI: reasoningUIForModel,
    selectSession,
    newSession,
    prompt,
    retryMessage,
    abort,
    refreshModels,
    toggleModel,
    addCustomModel,
    removeCustomModel,
    refresh,
    memorySavedTokens,
    hasMoreMessages: hasMore,
    loadingMore,
    loadMoreMessages,
  };

  return (
    <SessionContext.Provider value={value}>
      {props.children}
    </SessionContext.Provider>
  );
};

export function useSession() {
  const ctx = useContext(SessionContext);
  if (!ctx) throw new Error('useSession must be used within SessionProvider');
  return ctx;
}