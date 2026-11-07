import { getAPIBaseURL } from './webroot';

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
  /** Whether the underlying WebSocket is still open. */
  isConnected: () => boolean;
  /** Whether the WebSocket handshake is still in progress. */
  isConnecting: () => boolean;
};

function wsURL(directory: string, id?: string | null, label?: string): string {
  const base = getAPIBaseURL();
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const host = window.location.host;
  const path = `${base}/api/terminal/ws`.replace(/\/+/g, '/');
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  if (id) params.set('id', id);
  if (label) params.set('label', label);
  const qs = params.toString();
  if (base.startsWith('http')) {
    const u = new URL(base);
    const wsProto = u.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${wsProto}//${u.host}${path}${qs ? `?${qs}` : ''}`;
  }
  return `${proto}//${host}${path}${qs ? `?${qs}` : ''}`;
}

export function connectTerminal(directory: string, id?: string | null, label?: string): TerminalConnection {
  const url = wsURL(directory, id, label);
  const ws = new WebSocket(url);
  ws.binaryType = 'arraybuffer';

  // A handshake that hangs (half-open network after sleep, black-holed SYN)
  // would otherwise stay CONNECTING forever and block the reconnect scheduler.
  // Closing it resolves the attempt into a close event so the backoff can retry.
  const CONNECT_TIMEOUT_MS = 15_000;
  const connectTimer = setTimeout(() => {
    if (ws.readyState === WebSocket.CONNECTING) ws.close();
  }, CONNECT_TIMEOUT_MS);

  const dataHandlers = new Set<(data: Uint8Array) => void>();
  const connectHandlers = new Set<(sessionId: string) => void>();
  const exitHandlers = new Set<(code: number) => void>();
  const errorHandlers = new Set<(message: string) => void>();
  const closeHandlers = new Set<() => void>();

  ws.addEventListener('message', (ev) => {
    if (typeof ev.data === 'string') {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === 'exit') {
          exitHandlers.forEach(h => h(msg.code ?? 0));
        } else if (msg.type === 'error') {
          errorHandlers.forEach(h => h(msg.message || 'terminal error'));
        } else if (msg.type === 'connected') {
          connectHandlers.forEach(h => h(msg.sessionId));
        }
        // Other message types are silently consumed.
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
    clearTimeout(connectTimer);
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
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
        ws.close();
      }
    },
    sendJSON(msg: object) {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify(msg));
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
    isConnected() {
      return ws.readyState === WebSocket.OPEN;
    },
    isConnecting() {
      return ws.readyState === WebSocket.CONNECTING;
    },
  };
}
