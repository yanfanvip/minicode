import { createEffect, onCleanup, onMount, Show, For, createSignal } from 'solid-js';
import { useTerminal, useTerminalDirectory } from '../context/terminal';
import { connectTerminal, deleteTerminalSession } from '../lib/terminal-ws';
import { loadScript, loadStylesheet, vendorUrl } from '../lib/vendor';
import { getActiveWorkspace } from '../lib/workspace';

/** Extract the last folder name from a workspace path (works for both Windows and Unix). */
function getFolderName(dir: string): string {
  if (!dir) return '';
  const parts = dir.replace(/\\/g, '/').split('/').filter(Boolean);
  return parts[parts.length - 1] || '';
}

/**
 * Generate a unique session id. `crypto.randomUUID()` is only available in
 * secure contexts (HTTPS or localhost); under plain HTTP on a real host it is
 * undefined, so fall back to a random hex string.
 */
function newSessionId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `session-${crypto.randomUUID()}`;
  }
  // Fallback: 32 hex chars from Math.random (collision-safe enough for ids)
  // plus a timestamp-based suffix to further reduce collisions.
  const rand = () =>
    Math.floor(Math.random() * 0x100000000)
      .toString(16)
      .padStart(8, '0');
  return `session-${Date.now().toString(16)}-${rand()}${rand()}${rand()}${rand()}`;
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
  /** Runtime-level cleanups (ResizeObserver, listeners); run once on destroy. */
  cleanupFns: (() => void)[];
  /** Per-connection cleanups (WS handlers, term.onData); run on every (re)connect. */
  connCleanups: (() => void)[];
  /** Pending reconnect timer for this session (per-session, never shared). */
  reconnectTimer: ReturnType<typeof setTimeout> | null;
  /** Number of consecutive reconnect attempts since the last successful connection. */
  reconnectAttempts: number;
}

// Global registry of session runtimes so the panel can manage them.
const runtimes = new Map<string, SessionRuntime>();

