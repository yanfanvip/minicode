import { createEffect, on, onCleanup, Show, For, createSignal, onMount } from 'solid-js';
import { useTerminal, useTerminalDirectory } from '../context/terminal';
import { useServer } from '../context/server';
import { connectTerminal, fetchTerminalSessions, createTerminalSession, deleteTerminalSession } from '../lib/terminal-ws';
import { loadScript, loadStylesheet, vendorUrl } from '../lib/vendor';
import { getActiveWorkspace } from '../lib/workspace';

/** Extract the last folder name from a workspace path (works for both Windows and Unix). */
function getFolderName(dir: string): string {
  if (!dir) return '';
  const parts = dir.replace(/\\/g, '/').split('/').filter(Boolean);
  return parts[parts.length - 1] || '';
}

type XtermTerminal = InstanceType<NonNullable<Window['Terminal']>> & {
  attachCustomKeyEventHandler(handler: (e: KeyboardEvent) => boolean): void;
};
type XtermFitAddon = InstanceType<NonNullable<Window['FitAddon']>>;

async function loadXterm() {
  await Promise.all([
    loadStylesheet(vendorUrl('xterm/xterm.css')),
    loadScript(vendorUrl('xterm/xterm.min.js')),
    loadScript(vendorUrl('xterm/addon-fit.min.js')),
  ]);
  const TerminalRaw = window.Terminal as unknown;
  const FitAddonRaw = window.FitAddon as unknown;
  const Terminal = resolveVendorCtor(TerminalRaw, 'Terminal');
  const FitAddon = resolveVendorCtor(FitAddonRaw, 'FitAddon');
  if (!Terminal || !FitAddon) {
    throw new Error('xterm vendor scripts did not expose Terminal / FitAddon');
  }
  return { Terminal, FitAddon };
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AnyCtor = new (...args: any[]) => unknown;

function resolveVendorCtor(mod: unknown, name: string): AnyCtor | null {
  if (typeof mod === 'function') return mod as AnyCtor;
  if (mod && typeof mod === 'object') {
    const o = mod as Record<string, unknown>;
    if (typeof o.default === 'function') return o.default as AnyCtor;
    if (typeof o[name] === 'function') return o[name] as AnyCtor;
  }
  return null;
}

/** Per-session runtime state managed outside of Solid signals for performance. */
interface SessionRuntime {
  id: string;
  term: XtermTerminal | null;
  fitAddon: XtermFitAddon | null;
  conn: ReturnType<typeof connectTerminal> | null;
  container: HTMLDivElement | null;
  connectionId: number;
  disposed: boolean;
  cleanupFns: (() => void)[];
}

const MAX_RECONNECT_ATTEMPTS = 5;
const RECONNECT_BASE_DELAY_MS = 1000;
const RECONNECT_MAX_DELAY_MS = 10000;

// Global registry of session runtimes so the panel can manage them.
const runtimes = new Map<string, SessionRuntime>();

export default function TerminalPanel() {
  const terminal = useTerminal();
  const directory = useTerminalDirectory();
  const server = useServer();
  let contentRef: HTMLDivElement | undefined;
  const [xtermLoaded, setXtermLoaded] = createSignal(false);

  // Lazy-load xterm once
  let xtermPromise: Promise<void> | null = null;
  function ensureXterm() {
    if (!xtermPromise) {
      xtermPromise = loadXterm().then(() => setXtermLoaded(true));
    }
    return xtermPromise;
  }

  // On page unload, close all connections
  const onBeforeUnload = () => {
    for (const [, rt] of runtimes) {
      rt.conn?.close();
      rt.conn = null;
    }
  };
  window.addEventListener('beforeunload', onBeforeUnload);
  window.addEventListener('pagehide', onBeforeUnload);
  onCleanup(() => {
    window.removeEventListener('beforeunload', onBeforeUnload);
    window.removeEventListener('pagehide', onBeforeUnload);
  });

  // --- Server-side session syncing ---
  // Primary: push events via SSE/WS event bus ("terminal.sessions.updated").
  // Fallback: a long-interval timer to catch any missed events (e.g. reconnects).
  const FALLBACK_POLL_MS = 30000;
  let fallbackTimer: ReturnType<typeof setInterval> | null = null;

  /** Fetch sessions from the server and sync into the local signal. */
  async function pollSessions() {
    try {
      const serverSessions = await fetchTerminalSessions();
      // Build a map of existing local sessions to preserve serverSessionId
      const prevSessions = terminal.sessions();
      const prevMap = new Map(prevSessions.map(s => [s.id, s]));

      const synced = serverSessions
        .filter(sv => !deletingSessions.has(sv.id))
        .map(sv => {
          const local = prevMap.get(sv.id);
          return {
            id: sv.id,
            // Preserve the local serverSessionId if we already know it (e.g. from WebSocket connected message)
            serverSessionId: local?.serverSessionId ?? sv.id,
            connected: sv.connected,
            // Prefer local label if server label is empty (fallback for race conditions)
            label: sv.label || local?.label || '',
            directory: sv.cwd,
            createdAt: sv.createdAt,
          };
        });

      terminal.setSessions(() => synced);

      // If active session was removed, switch to the first available
      if (synced.length > 0 && !synced.find(s => s.id === terminal.activeSessionId())) {
        terminal.setActiveSessionId(synced[0].id);
        terminal.bumpSessionKey();
      } else if (synced.length === 0) {
        terminal.setActiveSessionId(null);
      }
    } catch {
      // Silently ignore polling errors
    }
  }

  onMount(() => {
    // Initial fetch
    pollSessions();

    // Fallback polling at long interval to catch any missed push events
    fallbackTimer = setInterval(pollSessions, FALLBACK_POLL_MS);
    onCleanup(() => {
      if (fallbackTimer) clearInterval(fallbackTimer);
    });
  });

  // Listen for terminal session change events from the backend event bus.
  // This is the primary mechanism — replaces the former 5-second polling.
  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (last?.type === 'terminal.sessions.updated') {
      void pollSessions();
    }
  }));

  // When panel opens, auto-create a session on the server if none exists
  let hasInitialized = false;
  createEffect(() => {
    if (!terminal.visible()) {
      hasInitialized = false;
      return;
    }
    if (hasInitialized) return;
    hasInitialized = true;
    // Trigger an immediate poll
    void pollSessions().then(() => {
      if (terminal.sessions().length === 0) {
        void createNewSession();
      }
    });
  });

  // Connect/disconnect sessions when the session list or visibility changes
  createEffect(() => {
    if (!terminal.visible()) return;
    const key = terminal.sessionKey();
    const activeId = terminal.activeSessionId();
    const sessList = terminal.sessions();

    // Lazily load xterm then mount the active session
    if (xtermLoaded() && activeId) {
      mountSession(activeId, sessList, key);
    } else if (!xtermLoaded()) {
      void ensureXterm().then(() => {
        if (terminal.visible() && terminal.activeSessionId()) {
          mountSession(terminal.activeSessionId()!, terminal.sessions(), key);
        }
      });
    }

    // Clean up runtimes for sessions that no longer exist
    const activeIds = new Set(sessList.map(s => s.id));
    for (const [id, rt] of runtimes) {
      if (!activeIds.has(id)) {
        destroyRuntime(rt);
        runtimes.delete(id);
      }
    }
  });

  function mountSession(sessionId: string, sessList: ReturnType<typeof terminal.sessions>, key: number) {
    let rt = runtimes.get(sessionId);
    // If the runtime exists but its container was removed from the DOM
    // (e.g., panel was closed and reopened within the 200ms cleanup delay),
    // destroy it so mountSession recreates it with a fresh container.
    if (rt && rt.container && !document.contains(rt.container)) {
      destroyRuntime(rt);
      runtimes.delete(sessionId);
      rt = undefined;
    }
    if (!rt) {
      rt = { id: sessionId, term: null, fitAddon: null, conn: null, container: null, connectionId: 0, disposed: false, cleanupFns: [] };
      runtimes.set(sessionId, rt);
    }

    const sessData = sessList.find(s => s.id === sessionId);
    if (!sessData) return;

    // Find or create container
    if (!rt.container && contentRef) {
      const div = document.createElement('div');
      div.className = 'terminal-panel-session-view';
      div.style.cssText = 'flex:1;min-height:0;overflow:hidden;';
      contentRef.appendChild(div);
      rt.container = div;
    }

    if (!rt.container) return;
    // Show this container, hide others
    if (contentRef) {
      for (let i = 0; i < contentRef.children.length; i++) {
        const child = contentRef.children[i] as HTMLElement;
        child.style.display = child === rt.container ? '' : 'none';
      }
    }

    if (rt.term) {
      // Already mounted — make sure it fits and the connection is alive.
      // Reconnect if the previous connection was cleaned up or closed.
      if (!rt.conn || !rt.conn.isConnected()) {
        // Clean up old connection handlers before reconnecting
        if (rt.conn) {
          rt.conn.stopHeartbeat();
          rt.conn.close();
        }
        const thisConnId = ++rt!.connectionId;
        connectSession(rt!, sessData.directory, sessData.serverSessionId, thisConnId, sessData.label);
      }
      requestAnimationFrame(() => {
        rt!.fitAddon?.fit();
      });
      return;
    }

    // Create xterm and connect
    void (async () => {
      if (rt!.disposed) return;
      const { Terminal, FitAddon } = await loadXterm();
      // Guard against duplicate IIFEs: if another mountSession call already
      // created the terminal while we were loading xterm, bail out.
      if (rt!.disposed || !rt!.container || rt!.term) return;

      const term = new Terminal({
        cursorBlink: true,
        fontSize: 13,
        fontFamily: 'Consolas, "Cascadia Mono", "Courier New", monospace',
        theme: {
          background: '#0d0d10',
          foreground: '#e4e4e7',
          cursor: '#60a5fa',
          selectionBackground: 'rgba(96, 165, 250, 0.3)',
        },
      }) as XtermTerminal;
      const fitAddon = new FitAddon() as XtermFitAddon;
      term.loadAddon(fitAddon);
      rt!.term = term;
      rt!.fitAddon = fitAddon;
      term.open(rt!.container!);
      // Ensure xterm has focus so keyboard input works immediately
      term.focus();

      const thisConnId = ++rt!.connectionId;
      connectSession(rt!, sessData.directory, sessData.serverSessionId, thisConnId, sessData.label);

      const fitAndResize = (refocus = false) => {
        if (rt!.disposed || thisConnId !== rt!.connectionId || !rt!.container) return;
        try {
          fitAddon.fit();
          const dims = fitAddon.proposeDimensions();
          if (dims) rt!.conn?.resize(dims.cols, dims.rows);
        } catch { /* ignore */ }
        // Only refocus when explicitly requested (e.g. on click or initial mount).
        // The ResizeObserver must NOT refocus — it would steal focus from other
        // inputs (prompt textarea, note editor, etc.) whenever the layout changes.
        if (refocus) rt!.term?.focus();
      };

      const resizeObserver = new ResizeObserver(() => fitAndResize());
      resizeObserver.observe(rt!.container!);
      requestAnimationFrame(() => {
        fitAndResize(true);
        setTimeout(() => fitAndResize(true), 100);
      });
      const onContainerMouseDown = () => fitAndResize(true);
      rt!.container!.addEventListener('mousedown', onContainerMouseDown);
      rt!.cleanupFns.push(() => {
        resizeObserver.disconnect();
        rt!.container?.removeEventListener('mousedown', onContainerMouseDown);
      });
    })();
  }

  function connectSession(rt: SessionRuntime, dir: string, serverSessionId: string | null, thisConnId: number, label?: string) {
    if (rt.disposed || thisConnId !== rt.connectionId || !rt.term) return;

    const conn = connectTerminal(dir, serverSessionId, label);
    rt.conn = conn;

    // Don't set connected: false here — let the server-side state (via pollSessions)
    // drive the connected flag. This avoids a brief flash if pollSessions fires
    // during connection setup before the first data arrives.

    const offData = conn.onData((data) => {
      if (thisConnId !== rt!.connectionId) return;
      rt!.term?.write(data);
    });
    // Mark connected once when the server acknowledges the connection. This runs
    // a single time (not per data frame), avoiding the reactive session-list
    // re-render storm that per-frame setSessions caused under heavy terminal
    // output (multiple open terminals would freeze the whole browser tab).
    const offConnect = conn.onConnect((sessId) => {
      if (thisConnId !== rt!.connectionId) return;
      if (!sessId) return;
      terminal.setSessions(prev => prev.map(s =>
        s.id === rt!.id ? { ...s, connected: true, serverSessionId: sessId } : s
      ));
    });
    // Track whether the server sent an "exit" message (clean shell exit)
    // so we don't auto-reconnect after the user intentionally exits the shell.
    let shellExited = false;
    // Track whether the server explicitly rejected the session (e.g. expired).
    let sessionRejected = false;

    const offExit = conn.onExit((code) => {
      if (thisConnId !== rt!.connectionId) return;
      shellExited = true;
      rt!.term?.writeln(`\r\n\x1b[90m[进程已退出，代码 ${code}]\x1b[0m`);
      terminal.setSessions(prev => prev.map(s =>
        s.id === rt!.id ? { ...s, connected: false } : s
      ));
    });
    const offError = conn.onError((msg) => {
      if (thisConnId !== rt!.connectionId) return;
      rt!.term?.writeln(`\r\n\x1b[31m[${msg}]\x1b[0m`);
      // If the server rejected the session (expired, etc.), don't auto-reconnect.
      if (msg.includes('expired') || msg.includes('not found')) {
        sessionRejected = true;
      }
    });
    const offClose = conn.onClose(() => {
      terminal.setSessions(prev => prev.map(s =>
        s.id === rt!.id ? { ...s, connected: false } : s
      ));
      offData(); offConnect(); offExit(); offError(); offClose();
      // Only auto-reconnect on unexpected disconnections (network drop, proxy
      // timeout, etc.). If the shell exited cleanly or the server rejected the
      // session, do NOT reconnect — the user should create a new session.
      if (!shellExited && !sessionRejected && thisConnId === rt!.connectionId && !rt!.disposed) {
        attemptReconnect(rt, dir, thisConnId, 0);
      }
    });

    conn.startHeartbeat();

    const offInput = rt!.term!.onData((data: string) => {
      conn.sendInput(data);
    });

    rt!.cleanupFns.push(
      () => { conn.stopHeartbeat(); offData(); offConnect(); offExit(); offError(); offClose(); offInput.dispose(); conn.close(); }
    );
  }

  function attemptReconnect(rt: SessionRuntime, dir: string, thisConnId: number, attempt: number) {
    if (rt.disposed || thisConnId !== rt.connectionId) return;
    if (attempt >= MAX_RECONNECT_ATTEMPTS) {
      rt.term?.writeln(`\r\n\x1b[90m[连接断开，请重新连接]\x1b[0m`);
      return;
    }
    const delay = Math.min(RECONNECT_MAX_DELAY_MS, RECONNECT_BASE_DELAY_MS * Math.pow(2, attempt));
    setTimeout(() => {
      if (rt.disposed || thisConnId !== rt.connectionId) return;
      const currentSess = terminal.sessions().find(s => s.id === rt.id);
      connectSession(rt, dir, currentSess?.serverSessionId ?? null, thisConnId, currentSess?.label);
    }, delay);
  }

  function destroyRuntime(rt: SessionRuntime) {
    if (rt.disposed) return;
    rt.disposed = true;
    rt.connectionId++;
    for (const fn of rt.cleanupFns) fn();
    rt.cleanupFns = [];
    rt.conn = null;
    rt.term?.dispose();
    rt.term = null;
    rt.fitAddon = null;
    rt.container?.remove();
    rt.container = null;
  }

  // Track session IDs that are being deleted to prevent poll from re-adding them
  const deletingSessions = new Set<string>();

  function disconnectSession(id: string) {
    const rt = runtimes.get(id);
    if (rt) {
      destroyRuntime(rt);
      runtimes.delete(id);
    }
    // Mark as deleting so pollSessions won't re-add it
    deletingSessions.add(id);
    // Remove from server
    void deleteTerminalSession(id).then(() => {
      deletingSessions.delete(id);
    }).catch(() => {
      deletingSessions.delete(id);
    });
    // Optimistically remove locally
    terminal.setSessions(prev => prev.filter(s => s.id !== id));
    // If we deleted the active session, switch to another or none
    if (terminal.activeSessionId() === id) {
      const remaining = terminal.sessions().filter(s => !deletingSessions.has(s.id));
      terminal.setActiveSessionId(remaining.length > 0 ? remaining[0].id : null);
      terminal.bumpSessionKey();
    }
  }

  function createNewSession() {
    const dir = directory() || getActiveWorkspace();
    const sessNum = terminal.sessions().length + 1;
    const wsName = getFolderName(dir);
    const label = wsName ? `终端 ${sessNum} - ${wsName}` : `终端 ${sessNum}`;
    // Use crypto.randomUUID() to avoid ID collisions across multiple browser windows.
    const id = `session-${crypto.randomUUID()}`;

    void createTerminalSession(id, label, dir).then((created) => {
      if (created) {
        terminal.setSessions(prev => [...prev, {
          id: created.id,
          serverSessionId: created.id,
          connected: false,
          label: created.label,
          directory: created.cwd,
          createdAt: created.createdAt,
        }]);
      }
      terminal.setActiveSessionId(id);
      terminal.bumpSessionKey();
      // No need to manually poll — the server publishes terminal.sessions.updated
      // which triggers pollSessions() via the event bus listener.
    });
  }

  function switchSession(id: string) {
    if (id === terminal.activeSessionId()) return;
    // Hide current session's xterm
    const currentId = terminal.activeSessionId();
    if (currentId) {
      const currentRt = runtimes.get(currentId);
      if (currentRt?.container) currentRt.container.style.display = 'none';
    }
    terminal.setActiveSessionId(id);
    terminal.bumpSessionKey();
  }

  // Clean up all runtimes on panel close
  createEffect(() => {
    if (!terminal.visible()) {
      // Synchronous cleanup — no delay needed.
      // beforeunload/pagehide handlers above already handle page navigation.
      for (const [id, rt] of runtimes) {
        destroyRuntime(rt);
      }
      runtimes.clear();
    }
  });

  const startResize = (e: MouseEvent) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = terminal.height();
    const onMove = (ev: MouseEvent) => {
      const delta = startY - ev.clientY;
      terminal.setHeight(startH + delta);
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  };

  return (
    <Show when={terminal.visible()}>
      {(() => {
        // Ensure xterm instances are disposed while their container DOM nodes
        // are still attached. SolidJS runs this before removing DOM when `when` becomes false.
        onCleanup(() => {
          for (const [, rt] of runtimes) {
            destroyRuntime(rt);
          }
          runtimes.clear();
        });
        return (
      <div class="terminal-panel" style={{ height: `${terminal.height()}px` }}>
        {/* Drag handle at top edge */}
        <div
          class="terminal-panel-drag-bar"
          onmousedown={startResize}
          title="拖拽调整高度"
        />
        <div class="terminal-panel-content">
          {/* Session manager — always visible on the right */}
          <div class="terminal-manager">
            <div class="terminal-manager-header">
              <span>会话</span>
              <button
                class="terminal-manager-add-btn"
                title="新建会话"
                onClick={createNewSession}
              >
                <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round">
                  <line x1="6" y1="2" x2="6" y2="10" />
                  <line x1="2" y1="6" x2="10" y2="6" />
                </svg>
              </button>
            </div>
            <div class="terminal-manager-list">
              <For each={terminal.sessions()}>
                {(sess) => (
                  <div
                    class={`terminal-manager-item ${sess.id === terminal.activeSessionId() ? 'active' : ''}`}
                    onClick={() => switchSession(sess.id)}
                  >
                    <span
                      class={`terminal-manager-dot ${sess.connected ? 'connected' : 'disconnected'}`}
                    />
                    <span class="terminal-manager-label">{sess.label}</span>
                    <button
                      class="terminal-manager-disconnect-btn"
                      title="断开连接"
                      onClick={(e) => { e.stopPropagation(); disconnectSession(sess.id); }}
                    >
                      <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round">
                        <line x1="2" y1="2" x2="8" y2="8" />
                        <line x1="8" y1="2" x2="2" y2="8" />
                      </svg>
                    </button>
                  </div>
                )}
              </For>
              <Show when={terminal.sessions().length === 0}>
                <div class="terminal-manager-empty">无会话</div>
              </Show>
            </div>
          </div>
          {/* Xterm container area — flex: 1 */}
          <div ref={contentRef} class="terminal-panel-body" />
        </div>
      </div>
        );
      })()}
      </Show>
  );
}
