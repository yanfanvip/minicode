import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal, createEffect, on, onCleanup } from 'solid-js';
import {
  type Plan,
  type PlanDocument,
  type Task,
  type MessageWithParts,
  type MessagePage,
  type Part,
  listPlans,
  createPlan,
  getPlan,
  getPlanDocument,
  updatePlan,
  lockPlan as lockPlanAPI,
  retryBreakdown as retryBreakdownAPI,
  retryPlanIntegrationMerge as retryPlanIntegrationMergeAPI,
  sendPlanPrompt,
  retryPlanPrompt,
  getPlanMessages,
  getPlanMessagesAfter,
  getPlanMessagesAround,
  getPlanMessage,
  abortPlan as abortPlanAPI,
  listTasks,
  createTasks,
  startTask,
  completeTask,
  retryChainMerge,
  failTask,
  retryTask,
  getSessionStatus,
  rerunTask,
  getTask,
  getModels,
  getSession,
  deletePlan as deletePlanAPI,
  uploadFile,
  toolPartStatus,
  isTerminalToolStatus,
} from '../api/client';
import { useServer } from './server';
import { FAST_POLL_MS, LOW_FREQ_POLL_MS } from '../lib/polling';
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
import type { ModelInfo } from '../api/client';
import { scrollToMessage } from '../lib/scroll-to-message';

function shallowEqualPart(a: any, b: any): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  if (a.type !== b.type) return false;
  if (a.updatedAt !== b.updatedAt) return false;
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

interface PlanContextValue {
  plans: () => Plan[];
  activePlan: () => Plan | null;
  memorySavedTokens: () => number;
  lockError: () => string;
  locking: () => boolean;
  planDocument: () => PlanDocument | null;
  refreshPlanDocument: (planId?: string) => Promise<void>;
  tasks: () => Task[];
  hasRunningTasks: () => boolean;
  messages: () => MessageWithParts[];
  loading: () => boolean;
  planning: () => boolean;
  models: () => any[];
  selectedModel: () => string;
  archivePath: () => string;
  dismissArchiveNotification: () => void;
  selectModel: (modelId: string) => void;
  reasoningMode: () => ReasoningMode;
  setReasoningMode: (mode: ReasoningMode) => void;
  reasoningUI: () => 'toggle' | 'effort' | null;
  selectPlan: (id: string) => Promise<void>;
  newPlan: (title?: string, model?: string) => Promise<Plan>;
  sendPrompt: (content: string, files?: Array<{ fileName: string; mediaType: string; data: string }>) => Promise<void>;
  retryMessage: (messageId: string) => Promise<void>;
  abort: () => Promise<void>;
  lockPlan: () => Promise<void>;
  retryBreakdown: () => Promise<void>;
  breakdownRetryError: () => string;
  retryPlanIntegrationMerge: () => Promise<void>;
  integrationMergeRetryError: () => string;
  refresh: () => void;
  createTasksFromBreakdown: (tasks: Array<{
    title: string;
    description?: string;
    effort?: string;
    complexity?: string;
    dependencies?: string[];
    orderIndex?: number;
  }>) => Promise<Task[]>;
  startTaskById: (id: string) => Promise<void>;
  completeTaskById: (id: string) => Promise<void>;
  retryChainMergeById: (id: string) => Promise<void>;
  failTaskById: (id: string) => Promise<void>;
  retryTaskById: (id: string) => Promise<void>;
  rerunTaskById: (id: string) => Promise<void>;
  startAllTasks: () => Promise<void>;
  deletePlan: (id: string) => Promise<void>;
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
  pinView: (ms?: number) => void;
  /** True while History locate is pinning the viewport (suppress auto stick-to-bottom). */
  viewPinned: () => boolean;
}

const PlanContext = createContext<PlanContextValue>();

