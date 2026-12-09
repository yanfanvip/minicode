import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on, onCleanup } from 'solid-js';
import {
  type Session,
  type MessageWithParts,
  type Part,
  type MessagePage,
  type ModelInfo,
  listSessions,
  createSession,
  getMessages,
  getMessagesAfter,
  getMessagesAround,
  getMessage,
  sendPrompt,
  retryPrompt,
  getModels,
  updateSession,
  abortSession,
  getSessionStatus,
  setModelPreference,
  deleteModelPreference,
  getPromptQueue,
  enqueuePrompt,
  updatePromptQueueItem,
  deletePromptQueueItem,
  sendNowPromptQueueItem,
  type PromptQueueItem,
  toolPartStatus,
  isTerminalToolStatus,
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
  newestMessageId,
  oldestMessageId,
} from '../lib/message-pagination';
import { reasoningUI, type ReasoningMode, DEFAULT_REASONING_MODE } from '../lib/reasoning-mode';
import { scrollToMessage } from '../lib/scroll-to-message';
import { FAST_POLL_MS, LOW_FREQ_POLL_MS } from '../lib/polling';

/** Info about an ongoing thinking-overflow retry, shown as a hint in the message area. */
export interface ThinkingRetryInfo {
  /** 'thinking' = 思考过长重试；'truncated' = 回复被输出预算截断、放大预算重试。 */
  kind: 'thinking' | 'truncated';
  attempt: number;
  /** 0 = 不限次数（重试不再中断任务，死循环检测兜底）。 */
  maxRetries: number;
  reasoningMode: string;
  backoffSeconds: number;
  /** kind='truncated' 时放大后的输出预算（tokens）。 */
  maxTokens?: number;
}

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
  /** Thinking-overflow retry hint shown at the current message. */
  thinkingRetry: () => ThinkingRetryInfo | null;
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
  prompt: (content: string, files?: Array<{fileName: string; mediaType: string; data: string}>) => Promise<void>;
  promptQueue: () => PromptQueueItem[];
  refreshPromptQueue: () => Promise<void>;
  updateQueuedPrompt: (itemId: string, content: string) => Promise<void>;
  removeQueuedPrompt: (itemId: string) => Promise<void>;
  sendNowQueuedPrompt: (itemId: string) => Promise<void>;
  retryMessage: (messageId: string) => Promise<void>;
  abort: () => Promise<void>;
  refreshModels: () => Promise<void>;
  toggleModel: (model: ModelInfo, enabled: boolean) => Promise<void>;
  addCustomModel: (id: string, providerId: string, displayName: string) => Promise<void>;
  removeCustomModel: (id: string) => Promise<void>;
  refresh: () => void;
  memorySavedTokens: () => number;
  hasMoreMessages: () => boolean;
  hasMoreOlderMessages: () => boolean;
  hasMoreNewerMessages: () => boolean;
  loadingMore: () => boolean;
  loadingOlder: () => boolean;
  loadingNewer: () => boolean;
  locating: () => boolean;
  loadMoreMessages: () => Promise<void>;
  loadMoreNewerMessages: () => Promise<void>;
  jumpToLatestMessages: () => Promise<void>;
  locateMessage: (messageId: string) => Promise<boolean>;
  /** Pin viewport to suppress stick-to-bottom (History locate / load-more). */
  pinView: (ms?: number) => void;
  /** True while History locate is pinning the viewport (suppress auto stick-to-bottom). */
  viewPinned: () => boolean;
  /** True when new messages exist below the current window (user scrolled into history). */
  hasPendingNewer: () => boolean;
}

const SessionContext = createContext<SessionContextValue>();

