import { createEffect, onCleanup, Show, createSignal } from 'solid-js';
import { useTerminal, useTerminalDirectory } from '../context/terminal';
import { connectTerminal, type TerminalConnection } from '../lib/terminal-ws';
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

  // Track the active connection so we can force-close on page unload,
  // ensuring the backend PTY session is cleaned up immediately.
  let activeConn: ReturnType<typeof connectTerminal> | null = null;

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

    function attemptReconnect() {
      if (disposed || reconnectAttempts >= MAX_RECONNECT_ATTEMPTS) {
        if (!disposed) setStatus('连接断开，请按 Ctrl+` 重新打开终端');
        return;
      }
      reconnectAttempts++;
      const delay = Math.min(
        RECONNECT_MAX_DELAY_MS,
        RECONNECT_BASE_DELAY_MS * Math.pow(2, reconnectAttempts - 1),
      );
      if (!disposed) setStatus(`连接断开，${Math.round(delay / 1000)}秒后重连 (${reconnectAttempts}/${MAX_RECONNECT_ATTEMPTS})…`);
      reconnectTimer = setTimeout(() => {
        if (disposed) return;
        connectSession(dir);
      }, delay);
    }

    function connectSession(terminalDir: string) {
	      if (disposed || !containerRef) return;

	      const termInstance = (containerRef as any).__xterm as XtermTerminal | undefined;
	      if (!termInstance) {
	        // First connection — load xterm and create terminal.
	        void initTerminal(terminalDir);
	        return;
	      }

	      // Reconnect with existing xterm instance, passing stored session ID.
	      if (!disposed) setStatus('重新连接中…');
	      const conn = connectTerminal(terminalDir, terminal.sessionId());
	      activeConn = conn;

	      const offData = conn.onData((data) => {
	        termInstance.write(data);
	        reconnectAttempts = 0;
	        setStatus('');
	        terminal.setConnected(true);
	        if (conn.sessionId()) terminal.setSessionId(conn.sessionId());
	      });
	      const offExit = conn.onExit((code) => {
	        termInstance.writeln(`\r\n\x1b[90m[进程已退出，代码 ${code}]\x1b[0m`);
	        setStatus('');
	        terminal.setConnected(false);
	      });
	      const offError = conn.onError((msg) => {
	        termInstance.writeln(`\r\n\x1b[31m[${msg}]\x1b[0m`);
	        setStatus(msg);
	      });
	      const offClose = conn.onClose(() => {
	        terminal.setConnected(false);
	        offData();
	        offExit();
	        offError();
	        offClose();
	        attemptReconnect();
	      });

	      // Start heartbeat to keep session alive.
	      conn.startHeartbeat();

	      // Wire terminal input to new connection, with history intercept.
	      const historyCtx = setupHistorySupport(termInstance, conn);
	      termInstance.onData((data: string) => {
	        // Forward normal input to the PTY.
	        conn.sendInput(data);
	        // Track input for command boundary detection.
	        historyCtx.onInput(data);
	      });

	      // Update cleanup to close only the latest connection.
		      const prevCleanup = cleanup;
		      cleanup = () => {
		        if (activeConn === conn) activeConn = null;
		        conn.stopHeartbeat();
		        historyCtx.dispose();
		        offData();
		        offExit();
		        offError();
		        offClose();
		        conn.close();
		        prevCleanup?.();
		      };
		    }

    async function initTerminal(terminalDir: string) {
	      if (!containerRef) return;
	      const { Terminal, FitAddon } = await loadXterm();
	      if (disposed || !containerRef) return;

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

	      const conn = connectTerminal(terminalDir);
	      activeConn = conn;
	      setStatus('连接中…');

	      const fitAndResize = () => {
	        if (disposed || !containerRef) return;
	        try {
	          fitAddon.fit();
	          const dims = fitAddon.proposeDimensions();
	          if (dims) conn.resize(dims.cols, dims.rows);
	        } catch { /* ignore */ }
	      };

	      	      const offData = conn.onData((data) => {
	        term.write(data);
	        reconnectAttempts = 0;
	        setStatus('');
	        terminal.setConnected(true);
	        if (conn.sessionId()) terminal.setSessionId(conn.sessionId());
	      });
	      const offExit = conn.onExit((code) => {
	        term.writeln(`\r\n\x1b[90m[进程已退出，代码 ${code}]\x1b[0m`);
	        setStatus('');
	        terminal.setConnected(false);
	      });
	      const offError = conn.onError((msg) => {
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
	        attemptReconnect();
	      });

	      // Start heartbeat to keep session alive.
	      conn.startHeartbeat();

	      // Wire terminal input to new connection, with history intercept.
	      const historyCtx = setupHistorySupport(term, conn);
	      term.onData((data: string) => {
	        conn.sendInput(data);
	        historyCtx.onInput(data);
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
	        terminal.setSessionId(null);
	        conn.stopHeartbeat();
	        historyCtx.dispose();
	        offData();
	        offExit();
	        offError();
	        offClose();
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
        {/* 顶部拖拽条：整个顶部边缘都可拖拽 */}
        <div
          class="terminal-panel-drag-bar"
          onmousedown={startResize}
          title="拖拽调整高度"
        />
        <div ref={containerRef} class="terminal-panel-body" />
      </div>
    </Show>
  );
}

/**
 * Sets up up/down-arrow history navigation for the terminal.
 * Intercepts ArrowUp/ArrowDown, sends history requests to the server,
 * and replaces the current input line with the history entry.
 *
 * Also maintains a local input buffer to detect command boundaries
 * (Enter key press → line submitted).
 */
function setupHistorySupport(
  term: XtermTerminal,
  conn: TerminalConnection,
) {
  // Local input buffer for detecting command submission (for history tracking).
  let inputBuffer = '';

  // Intercept key events for ArrowUp/ArrowDown.
  term.attachCustomKeyEventHandler((e: KeyboardEvent) => {
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      e.preventDefault();
      if (e.key === 'ArrowUp') {
        void navigateHistory('prev');
      } else {
        void navigateHistory('next');
      }
      return false; // prevent default xterm handling
    }
    return true;
  });

  async function navigateHistory(direction: 'prev' | 'next') {
    const entry = await conn.requestHistory(direction);
    // ArrowDown at the bottom → clear the input line back to empty.
    if (direction === 'next' && !entry.entry) {
      // Clear current shell input line (Ctrl-U) so no stale text remains.
      conn.sendInput('\x15');
      inputBuffer = '';
      return;
    }
    if (entry.entry === '') {
      // No entry available (e.g. Empty history on ArrowUp).
      return;
    }
    // Replace the shell input line: Ctrl-U clears readline's current buffer,
    // then we feed the recalled command text (readline echoes it to xterm).
    conn.sendInput('\x15');
    conn.sendInput(entry.entry);
    // Remember what readline now holds so Enter-submission is tracked correctly.
    inputBuffer = entry.entry;
  }

  function onInput(data: string) {
    if (data === '\r' || data === '\n') {
      // Enter pressed — a command (or recalled history line) is submitted.
      inputBuffer = '';
    } else if (data === '\x03') {
      // Ctrl+C: reset tracked input.
      inputBuffer = '';
    } else if (data === '\x15') {
      // Ctrl-U: line cleared.
      inputBuffer = '';
    } else if (data === '\x7f' || data === '\b') {
      // Backspace.
      inputBuffer = inputBuffer.slice(0, -1);
    } else if (data.length === 1 && data.charCodeAt(0) >= 0x20) {
      // Printable character appended to tracked input.
      inputBuffer += data;
    }
    // Other control sequences (including the recalled-history <ctrl-u> +
    // text) are handled via inputBuffer reassignment in navigateHistory.
  }

  // Cleanup function — detach not available; handler dies with term.dispose().
  const dispose = () => {
    // No-op; attachCustomKeyEventHandler is bound to the terminal instance
    // and is released when term.dispose() is called during full cleanup.
  };

  return { onInput, dispose };
}