export const PlanProvider: ParentComponent = (props) => {
  const server = useServer();
  const [plans, setPlans] = createSignal<Plan[]>([]);
  const [activePlan, setActivePlan] = createSignal<Plan | null>(null);
  const [tasks, setTasks] = createSignal<Task[]>([]);
  const hasRunningTasks = () => tasks().some((t) => t.status === 'in_progress');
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

  // Merge incoming messages with existing state, preserving object references
  // for unchanged entries and keeping older messages loaded by the user via scroll-up.
  const mergeMessages = (prev: MessageWithParts[], incoming: MessageWithParts[]): MessageWithParts[] => {
    const currentPlan = activePlan();
    const currentSessionId = currentPlan?.sessionId;

    // Safety check: if no messages yet or session unknown, just use incoming
    if (!prev || prev.length === 0 || !currentSessionId) {
      return incoming.map((m) => ({ info: m.info, parts: m.parts || [] }));
    }

    // Verify all messages are for the current plan's session before merging
    for (const msg of incoming) {
      if (msg.info.sessionId !== currentSessionId) {
        return incoming.map((m) => ({ info: m.info, parts: m.parts || [] }));
      }
    }

    // Safe to merge now — all messages belong to the current plan's session
    const incomingIds = new Set(incoming.map((m) => m.info.id));
    const prevById = new Map(prev.map((m) => [m.info.id, m]));
    const merged = incoming.map((m) => {
      const normalized = { info: m.info, parts: m.parts || [] };
      const existing = prevById.get(m.info.id);
      if (!existing) return normalized;
      if (shallowEqualMessage(existing, normalized)) return existing;
      const newParts = normalized.parts.map((p) => {
        const prevPart = (existing.parts || []).find((pp) => pp.id === p.id);
        if (prevPart && shallowEqualPart(prevPart, p)) return prevPart;
        return p;
      });
      return { info: m.info, parts: newParts };
    });

    // Preserve older messages loaded by the user (via scroll-up / loadMore)
    // that aren't included in the current fetch (which only returns the latest page).
    const olderMsgs = prev.filter((m) => !incomingIds.has(m.info.id));
    if (olderMsgs.length > 0) {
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

  async function refreshCurrentMessageWindow(planId: string) {
    const plan = activePlan();
    if (!plan || plan.id !== planId) return;
    // Mid-history: probe only — never replace the window.
    if (hasMoreNewer()) {
      const newestId = newestMessageId(messagesRaw(), plan.sessionId);
      if (!newestId) return;
      const page = await getPlanMessagesAfter(planId, newestId);
      if (activePlan()?.id !== planId) return;
      if (page.items.length > 0) setHasMoreNewer(true);
      return;
    }

    // At tail: incremental pull — no full-window replace (avoids flash while streaming).
    const newestId = newestMessageId(messagesRaw(), plan.sessionId);
    if (newestId) {
      const page = await getPlanMessagesAfter(planId, newestId);
      if (activePlan()?.id !== planId) return;
      mergeNewMessages(page.items);
      try {
        const lastMsg = await getPlanMessage(planId, newestId);
        if (activePlan()?.id !== planId) return;
        mergeSingleMessage(lastMsg);
      } catch { /* ignore */ }
      return;
    }

    const page = await getPlanMessages(planId);
    if (activePlan()?.id !== planId) return;
    replaceMessageWindow({ ...page, hasMoreNewer: false });
  }

  // Incremental merge: replace a single message in-place by ID, or append if new.
  const mergeSingleMessage = (updated: MessageWithParts) => {
    setMessagesRaw((prev) => {
      const idx = prev.findIndex((m) => m.info.id === updated.info.id);
      if (idx >= 0) {
        // Snapshot race guard: a REST snapshot read before a fresh inline
        // update can arrive late and must not roll a finished tool
        // (completed/error) back to a spinner.
        const prevPartById = new Map((prev[idx].parts || []).map((p) => [p.id, p]));
        const mergedParts = (updated.parts || []).map((p) => {
          const prevPart = prevPartById.get(p.id);
          if (prevPart && isTerminalToolStatus(toolPartStatus(prevPart)) &&
              !isTerminalToolStatus(toolPartStatus(p))) {
            return prevPart;
          }
          return p;
        });
        const next = [...prev];
        next[idx] = { ...updated, parts: mergedParts };
        return next;
      }
      if (hasMoreNewer()) {
        return prev;
      }
      return [...prev, updated];
    });
  };

  // SSE fast-path 兜底：当 inline part 到达而所属消息尚未加载到前端时（典型如
  // ask_user 工具阻塞前、其 part 先于 assistant 消息骨架到达前端），part 会被
  // 静默丢弃，且 ask_user 阻塞后不再产生任何后续事件触发重拉，导致面板只能靠
  // 手动刷新/重新进入才显示。这里对缺失消息触发一次 REST 拉取补全。
  let missingPartFetchIds = new Set<string>();
  let missingPartFetchTimer: ReturnType<typeof setTimeout> | null = null;
  function scheduleMissingPartFetch(messageId: string) {
    missingPartFetchIds.add(messageId);
    if (missingPartFetchTimer) return;
    missingPartFetchTimer = setTimeout(() => {
      missingPartFetchTimer = null;
      const ids = [...missingPartFetchIds];
      missingPartFetchIds = new Set();
      const pid = activePlan()?.id;
      if (!pid) return;
      for (const id of ids) {
        if (activePlan()?.id !== pid) return;
        getPlanMessage(pid, id)
          .then((msg) => {
            if (activePlan()?.id !== pid) return;
            mergeSingleMessage(msg);
            server.markPush?.();
          })
          .catch(() => {
            // 消息可能尚不存在或瞬时失败：忽略，等待后续事件再次触发。
          });
      }
    }, 100);
  }

  // Inline part update for SSE fast path (ask_user metadata / tool status).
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
      const parts = msg.parts || [];
      const partIdx = parts.findIndex((p) => p.id === updatedPart.id);
      if (partIdx >= 0) {
        const existing = parts[partIdx];
        if (
          existing.updatedAt === updatedPart.updatedAt &&
          JSON.stringify(existing.data) === JSON.stringify(updatedPart.data)
        ) {
          return prev;
        }
        // Terminal-state monotonicity: a finished tool (completed/error) must
        // never be rolled back to pending/running by a stale update.
        if (isTerminalToolStatus(toolPartStatus(existing)) &&
            !isTerminalToolStatus(toolPartStatus(updatedPart))) {
          return prev;
        }
        const newParts = [...parts];
        newParts[partIdx] = updatedPart;
        const next = [...prev];
        next[idx] = { ...msg, parts: newParts };
        return next;
      }
      const next = [...prev];
      next[idx] = { ...msg, parts: [...parts, updatedPart] };
      return next;
    });
  };

  // Incremental merge: append only messages whose IDs don't already exist.
  const mergeNewMessages = (newMsgs: MessageWithParts[]) => {
    if (newMsgs.length === 0) return;
    setMessagesRaw((prev) => {
      const existingIds = new Set(prev.map((m) => m.info.id));
      const toAppend = newMsgs.filter((m) => !existingIds.has(m.info.id));
      if (toAppend.length === 0) return prev;
      return [...prev, ...toAppend];
    });
  };

  const [loadingPlanId, setLoadingPlanId] = createSignal<string>('');
  // Authoritative busy flag from loop.started/done + /session/:id/status.
  // Stale DB tool parts (common after server restart) must not keep the UI in "规划中".
  const [sessionRunning, setSessionRunning] = createSignal(false);
  const loading = () => loadingPlanId() === activePlan()?.id && loadingPlanId() !== '';

  const planning = () => {
    if (locking()) return false;
    const p = activePlan();
    if (!p) return false;
    return loading() || sessionRunning();
  };

  function markPlanIdle() {
    setLoadingPlanId('');
    setSessionRunning(false);
  }

  function markPlanBusy(planId: string) {
    setLoadingPlanId(planId);
    setSessionRunning(true);
  }
  const [memorySavedTokens, setMemorySavedTokens] = createSignal(0);
  const [lockError, setLockError] = createSignal('');
  const [lockingPlanId, setLockingPlanId] = createSignal('');
  const [planDocument, setPlanDocument] = createSignal<PlanDocument | null>(null);
  const locking = () => lockingPlanId() === activePlan()?.id && lockingPlanId() !== '';
  const [breakdownRetryError, setBreakdownRetryError] = createSignal('');
  const [integrationMergeRetryError, setIntegrationMergeRetryError] = createSignal('');

  // Archive notification: set by the plan.archived SSE event, cleared on plan switch or dismiss.
  const [archivePath, setArchivePath] = createSignal<string>('');
  const dismissArchiveNotification = () => setArchivePath('');

  const [models, setModels] = createSignal<any[]>([]);
  const [pendingModel, setPendingModel] = createSignal<string>('');

  const selectedModel = (): string =>
    resolveSelectedModelId({
      models: models(),
      pendingModel: pendingModel(),
      entityModel: activePlan()?.model,
      storedModel: readStoredModelId(),
    });

  const [reasoningMode, setReasoningMode] = createSignal<ReasoningMode>(DEFAULT_REASONING_MODE);

  const reasoningUIForModel = (): 'toggle' | 'effort' | null => {
    const id = selectedModel();
    const model = (models() as ModelInfo[]).find((m) => m.id === id);
    return reasoningUI(model?.providerType);
  };

  function reasoningModeParam(): string | undefined {
    if (!reasoningUIForModel()) return undefined;
    return reasoningMode();
  }

  async function selectModel(modelId: string) {
    setPendingModel(modelId);
    writeStoredModelId(modelId);
    const plan = activePlan();
    if (!plan) return;
    try {
      const updated = await updatePlan(plan.id, { model: modelId });
      setActivePlan(updated);
    } catch (e) {
      console.error('update plan model failed:', e);
    }
  }

  // Polling
  let fastPollInterval: ReturnType<typeof setInterval> | null = null;
  let bgPollInterval: ReturnType<typeof setInterval> | null = null;
  let lastSSEUpdate = 0;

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

  // Poll plan metadata until a title appears (autoNamePlan runs async on the
  // backend and may finish before or after loop.done — SSE alone is not enough).
  // This is folded into startBgPoll as a single low-frequency backup poll; a
  // separate 3s title-only timer is no longer needed.

  function startBgPoll(planId: string) {
    stopBgPoll();
    bgPollInterval = setInterval(async () => {
      const plan = activePlan();
      if (!plan || plan.id !== planId) {
        stopBgPoll();
        return;
      }
      try {
        // Backfill plan title: autoNamePlan runs async on the backend and may
        // finish before or after loop.done — SSE alone is not enough. Folded
        // into this single low-frequency backup poll instead of a separate
        // title-only timer.
        if (!plan.title) {
          const fresh = await getPlan(planId);
          if (fresh?.title && activePlan()?.id === planId) {
            setActivePlan((prev) => (prev ? { ...prev, title: fresh.title } : prev));
            setPlans((prev) => prev.map((q) =>
              q.id === planId ? { ...q, title: fresh.title } : q
            ));
          }
        }

        // Low-frequency task safety net (merged from the former 10s taskPoll):
        // ongoing task status is pushed over SSE, so this only catches missed
        // events. Only poll while the plan is locked.
        if (plan.status === 'locked') {
          try {
            const t = await listTasks(planId);
            if (activePlan()?.id === planId) setTasks(t || []);
          } catch {
            // background — ignore
          }
        }

        const newestId = newestMessageId(messagesRaw(), plan.sessionId);
        if (newestId) {
          const page = await getPlanMessagesAfter(planId, newestId);
          if (activePlan()?.id !== planId) return;
          if (hasMoreNewer()) {
            if (page.items.length > 0) setHasMoreNewer(true);
          } else {
            mergeNewMessages(page.items);
            setHasMoreNewer(page.hasMoreNewer);
          }
        } else {
          const page = await getPlanMessages(planId);
          if (activePlan()?.id !== planId) return;
          replaceMessageWindow({ ...page, hasMoreNewer: false });
        }
      } catch (_e) {
        // background — ignore
      }
    }, LOW_FREQ_POLL_MS);
  }

  function startPolling(planId: string) {
    stopFastPoll();
    fastPollInterval = setInterval(async () => {
      try {
        const plan = activePlan();
        if (!plan || plan.id !== planId) {
          stopFastPoll();
          return;
        }
        const lastPush = Math.max(server.lastPushAt?.() ?? 0, lastSSEUpdate);
        if (Date.now() - lastPush < 2000) return;

        const lastId = newestMessageId(messagesRaw(), plan.sessionId);

        if (lastId) {
          const page = await getPlanMessagesAfter(planId, lastId);
          if (activePlan()?.id !== planId) return;
          if (hasMoreNewer()) {
            if (page.items.length > 0) setHasMoreNewer(true);
          } else {
            mergeNewMessages(page.items);
            setHasMoreNewer(page.hasMoreNewer);
          }
          try {
            const lastMsg = await getPlanMessage(planId, lastId);
            if (activePlan()?.id !== planId) return;
            mergeSingleMessage(lastMsg);
          } catch { /* message may not exist yet */ }
        }

        // Authoritative running status via session status API
        try {
          const st = await getSessionStatus(plan.sessionId);
          if (activePlan()?.id !== planId) return;
          if (!st.running) {
            markPlanIdle();
            stopFastPoll();
            // Full reload so aborted/orphan tool statuses from a prior crash are visible.
            const page = await getPlanMessages(planId);
            if (activePlan()?.id === planId) {
              replaceMessageWindow({ ...page, hasMoreNewer: false });
            }
            refreshPlanDocument(planId);
            return;
          }
          markPlanBusy(planId);
        } catch {
          // keep polling on status failure
        }
      } catch (e) {
        console.error('poll plan messages failed:', e);
      }
    }, FAST_POLL_MS);
  }

  // Task status was merged into the low-frequency bgPoll safety net; the
  // authoritative channel is SSE task.* events, so no dedicated fast task poll
  // is needed anymore. startTaskPoll/stopTaskPoll are removed.

  async function selectPlan(id: string) {
    const prevId = activePlan()?.id;
    const switching = prevId != null && prevId !== id;
    const promptInFlight = loadingPlanId() === id;

    if (sseRefreshDebounce) {
      clearTimeout(sseRefreshDebounce);
      sseRefreshDebounce = null;
    }

    let plan = plans().find((p) => p.id === id);
    if (!plan) {
      plan = activePlan()?.id === id ? activePlan()! : undefined;
    }
    if (plan) setActivePlan(plan);

    if (switching) {
      setPendingModel('');
    }
    setArchivePath('');
    if (!promptInFlight) {
      setPlanDocument(null);
      stopPolling();
      // Do not clear messages to [] — that flashes a blank list; replace atomically below.
    }

    const alreadyShowing =
      !switching &&
      !promptInFlight &&
      messagesRaw().length > 0;

    try {
      const p = await getPlan(id);
      setActivePlan(p);
      if (alreadyShowing) {
        await refreshCurrentMessageWindow(id);
      } else if (!promptInFlight) {
        const page = await getPlanMessages(id);
        if (activePlan()?.id !== id) return;
        replaceMessageWindow({ ...page, hasMoreNewer: false });
      }

      // Restore persisted token savings for this plan's session.
      if (p.sessionId) {
        getSession(p.sessionId)
          .then((sess) => setMemorySavedTokens(sess.memoryTokensSaved ?? 0))
          .catch(() => setMemorySavedTokens(0));
      } else {
        setMemorySavedTokens(0);
      }

      // Load tasks for the plan
      const t = await listTasks(id);
      setTasks(t || []);

      startBgPoll(id);
      // Preferred authoritative session status. Stale unfinished messages / tool parts
      // after a server restart must not keep the plan UI locked in "规划中".
      let restoredRunning = false;
      if (p.sessionId) {
        try {
          const st = await getSessionStatus(p.sessionId);
          restoredRunning = !!st.running;
        } catch {
          restoredRunning = false;
        }
      }
      if (restoredRunning) {
        markPlanBusy(id);
        startPolling(id);
      } else {
        markPlanIdle();
        // Heal crash leftovers in DB (unfinished assistants / pending tools) so the
        // transcript is consistent after a server restart. Abort is a no-op when idle.
        void abortPlanAPI(id)
          .then(async () => {
            if (activePlan()?.id !== id) return;
            const page = await getPlanMessages(id);
            if (activePlan()?.id === id) {
              replaceMessageWindow({ ...page, hasMoreNewer: false });
            }
          })
          .catch(() => { /* ignore heal failures */ });
      }
      refreshPlanDocument(id);
    } catch (e) {
      console.error('load plan failed:', e);
      if (activePlan()?.id === id) {
        clearPlanSessionState();
      }
    }
  }

  async function loadMoreOlderMessages() {
    const plan = activePlan();
    if (!plan?.sessionId || loadingOlder() || !hasMoreOlder()) return;
    const oldestId = oldestMessageId(messagesRaw(), plan.sessionId);
    if (!oldestId) {
      setHasMoreOlder(false);
      return;
    }
    setLoadingOlder(true);
    try {
      const page = await getPlanMessages(plan.id, oldestId);
      if (activePlan()?.id !== plan.id) return;
      setMessagesRaw((prev) => {
        const existingIds = new Set(prev.map((m) => m.info.id));
        const deduped = page.items.filter((m) => !existingIds.has(m.info.id));
        if (deduped.length === 0) return prev;
        return [...deduped, ...prev];
      });
      setHasMoreOlder(page.hasMoreOlder);
    } catch (e) {
      console.error('load more plan messages failed:', e);
    } finally {
      setLoadingOlder(false);
    }
  }

  async function loadMoreNewerMessages() {
    const plan = activePlan();
    if (!plan?.sessionId || loadingNewer() || !hasMoreNewer()) return;
    const newestId = newestMessageId(messagesRaw(), plan.sessionId);
    if (!newestId) return;
    setLoadingNewer(true);
    try {
      const page = await getPlanMessagesAfter(plan.id, newestId);
      if (activePlan()?.id !== plan.id) return;
      mergeNewMessages(page.items);
      setHasMoreNewer(page.hasMoreNewer);
    } catch (e) {
      console.error('load newer plan messages failed:', e);
    } finally {
      setLoadingNewer(false);
    }
  }

  async function jumpToLatestMessages() {
    const plan = activePlan();
    if (!plan) return;
    const page = await getPlanMessages(plan.id);
    if (activePlan()?.id !== plan.id) return;
    replaceMessageWindow({ ...page, hasMoreNewer: false });
  }

  async function locateMessage(messageId: string): Promise<boolean> {
    const plan = activePlan();
    if (!plan) return false;
    beginViewPin();
    setLocating(true);
    try {
      const page = await getPlanMessagesAround(plan.id, messageId);
      if (activePlan()?.id !== plan.id) return false;
      replaceMessageWindow(page);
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
      console.error('locate plan message failed:', e);
      return false;
    } finally {
      setLocating(false);
    }
  }

  async function newPlan(title?: string, model?: string): Promise<Plan> {
    const plan = await createPlan(server.directory(), title, model || selectedModel());
    setPlans((prev) => prev.find((p) => p.id === plan.id) ? prev : [plan, ...prev]);
    setActivePlan(plan);
    setMessagesRaw([]);
    setHasMoreOlder(false);
    setHasMoreNewer(false);
    setTasks([]);
    setPlanDocument(null);
    setLockError('');
    setBreakdownRetryError('');
    setIntegrationMergeRetryError('');
    setArchivePath('');
    setLoadingPlanId('');
    setSessionRunning(false);
    stopPolling();
    return plan;
  }

  async function refresh() {
    const dir = server.directory();
    if (!dir) return;
    try {
      const list = await listPlans(dir);
      setPlans(list);
    } catch (e) {
      console.error('refresh plans failed:', e);
    }
  }

  async function abort() {
    const plan = activePlan();
    if (!plan) return;

    stopFastPoll();
    markPlanIdle();

    try {
      await abortPlanAPI(plan.id);
    } catch (e) {
      console.error('abort plan failed:', e);
    }

    // Full window replace: incremental refresh only updates the newest message and
    // can leave older orphan running/pending tool parts, which previously kept the
    // UI stuck even after a successful 204 abort.
    try {
      const page = await getPlanMessages(plan.id);
      if (activePlan()?.id === plan.id) {
        replaceMessageWindow({ ...page, hasMoreNewer: false });
      }
    } catch (e) {
      console.error('refresh after abort failed:', e);
    }

    try {
      const st = await getSessionStatus(plan.sessionId);
      if (activePlan()?.id !== plan.id) return;
      if (st.running) {
        markPlanBusy(plan.id);
        startPolling(plan.id);
      } else {
        markPlanIdle();
      }
    } catch {
      markPlanIdle();
    }
  }

  async function refreshPlanDocument(planId?: string) {
    const id = planId ?? activePlan()?.id;
    if (!id) return;
    try {
      const doc = await getPlanDocument(id);
      if (activePlan()?.id === id) setPlanDocument(doc);
    } catch (e) {
      console.error('refresh plan document failed:', e);
    }
  }

  async function lockPlan() {
    const plan = activePlan();
    if (!plan) return;
    setLockError('');
    setLockingPlanId(plan.id);
    try {
      const updated = await lockPlanAPI(plan.id);
      setActivePlan(updated);
      setPlans((prev) => prev.map((p) => (p.id === updated.id ? updated : p)));
      await refreshPlanDocument(plan.id);
      startBgPoll(plan.id);
    } catch (e: any) {
      const msg = e?.message?.replace(/^API error \d+:\s*/, '').trim() ?? '锁定计划失败';
      setLockError(msg);
    } finally {
      setLockingPlanId('');
    }
  }

  async function retryBreakdown() {
    const plan = activePlan();
    if (!plan || plan.breakdownStatus !== 'failed') return;
    setBreakdownRetryError('');
    try {
      const updated = await retryBreakdownAPI(plan.id);
      setActivePlan(updated);
      setPlans((prev) => prev.map((p) => (p.id === updated.id ? updated : p)));
      setTasks([]);
    } catch (e: any) {
      const msg = e?.message?.replace(/^API error \d+:\s*/, '').trim() ?? '重试任务拆分失败';
      setBreakdownRetryError(msg);
    }
  }

  async function retryPlanIntegrationMerge() {
    const plan = activePlan();
    if (!plan?.integrationMergeError && !plan?.integrationMergePending) return;
    setIntegrationMergeRetryError('');
    try {
      const updated = await retryPlanIntegrationMergeAPI(plan.id);
      const merged: Plan = {
        ...updated,
        integrationMergeError: updated.integrationMergeError || undefined,
        integrationMergePending: updated.integrationMergePending === true,
      };
      setActivePlan(merged);
      setPlans((prev) => prev.map((p) => (p.id === merged.id ? merged : p)));
    } catch (e: any) {
      const msg = e?.message?.replace(/^API error \d+:\s*/, '').trim() ?? '合并到主分支失败';
      setIntegrationMergeRetryError(msg);
    }
  }

  async function createTasksFromBreakdown(taskList: Array<{
    title: string;
    description?: string;
    effort?: string;
    complexity?: string;
    dependencies?: string[];
    orderIndex?: number;
  }>) {
    const plan = activePlan();
    if (!plan) return [];
    try {
      const created = await createTasks(plan.id, taskList);
      setTasks((prev) => {
        const existing = new Map(prev.map((t) => [t.id, t]));
        for (const t of created) {
          existing.set(t.id, t);
        }
        return [...existing.values()];
      });
      return created;
    } catch (e) {
      console.error('create tasks failed:', e);
      return [];
    }
  }

  async function startTaskById(id: string) {
    try {
      const updated = await startTask(id, { reasoningMode: reasoningModeParam() });
      setTasks((prev) => prev.map((t) => (t.id === id ? updated : t)));
    } catch (e) {
      console.error('start task failed:', e);
    }
  }

  async function completeTaskById(id: string) {
    try {
      const updated = await completeTask(id);
      setTasks((prev) => prev.map((t) => (t.id === id ? updated : t)));
    } catch (e) {
      console.error('complete task failed:', e);
    }
  }

  async function retryChainMergeById(id: string) {
    const updated = await retryChainMerge(id);
    setTasks((prev) => prev.map((t) => (t.id === id ? updated : t)));
  }

  async function failTaskById(id: string) {
    try {
      const updated = await failTask(id);
      setTasks((prev) => prev.map((t) => (t.id === id ? updated : t)));
    } catch (e) {
      console.error('fail task failed:', e);
    }
  }

  async function retryTaskById(id: string) {
    try {
      const updated = await retryTask(id, { reasoningMode: reasoningModeParam() });
      setTasks((prev) => prev.map((t) => (t.id === id ? updated : t)));
    } catch (e) {
      console.error('retry task failed:', e);
      throw e;
    }
  }

  async function rerunTaskById(id: string) {
    const updated = await rerunTask(id, { reasoningMode: reasoningModeParam() });
    setTasks((prev) => prev.map((t) => (t.id === id ? updated : t)));
  }

  async function startAllTasks() {
    const completedIds = new Set(
      tasks().filter((t) => t.status === 'completed').map((t) => t.id)
    );
    const eligible = tasks().filter(
      (t) => t.status === 'pending' && t.dependencies.every((d) => completedIds.has(d))
    );
    if (eligible.length === 0) return;
    const errors: string[] = [];
    for (const t of eligible) {
      try {
        const updated = await startTask(t.id, { reasoningMode: reasoningModeParam() });
        setTasks((prev) => prev.map((x) => (x.id === t.id ? updated : x)));
      } catch (e: any) {
        const msg = e?.message || String(e);
        // "already started" is not an error — auto-start may have picked it up first
        if (msg.includes('already started')) {
          const fresh = await getTask(t.id).catch(() => null);
          if (fresh) {
            setTasks((prev) => prev.map((x) => (x.id === t.id ? { ...x, ...fresh } : x)));
          }
          continue;
        }
        console.error('start task failed:', t.id, e);
        errors.push(`"${t.title}": ${msg}`);
      }
    }
    if (errors.length > 0) {
      throw new Error(errors.join('\n'));
    }
  }

  function clearPlanSessionState() {
    setActivePlan(null);
    setMessagesRaw([]);
    setHasMoreOlder(false);
    setHasMoreNewer(false);
    setTasks([]);
    setPlanDocument(null);
    setLoadingPlanId('');
    setSessionRunning(false);
    setLockError('');
    setBreakdownRetryError('');
    setIntegrationMergeRetryError('');
    stopPolling();
  }

  async function deletePlan(id: string) {
    try {
      await deletePlanAPI(id);
      setPlans((prev) => prev.filter((p) => p.id !== id));
      if (activePlan()?.id === id) {
        clearPlanSessionState();
      }
    } catch (e) {
      console.error('delete plan failed:', e);
    }
  }

  // Load models on mount
  getModels()
    .then((list) => setModels(list || []))
    .catch((e) => console.error('load models failed:', e));

  // Load plans on mount
  createEffect(on(server.directory, (dir) => {
    if (dir) refresh();
  }));

  // 后台标签页节流兜底：浏览器在页面非活动（background tab）时会显著节流
  // setInterval 轮询与 SSE/WS 事件处理，导致 ask_user 等阻塞型面板在切回前台后
  // 长时间不出现。当页面从非活动返回活动时主动刷新一次当前 plan，确保待处理的
  // ask_user 选项面板及消息更新能及时弹出。
  const handleVisibilityChange = () => {
    if (document.visibilityState !== 'visible') return;
    const plan = activePlan();
    if (!plan) return;
    refreshCurrentMessageWindow(plan.id).then(() => {
      if (activePlan()?.id !== plan.id) return;
      lastSSEUpdate = Date.now();
      server.markPush?.();
    }).catch(() => {
      // 非关键路径：失败忽略，后续轮询/SSE 仍会兜底。
    });
  };
  document.addEventListener('visibilitychange', handleVisibilityChange);
  onCleanup(() => document.removeEventListener('visibilitychange', handleVisibilityChange));

  // Track memory token savings for the active plan session
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last || last.type !== 'memory.savings') return;
    const evtSessionId = (last.properties as any)?.sessionId;
    const plan = activePlan();
    if (!evtSessionId || !plan || evtSessionId !== plan.sessionId) return;
    const saved = Number((last.properties as any)?.savedTokens ?? 0);
    setMemorySavedTokens((prev) => prev + saved);
  }));

  // SSE-driven updates for plan conversations
  let sseRefreshDebounce: ReturnType<typeof setTimeout> | null = null;
  let pendingSSEMessageIds: Set<string> = new Set();
  let pendingSSEPlanId: string = '';
  createEffect(on([server.eventTick, activePlan], ([_tick, plan]) => {
    if (sseRefreshDebounce) {
      clearTimeout(sseRefreshDebounce);
      sseRefreshDebounce = null;
    }
    if (!plan) return;
    const last = server.lastEvent();
    if (!last) return;

    // Handle loop.started / loop.done for the plan's session
    if (last.type === 'loop.started') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === plan.sessionId) {
        markPlanBusy(plan.id);
        startPolling(plan.id);
        lastSSEUpdate = Date.now();
        server.markPush?.();
      }
      return;
    }

    if (last.type === 'loop.done') {
      const evtSessionId = last.properties?.sessionId;
      if (evtSessionId && evtSessionId === plan.sessionId) {
        refreshCurrentMessageWindow(plan.id).then(() => {
          if (activePlan()?.id !== plan.id) return;
          lastSSEUpdate = Date.now();
          server.markPush?.();
          markPlanIdle();
          stopFastPoll();
          refreshPlanDocument(plan.id);
        }).catch(() => {
          markPlanIdle();
          stopFastPoll();
        });
      }
      return;
    }

    // Handle plan events
    if (last.type === 'plan.updated' || last.type === 'plan.locked') {
      const updated = last.properties as Plan | undefined;
      if (updated?.id === plan.id) {
        setActivePlan((prev) => {
          if (!prev) return prev;
          if (prev.status === updated.status && prev.breakdownStatus === updated.breakdownStatus &&
              prev.title === updated.title && prev.model === updated.model &&
              prev.hasDraft === updated.hasDraft) {
            return prev;
          }
          return { ...prev, ...updated, title: updated.title || prev.title };
        });
      }
      // Note: setPlans for plan.updated is handled by the standalone effect below
      // so it runs even when activePlan is null (e.g. user navigated back to list).
      if (updated?.status === 'locked') {
        startBgPoll(plan.id);
      }
      refreshPlanDocument(plan.id);
      return;
    }

    if (last.type === 'plan.deleted') {
      const deletedId = last.properties?.id;
      if (deletedId) {
        setPlans((prev) => prev.filter((p) => p.id !== deletedId));
        if (activePlan()?.id === deletedId) {
          clearPlanSessionState();
        }
      }
      return;
    }

    // Handle breakdown events
    if (last.type === 'plan.breakdown.started') {
      const evtPlanId = last.properties?.planId;
      if (evtPlanId === plan.id) {
        setActivePlan((prev) => {
          if (!prev || prev.breakdownStatus === 'in_progress') return prev;
          return { ...prev, breakdownStatus: 'in_progress' };
        });
        setPlans((prev) => prev.map((p) => (p.id === evtPlanId ? { ...p, breakdownStatus: 'in_progress' as const } : p)));
      }
      return;
    }

    if (last.type === 'plan.breakdown.completed') {
      const evtPlanId = last.properties?.planId;
      const warnings: string = last.properties?.warnings || '';
      if (evtPlanId === plan.id) {
        setActivePlan((prev) => {
          if (!prev || prev.breakdownStatus === 'completed') return prev;
          return { ...prev, breakdownStatus: 'completed', breakdownWarnings: warnings };
        });
        setPlans((prev) => prev.map((p) => (p.id === evtPlanId ? { ...p, breakdownStatus: 'completed' as const, breakdownWarnings: warnings } : p)));
        // Reload tasks for this plan
        listTasks(plan.id).then((t) => {
          if (activePlan()?.id === plan.id) setTasks(t || []);
        }).catch(() => {});
        refreshPlanDocument(plan.id);
        startBgPoll(plan.id);
      }
      return;
    }

    if (last.type === 'plan.breakdown.failed') {
      const evtPlanId = last.properties?.planId;
      const reason: string = last.properties?.reason || '';
      if (evtPlanId === plan.id) {
        setActivePlan((prev) => {
          if (!prev || prev.breakdownStatus === 'failed') return prev;
          return { ...prev, breakdownStatus: 'failed', breakdownWarnings: reason };
        });
        setPlans((prev) => prev.map((p) => (p.id === evtPlanId ? { ...p, breakdownStatus: 'failed' as const, breakdownWarnings: reason } : p)));
      }
      return;
    }

    if (last.type === 'plan.integration_merge.failed') {
      const evtPlanId = last.properties?.planId;
      const errMsg: string = last.properties?.error || '';
      if (evtPlanId === plan.id && errMsg) {
        setActivePlan((prev) => (prev ? { ...prev, integrationMergeError: errMsg, integrationMergePending: true } : prev));
        setPlans((prev) => prev.map((p) => (p.id === evtPlanId ? { ...p, integrationMergeError: errMsg, integrationMergePending: true } : p)));
      }
      return;
    }

    if (last.type === 'plan.integration_merge.completed') {
      const evtPlanId = last.properties?.planId;
      if (evtPlanId === plan.id) {
        const pending = last.properties?.integrationMergePending === true;
        setActivePlan((prev) => (prev ? {
          ...prev,
          integrationMergeError: undefined,
          integrationMergePending: pending,
        } : prev));
        setPlans((prev) => prev.map((p) => (p.id === evtPlanId ? {
          ...p,
          integrationMergeError: undefined,
          integrationMergePending: pending,
        } : p)));
        setIntegrationMergeRetryError('');
      }
      return;
    }

    // Handle task lifecycle events — merge immediately, then refresh list for consistency
    if (last.type === 'task.updated' || last.type === 'task.started' || last.type === 'task.completed' || last.type === 'task.failed' || last.type === 'task.retried') {
      const updated = last.properties as Task | undefined;
      if (updated?.planId === plan.id && updated?.id) {
        setTasks((prev) => {
          const exists = prev.find((t) => t.id === updated.id);
          if (exists) {
            if ((exists.updatedAt || 0) > (updated.updatedAt || 0)) return prev;
            return prev.map((t) => (t.id === updated.id ? { ...t, ...updated } : t));
          }
          return [...prev, updated as Task];
        });
        if (last.type === 'task.started' || last.type === 'task.completed' || last.type === 'task.failed' || last.type === 'task.retried') {
          listTasks(plan.id).then((t) => {
            if (activePlan()?.id === plan.id) setTasks(t || []);
          }).catch(() => {});
          if (last.type === 'task.completed') {
            getPlan(plan.id).then((updatedPlan) => {
              if (activePlan()?.id !== plan.id) return;
              setActivePlan((prev) => (prev ? { ...prev, ...updatedPlan } : prev));
              setPlans((prev) => prev.map((p) => (p.id === updatedPlan.id ? { ...p, ...updatedPlan } : p)));
            }).catch(() => {});
          }
        }
      }
      return;
    }

    // Handle plan archived event
    if (last.type === 'plan.archived') {
      const evtPlanId = last.properties?.planId;
      const path: string = last.properties?.path || '';
      if (evtPlanId === plan.id) {
        setActivePlan((prev) => prev ? { ...prev, allTasksCompleted: true } : prev);
        setPlans((prev) => prev.map((p) => (p.id === evtPlanId ? { ...p, allTasksCompleted: true } : p)));
        if (path) setArchivePath(path);
      }
      return;
    }

    // Handle message events for the plan's session
    if (last.type !== 'message.updated' && last.type !== 'message.part.updated') return;
    const evtSessionId = last.properties?.sessionId || last.properties?.id;
    if (evtSessionId && evtSessionId !== plan.sessionId) return;

    // Fast path: inline part (ask_user waiting metadata) — no REST round-trip.
    if (last.type === 'message.part.updated') {
      const inlinePart = (last.properties as any)?.part as Part | undefined;
      if (inlinePart) {
        mergeSinglePart(inlinePart, last.seq);
        lastSSEUpdate = Date.now();
        server.markPush?.();
        return;
      }
    }

    // Extract the specific message ID for incremental fetch
    const evtMessageId = last.type === 'message.updated'
      ? (last.properties?.id as string | undefined)
      : (last.properties?.messageId as string | undefined);

    // Accumulate message IDs across the debounce window
    if (pendingSSEPlanId !== plan.id) {
      pendingSSEMessageIds = new Set();
      pendingSSEPlanId = plan.id;
    }
    if (evtMessageId) {
      pendingSSEMessageIds.add(evtMessageId);
    }

    const targetPlanId = plan.id;
    sseRefreshDebounce = setTimeout(async () => {
      if (activePlan()?.id !== targetPlanId) return;
      try {
        const ids = [...pendingSSEMessageIds];
        pendingSSEMessageIds = new Set();
        if (ids.length > 0) {
          if (ids.length <= 3) {
            for (const id of ids) {
              try {
                const msg = await getPlanMessage(targetPlanId, id);
                if (activePlan()?.id !== targetPlanId) return;
                mergeSingleMessage(msg);
              } catch { /* skip */ }
            }
          } else {
            await refreshCurrentMessageWindow(targetPlanId);
          }
        }
        lastSSEUpdate = Date.now();
      } catch (e) {
        console.error('SSE-triggered plan refresh failed:', e);
      }
    }, 150);
  }));

  // Refresh plan metadata (title, etc.) after loop.done — kept in a separate
  // effect that only tracks eventTick so that calling setActivePlan inside
  // cannot re-trigger this effect and create an infinite loop.
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last || last.type !== 'loop.done') return;
    const plan = activePlan();
    if (!plan) return;
    const evtSessionId = last.properties?.sessionId;
    if (!evtSessionId || evtSessionId !== plan.sessionId) return;
    getPlan(plan.id).then((updatedPlan) => {
      if (activePlan()?.id !== plan.id) return;
      setActivePlan((prev) => {
        if (!prev) return prev;
        return { ...prev, ...updatedPlan, title: updatedPlan.title || prev.title };
      });
      setPlans((prev) => prev.map((p) => {
        if (p.id !== updatedPlan.id) return p;
        return { ...p, ...updatedPlan, title: updatedPlan.title || p.title };
      }));
    }).catch(() => {});
  }));

  // Reactively flip allTasksCompleted on the active plan the moment the live
  // tasks signal shows every task is done — no poll cycle needed.
  createEffect(on(tasks, (currentTasks) => {
    const p = activePlan();
    if (!p || p.status !== 'locked' || p.allTasksCompleted) return;
    if (currentTasks.length === 0) return;
    if (currentTasks.every((t) => t.status === 'completed')) {
      setActivePlan((prev) => prev ? { ...prev, allTasksCompleted: true } : prev);
      setPlans((prev) => prev.map((q) => (q.id === p.id ? { ...q, allTasksCompleted: true } : q)));
      getPlan(p.id).then((updatedPlan) => {
        if (activePlan()?.id !== p.id) return;
        setActivePlan((prev) => (prev ? { ...prev, ...updatedPlan } : prev));
        setPlans((prev) => prev.map((q) => (q.id === updatedPlan.id ? { ...q, ...updatedPlan } : q)));
      }).catch(() => {});
    }
  }));

  // Handle plan.created events
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last || last.type !== 'plan.created') return;
    const created = last.properties as Plan | undefined;
    if (!created?.id) return;
    setPlans((prev) => {
      if (prev.find((p) => p.id === created.id)) return prev;
      return [created, ...prev];
    });
  }));

  // Update the plans list on plan.updated regardless of whether there is an
  // active plan — autoNamePlan finishes asynchronously and the user may have
  // navigated back to the list page by then, which would make activePlan null
  // and cause the title update to be dropped by the main SSE effect.
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last || (last.type !== 'plan.updated' && last.type !== 'plan.locked')) return;
    const updated = last.properties as Plan | undefined;
    if (!updated?.id) return;
    setPlans((prev) => prev.map((p) => {
      if (p.id !== updated.id) return p;
      // Never regress a non-empty title to empty (guards against the loop.done
      // race where a DB fetch can arrive before autoNamePlan has saved).
      return { ...p, ...updated, title: updated.title || p.title };
    }));
  }));

  // On SSE reconnect, refresh active plan (messages + plan metadata + tasks)
  createEffect(on(server.connected, (isConnected) => {
    if (!isConnected) return;
    const plan = activePlan();
    if (!plan) return;
    Promise.all([
      getPlanMessages(plan.id),
      getPlan(plan.id),
      listTasks(plan.id),
    ]).then(([page, updatedPlan, updatedTasks]) => {
      if (activePlan()?.id !== plan.id) return;
      if (hasMoreNewer()) {
        const newestId = newestMessageId(messagesRaw(), plan.sessionId);
        if (newestId && page.items.some((m) => m.info.id > newestId)) {
          setHasMoreNewer(true);
        }
      } else {
        setMessages(page.items);
        setHasMoreNewer(false);
      }
      setActivePlan((prev) => prev ? { ...prev, ...updatedPlan, title: updatedPlan.title || prev.title } : prev);
      setPlans((prev) => prev.map((p) => (p.id === updatedPlan.id ? { ...p, ...updatedPlan, title: updatedPlan.title || p.title } : p)));
      setTasks(updatedTasks || []);
      lastSSEUpdate = Date.now();
      refreshPlanDocument(plan.id);
    }).catch(() => {});
  }));

  const value: PlanContextValue = {
    plans,
    activePlan,
    memorySavedTokens,
    lockError,
    locking,
    planDocument,
    refreshPlanDocument,
    breakdownRetryError,
    integrationMergeRetryError,
tasks,
    hasRunningTasks,
    messages,
    loading,
    planning,
    models,
    selectedModel,
    archivePath,
    dismissArchiveNotification,
    selectModel,
    reasoningMode,
    setReasoningMode,
    reasoningUI: reasoningUIForModel,
    selectPlan,
    newPlan,
    sendPrompt: async (content: string, files?: Array<{ fileName: string; mediaType: string; data: string }>) => {
      const plan = activePlan();
      if (!plan) return;
      markPlanBusy(plan.id);

      // Upload any pending files first
      let fileMessageIds: string[] = [];
      if (files && files.length > 0) {
        for (const f of files) {
          try {
            const result = await uploadFile(plan.sessionId, f.fileName, f.mediaType, f.data);
            fileMessageIds.push(result.messageId);
          } catch (e) {
            console.error('upload file failed:', e);
          }
        }
        if (fileMessageIds.length > 0) {
          await refreshCurrentMessageWindow(plan.id);
        }
      }

      // Optimistic: add user message immediately
      const tempParts: import('../api/client').Part[] = [];
      if (content) {
        tempParts.push({
          id: 'temp-part-' + Date.now(),
          messageId: 'temp-' + Date.now(),
          sessionId: plan.sessionId,
          type: 'text',
          data: { text: content },
          createdAt: Date.now(),
          updatedAt: Date.now(),
        });
      }
      const tempUserMsg: MessageWithParts = {
        info: {
          id: 'temp-' + Date.now(),
          sessionId: plan.sessionId,
          role: 'user',
          agent: 'plan',
          createdAt: Date.now(),
        },
        parts: tempParts,
      };
      if (tempParts.length > 0) {
        setMessages((prev) => [...prev, tempUserMsg]);
      }

      // If no text content (only files), skip sending a prompt — files already uploaded as messages
      if (!content) {
        markPlanIdle();
        return;
      }

      try {
        await sendPlanPrompt(plan.id, content, selectedModel(), window.innerWidth, window.innerHeight, reasoningModeParam());
        // Always remove temp optimistic messages after the real message has been
        // fetched. Previously this only ran when hasMoreNewer() was true, which
        // meant the temp message lingered in normal tail mode and appeared as a
        // duplicate next to the real user message returned by the server.
        await refreshCurrentMessageWindow(plan.id);
        setMessagesRaw((prev) => prev.filter((m) => !m.info.id.startsWith('temp-')));
        startBgPoll(plan.id);
        startPolling(plan.id);
        // autoNamePlan runs async on the backend — title backfill happens inside
        // the low-frequency bgPoll backup, so no dedicated title timer is needed.
      } catch (e) {
        console.error('send plan prompt failed:', e);
        markPlanIdle();
      }
    },
    retryMessage: async (messageId: string) => {
      const plan = activePlan();
      if (!plan) return;
      markPlanBusy(plan.id);
      try {
        await retryPlanPrompt(plan.id, messageId, {
          model: selectedModel(),
          viewportWidth: window.innerWidth,
          viewportHeight: window.innerHeight,
          reasoningMode: reasoningModeParam(),
        });
        await refreshCurrentMessageWindow(plan.id);
        startBgPoll(plan.id);
        startPolling(plan.id);
      } catch (e) {
        console.error('retry plan prompt failed:', e);
        markPlanIdle();
      }
    },
    abort,
    lockPlan,
    retryBreakdown,
    retryPlanIntegrationMerge,
    refresh,
    createTasksFromBreakdown,
    startTaskById,
    completeTaskById,
    retryChainMergeById,
    failTaskById,
    retryTaskById,
    rerunTaskById,
    startAllTasks,
    deletePlan,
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
  };

  return (
    <PlanContext.Provider value={value}>
      {props.children}
    </PlanContext.Provider>
  );
};

export function usePlan() {
  const ctx = useContext(PlanContext);
  if (!ctx) throw new Error('usePlan must be used within PlanProvider');
  return ctx;
}