export const SessionProvider: ParentComponent = (props) => {
  const server = useServer();
  const [sessions, setSessions] = createSignal<Session[]>([]);
  const [activeSession, setActiveSession] = createSignal<Session | null>(null);
  const [promptQueue, setPromptQueue] = createSignal<PromptQueueItem[]>([]);
  const [memorySavedTokens, setMemorySavedTokens] = createSignal(0);
  const [messagesRaw, setMessagesRaw] = createSignal<MessageWithParts[]>([]);
  const messages = messagesRaw;
  const [hasMoreOlder, setHasMoreOlder] = createSignal(false);
  const [hasMoreNewer, setHasMoreNewer] = createSignal(false);
  const [loadingOlder, setLoadingOlder] = createSignal(false);
  const [loadingNewer, setLoadingNewer] = createSignal(false);
  const [locating, setLocating] = createSignal(false);
  const [viewPinned, setViewPinned] = createSignal(false);
  let viewPinTimer: ReturnType<typeof setTimeout> | null = null;

  function beginViewPin(ms = 2500) {
    setViewPinned(true);
    if (viewPinTimer) clearTimeout(viewPinTimer);
    viewPinTimer = setTimeout(() => {
      setViewPinned(false);
      viewPinTimer = null;
    }, ms);
  }

  const pinView = (ms?: number) => beginViewPin(ms ?? 2500);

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

  function replaceMessageWindow(page: MessagePage) {
    setMessagesRaw(page.items);
    setHasMoreOlder(page.hasMoreOlder);
    setHasMoreNewer(page.hasMoreNewer);
  }

  async function refreshCurrentMessageWindow(sessionId: string) {
    // Mid-history: only probe whether newer messages exist — never replace the window.
    if (hasMoreNewer()) {
      const newestId = newestMessageId(messagesRaw(), sessionId);
      if (!newestId) return;
      const page = await getMessagesAfter(sessionId, newestId);
      if (activeSession()?.id !== sessionId) return;
      if (page.items.length > 0) setHasMoreNewer(true);
      return;
    }

    // At tail: incremental pull after the newest id (+ refresh last message in place).
    // Do NOT replace the whole window — that causes full-list flash during streaming.
    const newestId = newestMessageId(messagesRaw(), sessionId);
    if (newestId) {
      const page = await getMessagesAfter(sessionId, newestId);
      if (activeSession()?.id !== sessionId) return;
      mergeNewMessages(page.items);
      try {
        const lastMsg = await getMessage(sessionId, newestId);
        if (activeSession()?.id !== sessionId) return;
        mergeSingleMessage(lastMsg);
      } catch { /* ignore */ }
      return;
    }

    // Empty window — one-shot full load.
    const page = await getMessages(sessionId);
    if (activeSession()?.id !== sessionId) return;
    replaceMessageWindow({ ...page, hasMoreNewer: false });
  }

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
        // Snapshot race guard: a REST snapshot read before a fresh inline
        // update can arrive late and must not roll a finished tool
        // (completed/error) back to a spinner.
        const prevPartById = new Map(filtered[idx].parts.map((p) => [p.id, p]));
        const mergedParts = updated.parts.map((p) => {
          const prevPart = prevPartById.get(p.id);
          if (prevPart && isTerminalToolStatus(toolPartStatus(prevPart)) &&
              !isTerminalToolStatus(toolPartStatus(p))) {
            return prevPart;
          }
          return p;
        });
        const next = [...filtered];
        next[idx] = { ...updated, parts: mergedParts };
        return next;
      }
      if (hasMoreNewer()) {
        return filtered;
      }
      return [...filtered, updated];
    });
  };

  // SSE fast-path 兜底：当 inline part 到达而所属消息尚未加载到前端时（典型如
  // ask_user 工具阻塞前、其 part 先于 assistant 消息骨架到达前端），part 会被
  // 静默丢弃，且 ask_user 阻塞后不再产生任何后续事件触发重拉，导致面板只能靠
  // 手动刷新/重新进入才显示。这里对缺失消息触发一次 REST 拉取补全，保证面板能
  // 及时出现。
  let missingPartFetchIds = new Set<string>();
  let missingPartFetchTimer: ReturnType<typeof setTimeout> | null = null;
  function scheduleMissingPartFetch(messageId: string) {
    missingPartFetchIds.add(messageId);
    if (missingPartFetchTimer) return;
    missingPartFetchTimer = setTimeout(() => {
      missingPartFetchTimer = null;
      const ids = [...missingPartFetchIds];
      missingPartFetchIds = new Set();
      const sessId = activeSession()?.id;
      if (!sessId) return;
      for (const id of ids) {
        if (activeSession()?.id !== sessId) return;
        getMessage(sessId, id)
          .then((msg) => {
            if (activeSession()?.id !== sessId) return;
            mergeSingleMessage(msg);
            notePushApplied();
          })
          .catch(() => {
            // 消息可能尚不存在或瞬时失败：忽略，等待后续事件再次触发。
          });
      }
    }, 100);
  }

  // Inline part update: merge a single Part into an existing message without
  // fetching the full message from the REST API. Used by the SSE fast path
  // when message.part.updated carries an inline "part" object.
  // Tracks the highest bus seq applied per part so stale out-of-order copies
  // (the same event is mirrored over SSE and WebSocket) cannot roll state back.
  const partAppliedSeq = new Map<string, number>();
  const mergeSinglePart = (updatedPart: Part, seq?: number) => {
    if (seq && seq > 0) {
      const applied = partAppliedSeq.get(updatedPart.id);
      if (applied !== undefined && seq < applied) return;
      partAppliedSeq.set(updatedPart.id, seq);
    }
    setMessagesRaw((prev) => {
      const idx = prev.findIndex((m) => m.info.id === updatedPart.messageId);
      if (idx < 0) {
        // Message not loaded in the frontend yet — fall back to a REST fetch so
        // the part isn't silently dropped (ask_user blocks with no follow-up).
        scheduleMissingPartFetch(updatedPart.messageId);
        return prev;
      }
      const msg = prev[idx];
      const partIdx = msg.parts.findIndex((p) => p.id === updatedPart.id);
      if (partIdx >= 0) {
        // Avoid unnecessary re-render if data is identical
        const existing = msg.parts[partIdx];
        if (existing.updatedAt === updatedPart.updatedAt &&
            JSON.stringify(existing.data) === JSON.stringify(updatedPart.data)) {
          return prev;
        }
        // Terminal-state monotonicity: a finished tool (completed/error) must
        // never be rolled back to pending/running by a stale update — this is
        // what made finished tool calls start spinning again.
        if (isTerminalToolStatus(toolPartStatus(existing)) &&
            !isTerminalToolStatus(toolPartStatus(updatedPart))) {
          return prev;
        }
        const newParts = [...msg.parts];
        newParts[partIdx] = updatedPart;
        const next = [...prev];
        next[idx] = { ...msg, parts: newParts };
        return next;
      }
      // Part not found — append it (shouldn't happen in normal flow, but
      // handles edge cases where part was created client-side optimistically)
      const next = [...prev];
      next[idx] = { ...msg, parts: [...msg.parts, updatedPart] };
      return next;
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
  const hasPendingNewer = () => hasMoreNewer();
  let lastPushApplied = 0;

  function notePushApplied() {
    lastPushApplied = Date.now();
    server.markPush();
  }

  async function syncRunningStatus(sessionId: string): Promise<boolean> {
    try {
      const st = await getSessionStatus(sessionId);
      if (activeSession()?.id !== sessionId) return st.running;
      if (st.running) {
        if (loadingSessionId() !== sessionId) setLoadingSessionId(sessionId);
        return true;
      }
      setLoadingSessionId('');
      stopFastPoll();
      return false;
    } catch {
      return loadingSessionId() === sessionId;
    }
  }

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

  /** Thinking-overflow retry info, shown as a hint above the current message. */
  const [thinkingRetry, setThinkingRetry] = createSignal<ThinkingRetryInfo | null>(null);
  let thinkingRetryTimer: ReturnType<typeof setTimeout> | null = null;

  const [models, setModels] = createSignal<ModelInfo[]>([]);
  // In-memory override while the user changes model on the active session.
  // Persisted preference lives in localStorage (read via readStoredModelId).
  const [pendingModel, setPendingModel] = createSignal<string>('');
  const [pendingMode, setPendingMode] = createSignal<SessionMode>(loadStoredSessionMode());
  // Two-tier polling:
  //   fastPollInterval — 2 s while agent loop is running (skip if push < 2s)
  //   bgPollInterval   — only while running as a slow safety net (30s)
  let fastPollInterval: ReturnType<typeof setInterval> | null = null;
  let bgPollInterval: ReturnType<typeof setInterval> | null = null;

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
      // Don't clobber the active session if the user switched away meanwhile.
      if (activeSession()?.id === sess.id) setActiveSession(updated);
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
      // Don't clobber the active session if the user switched away meanwhile.
      if (activeSession()?.id === sess.id) setActiveSession(updated);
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

    stopFastPoll();
    stopBgPoll();
    setLoadingSessionId('');

    try {
      await abortSession(sess.id);
      console.info('abort request sent to server');
    } catch (e) {
      console.error('abort request failed:', e);
    }

    try {
      await refreshCurrentMessageWindow(sess.id);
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

  // Transient failures during rapid switching would leave the sidebar highlight
  // on the new session while the message window still showed the old one — and
  // clicking the highlighted row again was a no-op (same pathname). Retry once.
  async function getMessagesWithRetry(id: string): Promise<MessagePage> {
    try {
      return await getMessages(id);
    } catch (e) {
      console.warn('load messages failed, retrying once:', e);
      return await getMessages(id);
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

    // Stop polling from previous session when switching. Do NOT clear messages to []
    // here — that flashes a blank list; replace atomically when the new page arrives.
    if (switching) {
      stopPolling();
      setLoadingSessionId('');
      setCompacted(false);
      setPromptQueue([]);
      if (compactedTimer) { clearTimeout(compactedTimer); compactedTimer = null; }
    }

    // Same session already on screen: keep the current window (incl. mid-history
    // hasMoreNewer). Only incremental-sync + status — never full replace.
    const alreadyShowing =
      !switching &&
      messagesRaw().length > 0 &&
      messagesRaw().some((m) => m.info.sessionId === id);

    try {
      if (!alreadyShowing) {
        const page = await getMessagesWithRetry(id);
        if (activeSession()?.id !== id) return;
        replaceMessageWindow({ ...page, hasMoreNewer: false });
      }

      // Fetch the authoritative session record so we have the real memoryTokensSaved,
      // not the potentially-stale cached value.
      const sessionsList = await listSessions(server.directory());
      setSessions(sessionsList);
      // Guard: during rapid switching, a slow response from an earlier
      // selectSession call must NOT write the stale session back as active —
      // that desynced the sidebar highlight from the rendered messages.
      if (activeSession()?.id !== id) return;
      const fresh = sessionsList.find((s) => s.id === id);
      if (fresh) {
        setActiveSession(fresh);
        setMemorySavedTokens(fresh.memoryTokensSaved ?? 0);
        setPendingMode(sessionTypeToMode(fresh.sessionType));
      }

      // Authoritative running status from server (not message finish heuristics).
      const running = await syncRunningStatus(id);
      if (activeSession()?.id !== id) return;
      if (running) {
        startBgPoll(id);
        startPolling(id);
      }
      await refreshPromptQueueFor(id);
    } catch (e) {
      console.error('load messages failed:', e);
    }
  }

  async function refreshPromptQueueFor(sessionId: string) {
    try {
      const items = await getPromptQueue(sessionId);
      if (activeSession()?.id !== sessionId) return;
      setPromptQueue(items || []);
    } catch (e) {
      console.error('load prompt queue failed:', e);
    }
  }

  async function refreshPromptQueue() {
    const sess = activeSession();
    if (!sess) {
      setPromptQueue([]);
      return;
    }
    await refreshPromptQueueFor(sess.id);
  }

  async function updateQueuedPrompt(itemId: string, content: string) {
    const sess = activeSession();
    if (!sess) return;
    const updated = await updatePromptQueueItem(sess.id, itemId, content);
    setPromptQueue((prev) => prev.map((p) => (p.id === itemId ? updated : p)));
  }

  async function removeQueuedPrompt(itemId: string) {
    const sess = activeSession();
    if (!sess) return;
    await deletePromptQueueItem(sess.id, itemId);
    setPromptQueue((prev) => prev.filter((p) => p.id !== itemId));
  }

  async function sendNowQueuedPrompt(itemId: string) {
    const sess = activeSession();
    if (!sess) return;
    // 不中断运行中的 agent：消息由后端标记，在下一步安全点插入当前任务
    // （steering）。仅当会话空闲时才立即启动新任务并需要恢复轮询。
    let started = false;
    try {
      const result = await sendNowPromptQueueItem(sess.id, itemId);
      if (activeSession()?.id !== sess.id) return;
      setPromptQueue(result.items || []);
      started = result.started === true;
      if (started) {
        setLoadingSessionId(sess.id);
        startBgPoll(sess.id);
        startPolling(sess.id);
        await refreshCurrentMessageWindow(sess.id);
      }
    } catch (e) {
      console.error('send-now queued prompt failed:', e);
      if (started) setLoadingSessionId('');
    }
  }

  async function loadMoreOlderMessages() {
    const sess = activeSession();
    if (!sess || loadingOlder() || !hasMoreOlder()) return;
    const oldestId = oldestMessageId(messagesRaw(), sess.id);
    if (!oldestId) {
      setHasMoreOlder(false);
      return;
    }
    setLoadingOlder(true);
    try {
      const page = await getMessages(sess.id, oldestId);
      // Guard: if the session changed while we were fetching, discard the result
      // to avoid cross-session contamination.
      if (activeSession()?.id !== sess.id) return;
      // Prepend older messages, deduplicating against the current state
      // (which may have been updated by a poll/SSE during the await).
      setMessagesRaw((prev) => {
        const existingIds = new Set(prev.map((m) => m.info.id));
        const deduped = page.items.filter((m) => !existingIds.has(m.info.id));
        if (deduped.length === 0) return prev;
        return [...deduped, ...prev];
      });
      setHasMoreOlder(page.hasMoreOlder);
    } catch (e) {
      console.error('load more messages failed:', e);
    } finally {
      setLoadingOlder(false);
    }
  }

  async function loadMoreNewerMessages() {
    const sess = activeSession();
    if (!sess || loadingNewer() || !hasMoreNewer()) return;
    const newestId = newestMessageId(messagesRaw(), sess.id);
    if (!newestId) return;
    setLoadingNewer(true);
    try {
      const page = await getMessagesAfter(sess.id, newestId);
      if (activeSession()?.id !== sess.id) return;
      mergeNewMessages(page.items);
      setHasMoreNewer(page.hasMoreNewer);
    } catch (e) {
      console.error('load newer messages failed:', e);
    } finally {
      setLoadingNewer(false);
    }
  }

  async function jumpToLatestMessages() {
    const sess = activeSession();
    if (!sess) return;
    const page = await getMessages(sess.id);
    if (activeSession()?.id !== sess.id) return;
    replaceMessageWindow({ ...page, hasMoreNewer: false });
  }

  async function locateMessage(messageId: string): Promise<boolean> {
    const sess = activeSession();
    if (!sess) return false;
    // Always rebuild window starting at the target so History "从当条开始展示".
    beginViewPin();
    setLocating(true);
    try {
      const page = await getMessagesAround(sess.id, messageId);
      if (activeSession()?.id !== sess.id) return false;
      replaceMessageWindow(page);
      // Wait for Solid to paint the new window, then scroll — retry a few frames.
      beginViewPin(4000);
      for (let i = 0; i < 12; i++) {
        await new Promise<void>((r) => requestAnimationFrame(() => r()));
        if (scrollToMessage(messageId)) {
          beginViewPin(4000);
          return true;
        }
      }
      return false;
    } catch (e) {
      console.error('locate message failed:', e);
      return false;
    } finally {
      setLocating(false);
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
    setHasMoreOlder(false);
    setHasMoreNewer(false);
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

  // Background poll: only while the session is running (30s safety net).
  function startBgPoll(sessionId: string) {
    stopBgPoll();
    bgPollInterval = setInterval(async () => {
      if (activeSession()?.id !== sessionId) {
        stopBgPoll();
        return;
      }
      const running = await syncRunningStatus(sessionId);
      if (!running) {
        stopBgPoll();
        return;
      }
      try {
        const newestId = newestMessageId(messagesRaw(), sessionId);
        if (newestId) {
          const page = await getMessagesAfter(sessionId, newestId);
          if (activeSession()?.id !== sessionId) return;
          if (hasMoreNewer()) {
            if (page.items.length > 0) setHasMoreNewer(true);
          } else {
            mergeNewMessages(page.items);
            setHasMoreNewer(page.hasMoreNewer);
          }
        }
      } catch (_e) {
        // background — non-critical
      }
    }, LOW_FREQ_POLL_MS);
  }

  // Check if the agent loop is still active by looking at messages.
  // Used only as a soft hint to START polling; authoritative end is loop.done / status API.
  function isAgentLoopActive(msgs: MessageWithParts[]): boolean {
    if (messagesHaveRunningTools(msgs)) return true;
    if (msgs.length > 0) {
      const last = msgs[msgs.length - 1];
      if (last.info.role === 'user') {
        // Text prompt OR tool-result user message (no text) — loop may still be between iterations.
        return true;
      }
    }
    for (let i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].info.role === 'assistant') {
        if (!msgs[i].info.finish && !msgs[i].info.error) return true;
        if (msgs[i].info.finish === 'tool_calls') return true;
        // finish=stop is NOT authoritative — tools may still run / next iteration pending.
        // Keep soft-active if loadingSessionId is set for this session.
        if (loadingSessionId() === activeSession()?.id && loadingSessionId() !== '') return true;
        return false;
      }
    }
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

  // Fast poll: 2s while running. Skip if SSE/WS push within last 2s.
  // End only via status API / loop.done — never via finish=stop heuristics alone.
  function startPolling(sessionId: string) {
    stopFastPoll();
    fastPollInterval = setInterval(async () => {
      try {
        if (activeSession()?.id !== sessionId) {
          stopFastPoll();
          return;
        }

        const lastPush = Math.max(server.lastPushAt(), lastPushApplied);
        if (Date.now() - lastPush < 2000) {
          // Still verify running occasionally even when pushes are flowing.
          return;
        }

        const lastId = newestMessageId(messagesRaw(), sessionId);
        if (lastId) {
          const page = await getMessagesAfter(sessionId, lastId);
          if (activeSession()?.id !== sessionId) return;
          if (hasMoreNewer()) {
            if (page.items.length > 0) setHasMoreNewer(true);
          } else {
            mergeNewMessages(page.items);
            setHasMoreNewer(page.hasMoreNewer);
          }
          try {
            const lastMsg = await getMessage(sessionId, lastId);
            if (activeSession()?.id !== sessionId) return;
            mergeSingleMessage(lastMsg);
          } catch { /* ignore */ }
        }

        const running = await syncRunningStatus(sessionId);
        if (!running) {
          stopBgPoll();
          return;
        }
        if (loadingSessionId() !== sessionId) {
          setLoadingSessionId(sessionId);
        }
      } catch (e) {
        console.error('poll messages failed:', e);
      }
    }, FAST_POLL_MS);
  }

  async function prompt(content: string, files?: Array<{fileName: string; mediaType: string; data: string}>) {
    const session = activeSession();
    if (!session) return;
    const agent = modeToAgent(sessionMode());
    const running = loading() || hasRunningTools();

    // Files travel inline with the prompt (both direct send and queue) so image +
    // text are emitted as ONE user message. No separate pre-upload that would split
    // them into two messages or send the image ahead of a queued text.
    const promptFiles = files && files.length > 0 ? files : undefined;

    // Agent mode while busy: enqueue instead of interrupting the current loop.
    if (agent === 'build' && running) {
      try {
        const result = await enqueuePrompt(session.id, content, {
          model: selectedModel(),
          agent: 'build',
          viewportWidth: window.innerWidth,
          viewportHeight: window.innerHeight,
          reasoningMode: reasoningModeParam(),
          files: promptFiles,
        });
        if (activeSession()?.id !== session.id) return;
        if (result.queued) {
          setPromptQueue(result.items || []);
          return;
        }
        // Race: server became idle and already started the loop via queue API.
        setPromptQueue(result.items || []);
        setLoadingSessionId(session.id);
        startBgPoll(session.id);
        startPolling(session.id);
        await refreshCurrentMessageWindow(session.id);
        return;
      } catch (e) {
        console.error('enqueue prompt failed:', e);
        return;
      }
    }

    const wasAwayFromTail = hasMoreNewer();
    setLoadingSessionId(session.id);

    // Optimistic: add user message immediately (file parts + text merged together).
    const tempParts: Part[] = [];
    const tempMsgId = 'temp-' + Date.now();
    const ts = Date.now();
    if (promptFiles) {
      for (const f of promptFiles) {
        tempParts.push({
          id: 'temp-part-' + ts + '-' + tempParts.length,
          messageId: tempMsgId,
          sessionId: session.id,
          type: 'file',
          data: { fileName: f.fileName, mediaType: f.mediaType, data: f.data, size: 0 },
          createdAt: ts,
          updatedAt: ts,
        });
      }
    }
    if (content) {
      tempParts.push({
        id: 'temp-part-' + ts + '-text',
        messageId: tempMsgId,
        sessionId: session.id,
        type: 'text',
        data: { text: content },
        createdAt: ts,
        updatedAt: ts,
      });
    }
    const tempUserMsg: MessageWithParts = {
      info: {
        id: tempMsgId,
        sessionId: session.id,
        role: 'user',
        createdAt: ts,
      },
      parts: tempParts,
    };
    if (tempParts.length > 0) {
      setMessages((prev) => [...prev, tempUserMsg]);
    }

    try {
      await sendPrompt(
        session.id,
        content,
        selectedModel(),
        window.innerWidth,
        window.innerHeight,
        agent,
        reasoningModeParam(),
        promptFiles,
      );
      // Immediately fetch to get the real user message + start seeing assistant
      if (wasAwayFromTail) {
        setMessagesRaw((prev) => prev.filter((m) => !m.info.id.startsWith('temp-')));
      }
      await refreshCurrentMessageWindow(session.id);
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
      await refreshCurrentMessageWindow(session.id);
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

  // On push reconnect, re-sync active session without wiping a mid-history window.
  createEffect(on(server.connectionEpoch, () => {
    if (!server.connected()) return;
    const sess = activeSession();
    if (!sess) return;
    refreshCurrentMessageWindow(sess.id).then(() => {
      if (activeSession()?.id !== sess.id) return;
      notePushApplied();
      void syncRunningStatus(sess.id).then((running) => {
        if (running) {
          startBgPoll(sess.id);
          startPolling(sess.id);
        }
      });
    }).catch(() => {});
  }));

  // 后台标签页节流兜底：浏览器在页面非活动（background tab）时会显著节流
  // setInterval 轮询与 SSE/WS 事件处理，导致 ask_user 等阻塞型面板在切回前台后
  // 长时间不出现。当页面从非活动返回活动时主动刷新一次当前会话，确保待处理的
  // ask_user 选项面板及消息更新能及时弹出。
  const handleVisibilityChange = () => {
    if (document.visibilityState !== 'visible') return;
    const sess = activeSession();
    if (!sess) return;
    refreshCurrentMessageWindow(sess.id).then(() => {
      if (activeSession()?.id !== sess.id) return;
      notePushApplied();
    }).catch(() => {
      // 非关键路径：失败忽略，后续轮询/SSE 仍会兜底。
    });
  };
  document.addEventListener('visibilitychange', handleVisibilityChange);
  onCleanup(() => document.removeEventListener('visibilitychange', handleVisibilityChange));


  // Push-driven real-time updates (SSE + WebSocket share eventTick / lastEvent).
  let sseRefreshDebounce: ReturnType<typeof setTimeout> | null = null;
  let pendingSSEMessageIds: Set<string> = new Set();
  let pendingSSESessionId: string = '';
  createEffect(on([server.eventTick, activeSession], ([_tick, sess]) => {
    if (sseRefreshDebounce) {
      clearTimeout(sseRefreshDebounce);
      sseRefreshDebounce = null;
    }
    if (!sess) return;
    const last = server.lastEvent();
    if (!last) return;

    if (last.type === 'loop.started') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        if (thinkingRetryTimer) { clearTimeout(thinkingRetryTimer); thinkingRetryTimer = null; }
        setThinkingRetry(null);
        setLoadingSessionId(sess.id);
        startBgPoll(sess.id);
        startPolling(sess.id);
        notePushApplied();
      }
      return;
    }

    if (last.type === 'loop.thinking-retry') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        if (thinkingRetryTimer) clearTimeout(thinkingRetryTimer);
        setThinkingRetry({
          kind: 'thinking',
          attempt: Number(last.properties?.attempt ?? 0),
          maxRetries: Number(last.properties?.maxRetries ?? 0),
          reasoningMode: String(last.properties?.reasoningMode ?? ''),
          backoffSeconds: Number(last.properties?.backoffSeconds ?? 0),
        });
        // Keep the hint visible until the next retry or completion.
        thinkingRetryTimer = setTimeout(() => setThinkingRetry(null), 35_000);
      }
      return;
    }

    if (last.type === 'loop.truncated-retry') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        if (thinkingRetryTimer) clearTimeout(thinkingRetryTimer);
        setThinkingRetry({
          kind: 'truncated',
          attempt: Number(last.properties?.attempt ?? 0),
          maxRetries: Number(last.properties?.maxRetries ?? 0),
          reasoningMode: String(last.properties?.reasoningMode ?? ''),
          backoffSeconds: Number(last.properties?.backoffSeconds ?? 0),
          maxTokens: Number(last.properties?.maxTokens ?? 0),
        });
        thinkingRetryTimer = setTimeout(() => setThinkingRetry(null), 35_000);
        // 截断的 assistant 消息已被后端删除，刷新消息窗口让 UI 同步移除。
        refreshCurrentMessageWindow(sess.id).catch(() => {});
      }
      return;
    }

    if (last.type === 'loop.done') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        if (thinkingRetryTimer) { clearTimeout(thinkingRetryTimer); thinkingRetryTimer = null; }
        setThinkingRetry(null);
        refreshCurrentMessageWindow(sess.id).then(() => {
          if (activeSession()?.id !== sess.id) return;
          notePushApplied();
          // Keep loading if backend drained another queued prompt (loop.started may follow).
          void syncRunningStatus(sess.id).then((stillRunning) => {
            if (activeSession()?.id !== sess.id) return;
            if (!stillRunning) {
              setLoadingSessionId('');
              stopFastPoll();
              stopBgPoll();
            } else {
              setLoadingSessionId(sess.id);
              startBgPoll(sess.id);
              startPolling(sess.id);
            }
          });
          void refreshPromptQueueFor(sess.id);
        }).catch((e) => {
          console.error('loop.done refresh failed:', e);
          setLoadingSessionId('');
          stopFastPoll();
          stopBgPoll();
        });
      }
      return;
    }

    if (last.type === 'prompt_queue.updated') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        void refreshPromptQueueFor(sess.id);
      }
      return;
    }

    if (last.type === 'loop.compacted') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === sess.id) {
        if (compactedTimer) clearTimeout(compactedTimer);
        setCompacted(true);
        compactedTimer = setTimeout(() => setCompacted(false), 5000);
      }
      return;
    }

    // When a session is updated (e.g. title generation), update only the
    // changed fields instead of re-fetching the entire session list.
    if (last.type === 'session.updated') {
      const updatedId = last.properties?.id as string | undefined;
      const updatedTitle = last.properties?.title as string | undefined;
      if (updatedId && updatedTitle) {
        setSessions((prev) =>
          prev.map((s) => (s.id === updatedId ? { ...s, title: updatedTitle } : s))
        );
      }
      return;
    }

    if (last.type !== 'message.updated' && last.type !== 'message.part.updated') return;
    const evtSessionId = last.properties?.sessionId || last.properties?.id;
    if (evtSessionId && evtSessionId !== sess.id) return;

    // Fast path: message.part.updated with inline part data — update directly
    // without a round-trip to the REST API. This is used for tool-part state
    // transitions (pending→running→completed/error) to eliminate latency.
    if (last.type === 'message.part.updated') {
      const inlinePart = (last.properties as any)?.part as Part | undefined;
      if (inlinePart) {
        mergeSinglePart(inlinePart, last.seq);
        notePushApplied();
        return;
      }
    }

    const evtMessageId = last.type === 'message.updated'
      ? (last.properties?.id as string | undefined)
      : (last.properties?.messageId as string | undefined);

    if (pendingSSESessionId !== sess.id) {
      pendingSSEMessageIds = new Set();
      pendingSSESessionId = sess.id;
    }
    if (evtMessageId) {
      pendingSSEMessageIds.add(evtMessageId);
    }

    const targetSessionId = sess.id;
    sseRefreshDebounce = setTimeout(async () => {
      if (activeSession()?.id !== targetSessionId) return;
      try {
        const ids = [...pendingSSEMessageIds];
        pendingSSEMessageIds = new Set();
        if (ids.length > 0) {
          if (ids.length <= 3) {
            for (const id of ids) {
              try {
                const msg = await getMessage(targetSessionId, id);
                if (activeSession()?.id !== targetSessionId) return;
                mergeSingleMessage(msg);
              } catch {
                // skip
              }
            }
            // Also pull any newer messages when at tail
            if (!hasMoreNewer()) {
              const newestId = newestMessageId(messagesRaw(), targetSessionId);
              if (newestId) {
                const page = await getMessagesAfter(targetSessionId, newestId);
                if (activeSession()?.id !== targetSessionId) return;
                mergeNewMessages(page.items);
              }
            } else {
              const newestId = newestMessageId(messagesRaw(), targetSessionId);
              if (newestId) {
                const page = await getMessagesAfter(targetSessionId, newestId);
                if (page.items.length > 0) setHasMoreNewer(true);
              }
            }
          } else {
            await refreshCurrentMessageWindow(targetSessionId);
          }
        }
        notePushApplied();
      } catch (e) {
        console.error('push-triggered refresh failed:', e);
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
    thinkingRetry,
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
    promptQueue,
    refreshPromptQueue,
    updateQueuedPrompt,
    removeQueuedPrompt,
    sendNowQueuedPrompt,
    retryMessage,
    abort,
    refreshModels,
    toggleModel,
    addCustomModel,
    removeCustomModel,
    refresh,
    memorySavedTokens,
    hasMoreMessages: hasMoreOlder,
    hasMoreOlderMessages: hasMoreOlder,
    hasMoreNewerMessages: hasMoreNewer,
    loadingMore: loadingOlder,
    loadingOlder,
    loadingNewer,
    locating,
    viewPinned,
    pinView,
    loadMoreMessages: loadMoreOlderMessages,
    loadMoreNewerMessages,
    jumpToLatestMessages,
    locateMessage,
    hasPendingNewer,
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