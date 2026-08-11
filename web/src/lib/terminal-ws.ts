import { getAPIBaseURL } from './webroot';

export type TerminalConnection = {
  sendInput: (data: string) => void;
  resize: (cols: number, rows: number) => void;
  close: () => void;
  onData: (handler: (data: Uint8Array) => void) => () => void;
  onExit: (handler: (code: number) => void) => () => void;
  onError: (handler: (message: string) => void) => () => void;
  onClose: (handler: () => void) => () => void;
};

function wsURL(directory: string): string {
  const base = getAPIBaseURL();
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const host = window.location.host;
  const path = `${base}/api/terminal/ws`.replace(/\/+/g, '/');
  const params = new URLSearchParams();
  if (directory) params.set('directory', directory);
  const qs = params.toString();
  if (base.startsWith('http')) {
    const u = new URL(base);
    const wsProto = u.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${wsProto}//${u.host}${path}${qs ? `?${qs}` : ''}`;
  }
  return `${proto}//${host}${path}${qs ? `?${qs}` : ''}`;
}

export function connectTerminal(directory: string): TerminalConnection {
  const url = wsURL(directory);
  const ws = new WebSocket(url);
  ws.binaryType = 'arraybuffer';

  const dataHandlers = new Set<(data: Uint8Array) => void>();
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
        }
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
  };
}