export default function TerminalPanel() {
  const terminal = useTerminal();
  const directory = useTerminalDirectory();
  let contentRef: HTMLDivElement | undefined;
  const [xtermLoaded, setXtermLoaded] = createSignal(false);

  // Reconnect back-off: starts at 1.5 s and doubles up to 30 s. After
  // MAX_RECONNECT_ATTEMPTS consecutive failures we print a one-time notice but
  // keep retrying at the 30 s cap so a recovered server is picked up
  // automatically. EVERY (re)connect goes through scheduleReconnect — no path
  // may call connectSession directly for a previously-connected runtime:
  // the mount effect re-runs on every setSessions (including the ones emitted
  // by its own close events), so a direct connect would loop as fast as the
  // server refuses connections and freeze the whole page (this happened after
  // long idle periods followed by a server outage/restart).
  const RECONNECT_BASE_MS = 1500;
  const RECONNECT_MAX_MS = 30_000;
  const MAX_RECONNECT_ATTEMPTS = 10;

  // Lazy-load xterm once
  let xtermPromise: Promise<void> | null = null;
  function ensureXterm() {
    if (!xtermPromise) {
      xtermPromise = loadXterm().then(() => setXtermLoaded(true));
    }
    return xtermPromise;
  }

  // On real page unload, detach all connections cleanly. `detachRuntime`
  // deregisters the connection handlers first, so the resulting close event
  // cannot trigger setSessions/reconnect on a dying page. Note: pagehide is
  // deliberately NOT handled here — closing the socket on pagehide (tab switch,
  // app switch) used to immediately auto-reconnect anyway; keeping the socket
  // open lets hidden tabs keep their shells with zero churn, and if the browser
  // tears the socket down anyway the close path + backoff handles it.
  const onBeforeUnload = () => {
    for (const [, rt] of runtimes) {
      detachRuntime(rt);
    }
  };
  window.addEventListener('beforeunload', onBeforeUnload);
  onCleanup(() => {
    window.removeEventListener('beforeunload', onBeforeUnload);
  });

  // Recovery hooks: after a long idle period (laptop sleep, server outage,
  // tab hidden) the WebSocket may be dead or half-open. When the network
  // comes back or the tab becomes visible again, make sure every session is
  // reconnecting. All reconnects funnel through scheduleReconnect (backoff,
  // single timer per session), so these events can never storm the server.
  const reconnectAll = () => {
    if (!terminal.visible()) return;
    for (const [, rt] of runtimes) {
      if (rt.disposed || rt.reconnectTimer) continue;
      if (rt.conn?.isConnected() || rt.conn?.isConnecting()) continue;
      const sess = terminal.sessions().find(s => s.id === rt.id);
      if (!sess) continue;
      scheduleReconnect(rt, sess.directory, sess.label, true);
    }
  };
  const onOnline = () => reconnectAll();
  const onPageShow = () => reconnectAll();
  const onVisibilityChange = () => {
    if (document.visibilityState === 'visible') reconnectAll();
  };
  window.addEventListener('online', onOnline);
  window.addEventListener('pageshow', onPageShow);
  document.addEventListener('visibilitychange', onVisibilityChange);
  onCleanup(() => {
    window.removeEventListener('online', onOnline);
    window.removeEventListener('pageshow', onPageShow);
    document.removeEventListener('visibilitychange', onVisibilityChange);
  });

  // --- Session handling is entirely client-side ---
  // The browser maintains the session list locally and never queries the
  // server for it. Each session is created with a local id; the server only
  // tracks id→session for lifecycle (grace reaping / explicit delete) and
  // reuses the id on reconnect. `connected` is driven locally by onConnect/onClose.

  // When panel opens, auto-create a session if none exists
  let hasInitialized = false;
  createEffect(() => {
    if (!terminal.visible()) {
      hasInitialized = false;
      return;
    }
    if (hasInitialized) return;
    hasInitialized = true;
    if (terminal.sessions().length === 0) {
      createNewSession();
    }
  });

  // When every session is gone (all connections closed/disconnected), close
  // the panel itself so no empty console box lingers. Guarded by
  // hasInitialized so the auto-create effect above can provision a session
  // first when the panel opens.
  createEffect(() => {
    if (!terminal.visible() || !hasInitialized) return;
    if (terminal.sessions().length === 0) {
      terminal.close();
    }
  });

  // Mobile virtual-keyboard avoidance: when the on-screen keyboard opens the
  // visual viewport shrinks while the layout viewport (100dvh) stays the same,
  // so the bottom panel gets covered by the keyboard. Track the covered height
  // and lift the panel above the keyboard via margin-bottom.
  const [keyboardInset, setKeyboardInset] = createSignal(0);
  onMount(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const update = () => {
      const covered = Math.max(0, window.innerHeight - vv.height - vv.offsetTop);
      setKeyboardInset(covered);
    };
    vv.addEventListener('resize', update);
    vv.addEventListener('scroll', update);
    update();
    onCleanup(() => {
      vv.removeEventListener('resize', update);
      vv.removeEventListener('scroll', update);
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
    // (e.g., panel was closed and reopened), re-attach it instead of
    // destroying — this preserves the xterm scrollback buffer.
    if (rt && rt.container && !document.contains(rt.container)) {
      if (contentRef) {
        contentRef.appendChild(rt.container);
        rt.container.style.display = ''; // show it
      } else {
        // contentRef not ready yet; will retry on next effect run
        return;
      }
    }
    if (!rt) {
      rt = { id: sessionId, term: null, fitAddon: null, conn: null, container: null, connectionId: 0, disposed: false, cleanupFns: [], connCleanups: [], reconnectTimer: null, reconnectAttempts: 0 };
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
      //
      // IMPORTANT: never connect directly here. This effect re-runs on every
      // setSessions — including the ones emitted by our own close handlers —
      // so a direct connectSession would loop connect→fail→close→effect→
      // connect at whatever rate the server refuses connections, leaking a
      // term.onData handler + ResizeObserver + cleanup closure per iteration
      // (the freeze users hit after long idle + server outage). Reconnects go
      // through scheduleReconnect's backoff only.
      if (!rt.conn) {
        // Fresh attach (panel reopened / runtime detached): connect at once.
        rt.reconnectAttempts = 0;
        rt.connectionId++;
        connectSession(rt, sessData.directory, rt.connectionId, sessData.label);
      } else if (!rt.conn.isConnected() && !rt.conn.isConnecting()) {
        // A previously-connected socket died: retry via the backoff scheduler
        // (no-op when a reconnect is already pending or another path won).
        scheduleReconnect(rt, sessData.directory, sessData.label);
      }
      // A CONNECTING socket is left alone — killing and re-creating handshakes
      // here is what fed the storm; the connect timeout in terminal-ws makes
      // sure a hung handshake eventually resolves into a close event.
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
        fontSize: window.innerWidth < 768 ? 11 : 13,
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
      connectSession(rt!, sessData.directory, thisConnId, sessData.label);

      // Runtime-scoped resize handler: registered once for the lifetime of the
      // terminal (not per connection) and always talks to the *current*
      // connection via rt.conn. Re-registering observers per reconnect was
      // what made them accumulate without bound during outages — every layout
      // change then fired N observers × N xterm.fit() reflows, freezing the
      // page exactly when the session recovered.
      const fitAndResize = (refocus = false) => {
        if (rt!.disposed || !rt!.container) return;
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
      // pointerdown covers both mouse and touch (see reconnect path above).
      const onContainerPointerDown = () => fitAndResize(true);
      rt!.container!.addEventListener('pointerdown', onContainerPointerDown);
      rt!.cleanupFns.push(() => {
        resizeObserver.disconnect();
        rt!.container?.removeEventListener('pointerdown', onContainerPointerDown);
      });
    })();
  }

  // Reconnect a session whose socket dropped. The server keeps the PTY alive
  // for a grace period and reuses the same id, so retrying with the same id
  // resumes the existing shell. Uses exponential backoff capped at
  // RECONNECT_MAX_MS; after MAX_RECONNECT_ATTEMPTS failures a notice is shown
  // once but retrying continues at the cap, so a recovered server is picked up
  // automatically. This is the ONLY place a reconnect is scheduled: every
  // timer is per-session and single-flight, so no event storm can build up.
  function scheduleReconnect(rt: SessionRuntime, dir: string, label?: string, immediate = false) {
    if (rt.disposed) return;
    if (rt.reconnectTimer) return;
    const attempt = rt.reconnectAttempts;
    if (attempt === MAX_RECONNECT_ATTEMPTS) {
      rt.term?.writeln('\r\n\x1b[31m[重连失败，将持续自动重试]\x1b[0m');
    }
    rt.reconnectAttempts = attempt + 1;
    const delay = immediate ? 0 : Math.min(RECONNECT_BASE_MS * Math.pow(2, attempt), RECONNECT_MAX_MS);
    rt.reconnectTimer = setTimeout(() => {
      rt.reconnectTimer = null;
      // Bail if the runtime was torn down, is no longer tracked, or another
      // path (e.g. the mount effect) already re-established a live connection.
      if (rt.disposed || !rt.term) return;
      if (!terminal.sessions().some(s => s.id === rt.id)) return;
      if (rt.conn?.isConnected() || rt.conn?.isConnecting()) return;
      rt.connectionId++;
      connectSession(rt, dir, rt.connectionId, label);
    }, delay);
  }

  function connectSession(rt: SessionRuntime, dir: string, thisConnId: number, label?: string) {
    if (rt.disposed || thisConnId !== rt.connectionId || !rt.term) return;

    // Tear down the previous connection's handlers BEFORE wiring the new one.
    // These must be cleaned per connection (not on destroy only): otherwise
    // every reconnect leaks another term.onData handler + WS handler set +
    // cleanup closure, which accumulated without bound during long outages
    // and froze the page on recovery (N handlers per keystroke / write).
    for (const fn of rt.connCleanups) fn();
    rt.connCleanups = [];

    // Pass the local session id so the server creates a session carrying the
    // same id, avoiding any id-migration between client and server.
    const conn = connectTerminal(dir, rt.id, label);
    rt.conn = conn;

    // `connected` is driven locally: onConnect marks true, onClose/onExit mark
    // false. No server-side session-list round-trip is used.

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
      // Successful connection — reset the backoff counter.
      rt!.reconnectAttempts = 0;
      terminal.setSessions(prev => prev.map(s =>
        s.id === rt!.id ? { ...s, connected: true } : s
      ));
    });
    // Track whether the server sent an "exit" message (clean shell exit).
    let shellExited = false;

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
    });
    const offClose = conn.onClose(() => {
      offData(); offConnect(); offExit(); offError(); offClose();
      // A stale or disposed connection must not touch session state: its
      // setSessions would re-trigger the mount effect and, combined with any
      // direct-reconnect path, spin connect→close→connect as fast as the
      // server can refuse connections (the page-freeze bug).
      if (shellExited || rt!.disposed || thisConnId !== rt!.connectionId) return;
      terminal.setSessions(prev => prev.map(s =>
        s.id === rt!.id ? { ...s, connected: false } : s
      ));
      // Auto-reconnect a session whose socket simply dropped, as long as the
      // shell hasn't exited and the runtime is still alive and tracked. The
      // server keeps the PTY alive for a grace period and reuses the id, so
      // this resumes the existing shell instead of spawning a new one.
      rt!.term?.writeln('\r\n\x1b[90m[连接中断，正在重连…]\x1b[0m');
      scheduleReconnect(rt!, dir, label);
    });

    const offInput = rt!.term!.onData((data: string) => {
      if (thisConnId !== rt!.connectionId) return;
      conn.sendInput(data);
    });

    rt!.connCleanups.push(
      () => { offData(); offConnect(); offExit(); offError(); offClose(); offInput.dispose(); conn.close(); }
    );
  }

  function destroyRuntime(rt: SessionRuntime) {
    if (rt.disposed) return;
    rt.disposed = true;
    rt.connectionId++;
    if (rt.reconnectTimer) { clearTimeout(rt.reconnectTimer); rt.reconnectTimer = null; }
    for (const fn of rt.connCleanups) fn();
    rt.connCleanups = [];
    for (const fn of rt.cleanupFns) fn();
    rt.cleanupFns = [];
    rt.conn = null;
    rt.term?.dispose();
    rt.term = null;
    rt.fitAddon = null;
    rt.container?.remove();
    rt.container = null;
  }

  /**
   * Detach a runtime: close the WebSocket but keep the xterm instance and
   * container alive (hidden) so the panel can be reopened without losing the
   * terminal scrollback buffer. Only per-connection resources are torn down;
   * the runtime-level ResizeObserver/listeners stay registered (they are
   * idle while the container is hidden). The connectionId bump
   * invalidates any in-flight callbacks so the close event of the dropped
   * socket cannot trigger setSessions/reconnect churn.
   */
  function detachRuntime(rt: SessionRuntime) {
    if (rt.disposed) return;
    rt.connectionId++;
    if (rt.reconnectTimer) { clearTimeout(rt.reconnectTimer); rt.reconnectTimer = null; }
    rt.reconnectAttempts = 0;
    for (const fn of rt.connCleanups) fn();
    rt.connCleanups = [];
    rt.conn = null;
    // Hide the container but don't remove it from the DOM or dispose xterm.
    if (rt.container) rt.container.style.display = 'none';
  }

  // Track session IDs that are being deleted to prevent poll from re-adding them
  const deletingSessions = new Set<string>();

  // --- Mobile long-press context menu for session items ---
  const [contextMenu, setContextMenu] = createSignal<{ x: number; y: number; sessionId: string } | null>(null);
  let longPressTimer: ReturnType<typeof setTimeout> | null = null;

  function onSessionTouchStart(e: TouchEvent, sessionId: string) {
    const touch = e.touches[0];
    longPressTimer = setTimeout(() => {
      longPressTimer = null;
      // Clamp so the menu (centered on the touch point) stays on-screen.
      const x = Math.min(Math.max(touch.clientX, 80), window.innerWidth - 80);
      const y = Math.min(Math.max(touch.clientY, 10), window.innerHeight - 100);
      setContextMenu({ x, y, sessionId });
    }, 500);
  }

  function onSessionTouchEnd() {
    if (longPressTimer) {
      clearTimeout(longPressTimer);
      longPressTimer = null;
    }
  }

  function onSessionTouchMove(e: TouchEvent) {
    // Cancel long-press if the user moves their finger
    if (longPressTimer) {
      clearTimeout(longPressTimer);
      longPressTimer = null;
    }
  }

  function closeContextMenu() {
    setContextMenu(null);
  }

  function deleteFromContextMenu() {
    const menu = contextMenu();
    if (menu) {
      disconnectSession(menu.sessionId);
      setContextMenu(null);
    }
  }

  function disconnectSession(id: string) {
    const rt = runtimes.get(id);
    if (rt) {
      destroyRuntime(rt);
      runtimes.delete(id);
    }
    // Mark as deleting so a post-delete reconnect won't resurrect the session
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
    // Use a unique id to avoid ID collisions across multiple browser windows.
    // This id is passed to the WS on connect so the server creates a
    // session carrying the same id.
    const id = newSessionId();

    terminal.setSessions(prev => [...prev, {
      id,
      connected: false,
      label,
      directory: dir,
      createdAt: Date.now(),
    }]);
    terminal.setActiveSessionId(id);
    terminal.bumpSessionKey();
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

  // On panel close, detach WebSocket connections and hide containers but keep
  // xterm instances alive so that reopening the panel restores the terminal
  // scrollback buffer (prompt, history, etc.) instantly.
  createEffect(() => {
    if (!terminal.visible()) {
      for (const [, rt] of runtimes) {
        detachRuntime(rt);
      }
    }
  });

  const startResize = (e: MouseEvent | TouchEvent) => {
    e.preventDefault();
    const clientY = 'touches' in e ? e.touches[0].clientY : e.clientY;
    const startY = clientY;
    const startH = terminal.height();
    const onMove = (ev: MouseEvent | TouchEvent) => {
      const cy = 'touches' in ev ? ev.touches[0].clientY : ev.clientY;
      const delta = startY - cy;
      terminal.setHeight(startH + delta);
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
      document.removeEventListener('touchmove', onMove);
      document.removeEventListener('touchend', onUp);
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
    document.addEventListener('touchmove', onMove, { passive: false });
    document.addEventListener('touchend', onUp);
  };

  return (
    <Show when={terminal.visible()}>
      {(() => {
        // On panel close, detach connections but keep xterm alive.
        // Containers are dynamically created and live outside SolidJS's DOM
        // tree, so they survive the <Show> teardown. We just need to
        // disconnect the WebSocket and mark the runtime as detached.
        onCleanup(() => {
          for (const [, rt] of runtimes) {
            detachRuntime(rt);
          }
        });
        return (
      <>
      <div class="terminal-panel" style={{ height: `${terminal.height()}px`, 'margin-bottom': `${keyboardInset()}px` }}>
        {/* Drag handle at top edge */}
        <div
          class="terminal-panel-drag-bar"
          onmousedown={startResize}
          ontouchstart={startResize}
          title="拖拽调整高度"
        />
        <div class="terminal-panel-content">
          {/* Session manager — always visible on the right */}
          <div class="terminal-manager">
            <div class="terminal-manager-header">
              <span>会话</span>
              <div class="terminal-manager-actions">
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
                <button
                  class="terminal-manager-close-btn"
                  title="关闭控制台"
                  onClick={() => terminal.close()}
                >
                  <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round">
                    <line x1="3" y1="3" x2="9" y2="9" />
                    <line x1="9" y1="3" x2="3" y2="9" />
                  </svg>
                </button>
              </div>
            </div>
            <div class="terminal-manager-list">
              <For each={terminal.sessions()}>
                {(sess) => (
                  <div
                    class={`terminal-manager-item ${sess.id === terminal.activeSessionId() ? 'active' : ''}`}
                    onClick={() => switchSession(sess.id)}
                    onTouchStart={(e) => onSessionTouchStart(e, sess.id)}
                    onTouchEnd={onSessionTouchEnd}
                    onTouchMove={onSessionTouchMove}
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
      {/* Mobile long-press context menu for session deletion */}
      <Show when={contextMenu()}>
        <div class="terminal-ctx-backdrop" onClick={closeContextMenu} onTouchEnd={closeContextMenu} />
        <div
          class="terminal-ctx-menu"
          style={{ left: `${contextMenu()!.x}px`, top: `${contextMenu()!.y}px` }}
        >
          <button class="terminal-ctx-menu-item terminal-ctx-menu-delete" onClick={deleteFromContextMenu}>
            <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round">
              <path d="M2 3h8M4 3V2h4v1M3 3v7.5a.5.5 0 00.5.5h5a.5.5 0 00.5-.5V3" />
            </svg>
            删除会话
          </button>
        </div>
      </Show>
      </>
        );
      })()}
      </Show>
  );
}
