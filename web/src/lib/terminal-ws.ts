import { getAPIBaseURL } from './webroot';

export type TerminalConnection = {
  sendInput: (data: string) => void;
  resize: (cols: number, rows: number) => void;
  close: () => void;
  onData: (handler: (data: Uint8Array) => void) => () => void;
  onExit: (handler: (code: number) => void) => () => void;
  onError: (handler: (message: string) => void) => () => void;
  onClose: (handler: () => void) => () => void;
  /** Send a JSON message to the server. */
  sendJSON: (msg: object) => void;
  /** Request history entry by direction ('prev' or 'next').
   *  Returns a promise that resolves with the history response. */
  requestHistory: (direction: 'prev' | 'next') => Promise<HistoryEntry>;
  /** Start sending periodic heartbeats to keep the session alive. */
  startHeartbeat: () => void;
  /** Stop the heartbeat timer. */
  stopHeartbeat: () => void;
  /** The server-assigned session ID for this connection. */
  sessionId: () => string | null;
};

export type HistoryEntry = {
  entry: string;
  hasPrev: boolean;
  hasNext: boolean;
};

function wsURL(directory: string, sessionId?: string | null): string {
  const base = getAPIBaseURL();
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const host = window.location.host;
  const path = `${base}/api/terminal/ws`.replace(/\/+/g, '/');
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  if (sessionId) params.set('session_id', sessionId);
  const qs = params.toString();
  if (base.startsWith('http')) {
    const u = new URL(base);
    const wsProto = u.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${wsProto}//${u.host}${path}${qs ? `?${qs}` : ''}`;
  }
  return `${proto}//${host}${path}${qs ? `?${qs}` : ''}`;
}

export function connectTerminal(directory: string, sessionId?: string | null): TerminalConnection {
  const url = wsURL(directory, sessionId);
  const ws = new WebSocket(url);
  ws.binaryType = 'arraybuffer';

  const dataHandlers = new Set<(data: Uint8Array) => void>();
  const exitHandlers = new Set<(code: number) => void>();
  const errorHandlers = new Set<(message: string) => void>();
  const closeHandlers = new Set<() => void>();

  // Pending history requests (resolve/reject map).
  let historyResolver: ((entry: HistoryEntry) => void) | null = null;
  let heartbeatTimer: ReturnType<typeof setInterval> | null = null;
  // Track the server-assigned session ID for reconnection.
  let serverSessionId: string | null = sessionId ?? null;

  ws.addEventListener('message', (ev) => {
    if (typeof ev.data === 'string') {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === 'exit') {
          exitHandlers.forEach(h => h(msg.code ?? 0));
        } else if (msg.type === 'error') {
          errorHandlers.forEach(h => h(msg.message || 'terminal error'));
        } else if (msg.type === 'connected') {
          if (msg.sessionId) serverSessionId = msg.sessionId;
        } else if (msg.type === 'history_res' && historyResolver) {
          const r = historyResolver;
          historyResolver = null;
          r({ entry: msg.entry || '', hasPrev: !!msg.hasPrev, hasNext: !!msg.hasNext });
        }
        // 'pong' is silently consumed (no-op).
      } catch {
        // ignore non-json text
      }
      return;
    }
    if (ev.data instanceof ArrayBuffer) {
      dataHandlers.forEach(h => h(new Uint8Array(ev.data)));
    }
  });

  ws.addEventListener('error', () => {
    errorHandlers.forEach(h => h('WebSocket 连接失败'));
  });

  ws.addEventListener('close', () => {
    if (heartbeatTimer) {
      clearInterval(heartbeatTimer);
      heartbeatTimer = null;
    }
    closeHandlers.forEach(h => h());
  });

  return {
    sendInput(data: string) {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(new TextEncoder().encode(data));
      }
    },
    resize(cols: number, rows: number) {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols, rows }));
      }
    },
    close() {
      if (heartbeatTimer) {
        clearInterval(heartbeatTimer);
        heartbeatTimer = null;
      }
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
        ws.close();
      }
    },
    sendJSON(msg: object) {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify(msg));
      }
    },
    requestHistory(direction: 'prev' | 'next'): Promise<HistoryEntry> {
      return new Promise((resolve) => {
        historyResolver = resolve;
        this.sendJSON({ type: 'history', direction });
        // Timeout after 5s to avoid hanging.
        setTimeout(() => {
          if (historyResolver) {
            historyResolver = null;
            resolve({ entry: '', hasPrev: false, hasNext: false });
          }
        }, 5000);
      });
    },
    startHeartbeat() {
      if (heartbeatTimer) return;
      // Send a ping every 30s to keep the session alive.
      heartbeatTimer = setInterval(() => {
        this.sendJSON({ type: 'ping' });
      }, 30000);
    },
    stopHeartbeat() {
      if (heartbeatTimer) {
        clearInterval(heartbeatTimer);
        heartbeatTimer = null;
      }
    },
    onData(handler) {
      dataHandlers.add(handler);
      return () => dataHandlers.delete(handler);
    },
    onExit(handler) {
      exitHandlers.add(handler);
      return () => exitHandlers.delete(handler);
    },
    onError(handler) {
      errorHandlers.add(handler);
      return () => errorHandlers.delete(handler);
    },
    onClose(handler) {
      closeHandlers.add(handler);
      return () => closeHandlers.delete(handler);
    },
    sessionId() {
      return serverSessionId;
    },
  };
}
