import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal } from 'solid-js';
import { getPath, getConfig, getVCS, getMode, getRunningSessions } from '../api/client';
import { createSSE, type SSEEvent } from '../api/sse';
import { createEventWS } from '../api/event-ws';
import { getActiveWorkspace, setPersistedWorkspace } from '../lib/workspace';

interface ServerContextValue {
  directory: () => string;
  branch: () => string;
  isGitRepo: () => boolean;
  hasRemote: () => boolean;
  ghInstalled: () => boolean;
  mode: () => 'build' | 'plan';
  connected: () => boolean;
  /** Increments when leaving fully-disconnected → connected (not per channel). */
  connectionEpoch: () => number;
  memoryEnabled: () => boolean;
  memoryProvider: () => string;
  searchRunning: () => boolean;
  // Monotonically increasing counter that ticks on every relevant push event.
  eventTick: () => number;
  lastEvent: () => SSEEvent | null;
  /** Timestamp (ms) of last business push from SSE or WebSocket. */
  lastPushAt: () => number;
  /** Mark that a push was received (also used by session after applying updates). */
  markPush: () => void;
  /** Map of session ID → directory for sessions with an active agent loop. */
  runningSessions: () => Map<string, string>;
  /** True when any session in the current workspace has an active agent loop. */
  hasRunningSessions: () => boolean;
}

const ServerContext = createContext<ServerContextValue>();

function getWorkspaceFromURL(): string {
  return getActiveWorkspace();
}

