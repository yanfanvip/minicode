import { getAPIBaseURL } from './webroot';

/** Client-side heartbeat interval (ms). Must match server heartbeatInterval. */
const HEARTBEAT_INTERVAL_MS = 30_000;

/** Server-side terminal session info (from GET /api/terminal/sessions). */
export interface ServerTerminalSession {
  id: string;
  label: string;
  connected: boolean;
  cwd: string;
  createdAt: number;
}

/** Fetch the server-side terminal session list. */
export async function fetchTerminalSessions(): Promise<ServerTerminalSession[]> {
  const base = getAPIBaseURL();
  const url = `${base}/api/terminal/sessions`.replace(/\/+/g, '/');
  const res = await fetch(url);
  if (!res.ok) return [];
  return res.json();
}

/** Create a new terminal session entry on the server. */
export async function createTerminalSession(id: string, label: string, directory: string): Promise<ServerTerminalSession | null> {
  const base = getAPIBaseURL();
  const url = `${base}/api/terminal/sessions`.replace(/\/+/g, '/');
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id, label, directory }),
  });
  if (!res.ok) return null;
  return res.json();
}

/** Delete a terminal session on the server. */
export async function deleteTerminalSession(id: string): Promise<void> {
  const base = getAPIBaseURL();
  const url = `${base}/api/terminal/sessions/${encodeURIComponent(id)}`.replace(/\/+/g, '/');
  await fetch(url, { method: 'DELETE' });
}

export type TerminalConnection = {
  sendInput: (data: string) => void;
  resize: (cols: number, rows: number) => void;
  close: () => void;
  onData: (handler: (data: Uint8Array) => void) => () => void;
  /** Fired once when the server acknowledges the connection (connected message). */
  onConnect: (handler: (sessionId: string) => void) => () => void;
  onExit: (handler: (code: number) => void) => () => void;
  onError: (handler: (message: string) => void) => () => void;
  onClose: (handler: () => void) => () => void;
  /** Send a JSON message to the server. */
  sendJSON: (msg: object) => void;
  /** Start sending periodic heartbeats to keep the session alive. */
  startHeartbeat: () => void;
  /** Stop the heartbeat timer. */
  stopHeartbeat: () => void;
  /** The server-assigned session ID for this connection. */
  sessionId: () => string | null;
  /** Whether the underlying WebSocket is still open. */
  isConnected: () => boolean;
};

function wsURL(directory: string, sessionId?: string | null, label?: string): string {
  const base = getAPIBaseURL();
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const host = window.location.host;
  const path = `${base}/api/terminal/ws`.replace(/\/+/g, '/');
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  if (sessionId) params.set('session_id', sessionId);
  if (label) params.set('label', label);
  const qs = params.toString();
  if (base.startsWith('http')) {
    const u = new URL(base);
    const wsProto = u.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${wsProto}//${u.host}${path}${qs ? `?${qs}` : ''}`;
  }
  return `${proto}//${host}${path}${qs ? `?${qs}` : ''}`;
}

export function connectTerminal(directory: string, sessionId?: string | null, label?: string): TerminalConnection {
  const url = wsURL(directory, sessionId, label);
  const ws = new WebSocket(url);
  ws.binaryType = 'arraybuffer';

  const dataHandlers = new Set<(data: Uint8Array) => void>();
  const connectHandlers = new Set<(sessionId: string) => void>();
  const exitHandlers = new Set<(code: number) => void>();
  const errorHandlers = new Set<(message: string) => void>();
  const closeHandlers = new Set<() => void>();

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
          connectHandlers.forEach(h => h(msg.sessionId));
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
    startHeartbeat() {
      if (heartbeatTimer) return;
      // Send a ping every 30s to keep the session alive.
      heartbeatTimer = setInterval(() => {
        this.sendJSON({ type: 'ping' });
      }, HEARTBEAT_INTERVAL_MS);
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
    onConnect(handler: (sessionId: string) => void) {
      connectHandlers.add(handler);
      return () => connectHandlers.delete(handler);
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
    isConnected() {
      return ws.readyState === WebSocket.OPEN;
    },
  };
}
