import { createEffect, onCleanup, Show, createSignal } from 'solid-js';
import { useTerminal, useTerminalDirectory } from '../context/terminal';
import { connectTerminal } from '../lib/terminal-ws';
import { loadScript, loadStylesheet, vendorUrl } from '../lib/vendor';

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

/** esbuild IIFE may expose `{ default: Ctor }` instead of the constructor itself. */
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

const MAX_RECONNECT_ATTEMPTS = 5;
const RECONNECT_BASE_DELAY_MS = 1000;
const RECONNECT_MAX_DELAY_MS = 10000;

export default function TerminalPanel() {
  const terminal = useTerminal();
  const directory = useTerminalDirectory();
  let containerRef: HTMLDivElement | undefined;
  const [status, setStatus] = createSignal('');
  const [showManager, setShowManager] = createSignal(false);

  // Track the active connection so we can force-close on page unload,
  // ensuring the backend PTY session is cleaned up immediately.
  let activeConn: ReturnType<typeof connectTerminal> | null = null;

  // connectionId is incremented every time a new connection is created.
  // All callbacks check this to know if they are still relevant,
  // preventing stale handlers from firing after cleanup/toggle.
  let connectionId = 0;

  // Close terminal connection on page unload so the backend can clean up
  // the PTY session right away, instead of waiting for the browser to
  // implicitly sever the WebSocket.
  const onBeforeUnload = () => {
    if (activeConn) {
      activeConn.close();
      activeConn = null;
    }
  };
  const onPageHide = () => {
    if (activeConn) {
      activeConn.close();
      activeConn = null;
    }
  };
  window.addEventListener('beforeunload', onBeforeUnload);
  window.addEventListener('pagehide', onPageHide);
  onCleanup(() => {
    window.removeEventListener('beforeunload', onBeforeUnload);
    window.removeEventListener('pagehide', onPageHide);
  });

  createEffect(() => {
    if (!terminal.visible()) return;
    const _key = terminal.sessionKey();
    const dir = directory();
    let disposed = false;
    let cleanup: (() => void) | null = null;
    let reconnectAttempts = 0;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

    // Increment connectionId so any stale callbacks from previous
    // effect cycles are ignored.
    const thisConnId = ++connectionId;

    function attemptReconnect() {
      // Only reconnect if this effect is still active (not disposed)
      // and this is still the current connection generation.
      if (disposed || thisConnId !== connectionId) {
        return;
      }
      if (reconnectAttempts >= MAX_RECONNECT_ATTEMPTS) {
        setStatus('连接断开，请按 Ctrl+` 重新打开终端');
        return;
      }
      reconnectAttempts++;
      const delay = Math.min(
        RECONNECT_MAX_DELAY_MS,
        RECONNECT_BASE_DELAY_MS * Math.pow(2, reconnectAttempts - 1),
      );
      setStatus(`连接断开，${Math.round(delay / 1000)}秒后重连 (${reconnectAttempts}/${MAX_RECONNECT_ATTEMPTS})…`);
      reconnectTimer = setTimeout(() => {
        if (disposed || thisConnId !== connectionId) return;
        connectSession(dir);
      }, delay);
    }

    function connectSession(terminalDir: string) {
      if (disposed || thisConnId !== connectionId || !containerRef) return;

      const termInstance = (containerRef as any).__xterm as XtermTerminal | undefined;
      if (!termInstance) {
        // First connection — load xterm and create terminal.
        void initTerminal(terminalDir);
        return;
      }

      // Reconnect with existing xterm instance, passing stored session ID.
      setStatus('重新连接中…');
      const conn = connectTerminal(terminalDir, terminal.sessionId());
      activeConn = conn;

      const offData = conn.onData((data) => {
        // Guard: ignore if this connection is no longer the active one.
        if (thisConnId !== connectionId) return;
        termInstance.write(data);
        reconnectAttempts = 0;
        setStatus('');
        terminal.setConnected(true);
        if (conn.sessionId()) terminal.setSessionId(conn.sessionId());
      });
      const offExit = conn.onExit((code) => {
        if (thisConnId !== connectionId) return;
        termInstance.writeln(`\r\n\x1b[90m[进程已退出，代码 ${code}]\x1b[0m`);
        setStatus('');
        terminal.setConnected(false);
        terminal.setSessionId(null);
      });
      const offError = conn.onError((msg) => {
        if (thisConnId !== connectionId) return;
        termInstance.writeln(`\r\n\x1b[31m[${msg}]\x1b[0m`);
        setStatus(msg);
      });
      const offClose = conn.onClose(() => {
        terminal.setConnected(false);
        offData();
        offExit();
        offError();
        offClose();
        // Only attempt reconnect if this is still the active connection
        // (i.e., user did NOT manually close the panel).
        if (thisConnId === connectionId && !disposed) {
          attemptReconnect();
        }
      });

      // Start heartbeat to keep session alive.
      conn.startHeartbeat();

      // Wire terminal input to new connection.
      const offInput = termInstance.onData((data: string) => {
        conn.sendInput(data);
      });

      // Update cleanup to close only the latest connection.
      const prevCleanup = cleanup;
      cleanup = () => {
        if (activeConn === conn) activeConn = null;
        conn.stopHeartbeat();
        offData();
        offExit();
        offError();
        offClose();
        offInput.dispose();
        conn.close();
        prevCleanup?.();
      };
    }

    async function initTerminal(terminalDir: string) {
      if (!containerRef || disposed || thisConnId !== connectionId) return;
      const { Terminal, FitAddon } = await loadXterm();
      if (disposed || !containerRef || thisConnId !== connectionId) return;

      containerRef.innerHTML = '';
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
      term.open(containerRef);
      // Store xterm instance on the DOM element for reconnection.
      (containerRef as any).__xterm = term;

      const conn = connectTerminal(terminalDir, terminal.sessionId());
      activeConn = conn;
      setStatus(terminal.sessionId() ? '重新连接中…' : '连接中…');

      const fitAndResize = () => {
        if (disposed || thisConnId !== connectionId || !containerRef) return;
        try {
          fitAddon.fit();
          const dims = fitAddon.proposeDimensions();
          if (dims) conn.resize(dims.cols, dims.rows);
        } catch { /* ignore */ }
      };

      const offData = conn.onData((data) => {
        if (thisConnId !== connectionId) return;
        term.write(data);
        reconnectAttempts = 0;
        setStatus('');
        terminal.setConnected(true);
        if (conn.sessionId()) terminal.setSessionId(conn.sessionId());
      });
      const offExit = conn.onExit((code) => {
        if (thisConnId !== connectionId) return;
        term.writeln(`\r\n\x1b[90m[进程已退出，代码 ${code}]\x1b[0m`);
        setStatus('');
        terminal.setConnected(false);
        // Process exited — clear sessionId so next open creates a new session.
        terminal.setSessionId(null);
      });
      const offError = conn.onError((msg) => {
        if (thisConnId !== connectionId) return;
        term.writeln(`\r\n\x1b[31m[${msg}]\x1b[0m`);
        setStatus(msg);
      });
      const offClose = conn.onClose(() => {
        terminal.setConnected(false);
        offData();
        offExit();
        offError();
        offClose();
        resizeObserver.disconnect();
        if (thisConnId === connectionId && !disposed) {
          attemptReconnect();
        }
      });

      // Start heartbeat to keep session alive.
      conn.startHeartbeat();

      // Wire terminal input to new connection.
      const offInput = term.onData((data: string) => {
        conn.sendInput(data);
      });

      const resizeObserver = new ResizeObserver(() => fitAndResize());
      resizeObserver.observe(containerRef);
      requestAnimationFrame(() => {
        fitAndResize();
        setTimeout(fitAndResize, 100);
      });

      cleanup = () => {
        if (activeConn === conn) activeConn = null;
        terminal.setConnected(false);
        // Do NOT clear sessionId here — keep it so the user can reopen
        // the panel and reconnect to the same session within the grace period.
        conn.stopHeartbeat();
        offData();
        offExit();
        offError();
        offClose();
        offInput.dispose();
        resizeObserver.disconnect();
        conn.close();
        term.dispose();
        if ((containerRef as any)?.__xterm) {
          delete (containerRef as any).__xterm;
        }
      };
    }

    // Start initial connection.
    connectSession(dir);

    onCleanup(() => {
      disposed = true;
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      cleanup?.();
      cleanup = null;
    });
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
      <div class="terminal-panel" style={{ height: `${terminal.height()}px` }}>
        {/* Header: drag handle + manager toggle + close */}
        <div class="terminal-panel-header">
          <div
            class="terminal-panel-drag-bar"
            onmousedown={startResize}
            title="拖拽调整高度"
          />
          <button
            class="terminal-panel-manager-btn"
            title="连接管理"
            onClick={() => setShowManager(v => !v)}
          >
            <svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">
              <rect x="1" y="1" width="5" height="5" rx="1" />
              <rect x="8" y="1" width="5" height="5" rx="1" />
              <rect x="1" y="8" width="5" height="5" rx="1" />
              <rect x="8" y="8" width="5" height="5" rx="1" />
            </svg>
          </button>
          <button
            class="terminal-panel-close-btn"
            title="关闭终端 (Ctrl+`)"
            onClick={() => terminal.close()}
          >
            <svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round">
              <line x1="3" y1="3" x2="11" y2="11" />
              <line x1="11" y1="3" x2="3" y2="11" />
            </svg>
          </button>
        </div>
        <div class="terminal-panel-content">
          {/* Connection manager panel (right side, like VSCode) */}
          <Show when={showManager()}>
            <div class="terminal-manager">
              <div class="terminal-manager-header">连接管理</div>
              <div class="terminal-manager-list">
                <div class="terminal-manager-item">
                  <span
                    class={`terminal-manager-dot ${terminal.connected() ? 'connected' : 'disconnected'}`}
                  />
                  <span class="terminal-manager-label">
                    {terminal.sessionId()
                      ? `会话 ${terminal.sessionId()!.slice(0, 8)}…`
                      : '无活动会话'}
                  </span>
                  <span class="terminal-manager-status">
                    {terminal.connected() ? '已连接' : '未连接'}
                  </span>
                </div>
              </div>
              <div class="terminal-manager-actions">
                <button
                  class="terminal-manager-action-btn"
                  onClick={() => {
                    terminal.setSessionId(null);
                    terminal.close();
                  }}
                  title="断开并关闭"
                >
                  断开连接
                </button>
                <button
                  class="terminal-manager-action-btn primary"
                  onClick={() => {
                    // Force reconnect by clearing session ID and reopening
                    terminal.setSessionId(null);
                    terminal.close();
                    setTimeout(() => terminal.open(), 100);
                  }}
                  title="新建连接"
                >
                  新建会话
                </button>
              </div>
            </div>
          </Show>
          <div ref={containerRef} class="terminal-panel-body" />
        </div>
      </div>
    </Show>
  );
}