export const ServerProvider: ParentComponent = (props) => {
  const urlWorkspace = getWorkspaceFromURL();
  const [directory, setDirectory] = createSignal(urlWorkspace);
  const [branch, setBranch] = createSignal('');
  const [isGitRepo, setIsGitRepo] = createSignal(true);
  const [hasRemote, setHasRemote] = createSignal(true);
  const [ghInstalled, setGhInstalled] = createSignal(true);
  const [mode, setMode] = createSignal<'build' | 'plan'>('build');
  const [connected, setConnected] = createSignal(false);
  const [connectionEpoch, setConnectionEpoch] = createSignal(0);
  const [memoryEnabled, setMemoryEnabled] = createSignal(false);
  const [memoryProvider, setMemoryProvider] = createSignal('');
  const [searchRunning, setSearchRunning] = createSignal(false);
  const [eventTick, setEventTick] = createSignal(0);
  const [lastEvent, setLastEvent] = createSignal<SSEEvent | null>(null);
  const [lastPushAt, setLastPushAt] = createSignal(0);
  const [sseUp, setSseUp] = createSignal(false);
  const [wsUp, setWsUp] = createSignal(false);
  const [runningSessions, setRunningSessions] = createSignal<Map<string, string>>(new Map());
  const hasRunningSessions = () => {
    const dir = directory();
    if (!dir) return runningSessions().size > 0;
    for (const [, sessionDir] of runningSessions()) {
      if (sessionDir === dir) return true;
    }
    return false;
  };

  /** Fetch authoritative running-session set from the backend (workspace-scoped). */
  async function syncRunningSessionsFromServer() {
    try {
      const resp = await getRunningSessions();
      const dir = directory();
      setRunningSessions((prev) => {
        const next = new Map(prev);
        // Remove sessions from this workspace that are no longer running
        for (const [sid, sessionDir] of next) {
          if (sessionDir === dir) next.delete(sid);
        }
        // Add sessions reported as running in this workspace
        for (const sid of (resp.sessionIds || [])) {
          next.set(sid, dir);
        }
        return next;
      });
    } catch { /* non-critical */ }
  }

  const markPush = () => setLastPushAt(Date.now());
  let lastBizKey = '';
  let lastBizAt = 0;

  const syncConnected = () => {
    setConnected(sseUp() || wsUp());
  };

  if (!urlWorkspace) {
    getPath().then((info) => {
      setDirectory(info.directory);
      setPersistedWorkspace(info.directory);
    }).catch(() => { /* ignore */ });
  } else {
    getPath().then((info) => {
      setDirectory(info.directory);
      setPersistedWorkspace(info.directory);
    }).catch(() => { /* keep URL workspace */ });
  }

  getVCS().then((info) => {
    if (info.branch) setBranch(info.branch);
    setIsGitRepo(info.isGitRepo ?? true);
    setHasRemote(info.hasRemote ?? true);
    setGhInstalled(info.ghInstalled ?? true);
  }).catch(() => { /* ignore */ });

  getMode().then((info) => {
    if (info.mode) setMode(info.mode as 'build' | 'plan');
  }).catch(() => { /* ignore */ });

  getConfig().then((config) => {
    setMemoryEnabled(config.memoryEnabled);
    setMemoryProvider(config.memoryProvider ?? '');
    setSearchRunning((config as any).searchRunning ?? false);
  }).catch(() => { /* ignore */ });

  // Bootstrap running-session state from the backend on startup.
  syncRunningSessionsFromServer();

  const handlePushEvent = (event: SSEEvent, source: 'sse' | 'ws') => {
    if (event.type === 'server.connected') {
      // Only bump epoch when leaving fully-disconnected → connected.
      // SSE and WS both emit connected; bumping twice caused double full refreshes.
      const wasDown = !sseUp() && !wsUp();
      if (source === 'sse') setSseUp(true);
      else setWsUp(true);
      syncConnected();
      if (wasDown) {
        setConnectionEpoch((n) => n + 1);
        // Resync running sessions from the backend after reconnection.
        syncRunningSessionsFromServer();
      }
      return;
    }
    if (event.type === 'server.disconnected') {
      if (source === 'sse') setSseUp(false);
      syncConnected();
      return;
    }
    if (event.type === 'server.ws.disconnected') {
      setWsUp(false);
      syncConnected();
      return;
    }
    if (event.type === 'server.config') {
      setMemoryEnabled(!!event.properties?.memoryEnabled);
      setMemoryProvider(event.properties?.memoryProvider ?? '');
      return;
    }
    if (event.type === 'server.heartbeat') {
      return;
    }

    // Track running sessions via loop.started / loop.done
    if (event.type === 'loop.started') {
      const sid = event.properties?.sessionId;
      const dir = event.properties?.directory || directory();
      if (sid) {
        setRunningSessions((prev) => {
          const next = new Map(prev);
          next.set(sid, dir);
          return next;
        });
      }
      // fall through to eventTick for other handlers
    }
    if (event.type === 'loop.done') {
      const sid = event.properties?.sessionId;
      if (sid) {
        setRunningSessions((prev) => {
          const next = new Map(prev);
          next.delete(sid);
          return next;
        });
      }
      // fall through to eventTick for other handlers
    }

    // Deduplicate identical business events delivered on both SSE and WS.
    const bizKey = `${event.type}:${event.properties?.id ?? ''}:${event.properties?.messageId ?? ''}:${event.properties?.partId ?? ''}:${event.properties?.sessionId ?? ''}`;
    const now = Date.now();
    if (bizKey === lastBizKey && now - lastBizAt < 100) {
      markPush();
      return;
    }
    lastBizKey = bizKey;
    lastBizAt = now;
    markPush();
    setLastEvent(event);
    setEventTick((n) => n + 1);
  };

  createSSE('/event', (event) => handlePushEvent(event, 'sse'));
  createEventWS((event) => handlePushEvent(event, 'ws'));

  const value: ServerContextValue = {
    directory,
    branch,
    isGitRepo,
    hasRemote,
    ghInstalled,
    mode,
    connected,
    connectionEpoch,
    memoryEnabled,
    memoryProvider,
    searchRunning,
    eventTick,
    lastEvent,
    lastPushAt,
    markPush,
    runningSessions,
    hasRunningSessions,
  };

  return (
    <ServerContext.Provider value={value}>
      {props.children}
    </ServerContext.Provider>
  );
};

export function useServer() {
  const ctx = useContext(ServerContext);
  if (!ctx) throw new Error('useServer must be used within ServerProvider');
  return ctx;
}
