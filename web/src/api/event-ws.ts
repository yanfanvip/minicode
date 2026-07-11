import { onCleanup } from 'solid-js';
import { getAPIBaseURL } from '../lib/webroot';
import { withWorkspaceQuery } from '../lib/workspace';
import type { SSEEvent } from './sse';

function eventWsURL(): string {
  const base = getAPIBaseURL();
  const path = withWorkspaceQuery('/api/event/ws');
  if (base.startsWith('http')) {
    const u = new URL(base);
    const wsProto = u.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${wsProto}//${u.host}${path.startsWith('/') ? path : `/${path}`}`;
  }
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const fullPath = `${base}${path}`.replace(/\/{2,}/g, '/');
  return `${proto}//${window.location.host}${fullPath.startsWith('/') ? fullPath : `/${fullPath}`}`;
}

/** Connect to the event WebSocket with automatic reconnect. */
export function createEventWS(onEvent: (event: SSEEvent) => void) {
  let ws: WebSocket | null = null;
  let closed = false;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;
  let attempt = 0;

  const clearRetry = () => {
    if (retryTimer) {
      clearTimeout(retryTimer);
      retryTimer = null;
    }
 };

  const connect = () => {
    if (closed) return;
    clearRetry();
    try {
      ws = new WebSocket(eventWsURL());
    } catch {
      scheduleReconnect();
      return;
    }

    ws.onopen = () => {
      attempt = 0;
    };

    ws.onmessage = (ev) => {
      if (typeof ev.data !== 'string') return;
      try {
        const event = JSON.parse(ev.data) as SSEEvent;
        onEvent(event);
      } catch {
        // ignore malformed frames
      }
    };

    ws.onerror = () => {
      // onclose will schedule reconnect
    };

    ws.onclose = () => {
      ws = null;
      if (!closed) {
        onEvent({ type: 'server.ws.disconnected' });
        scheduleReconnect();
      }
    };
  };

  const scheduleReconnect = () => {
    if (closed) return;
    clearRetry();
    const delay = Math.min(8000, 400 * Math.pow(1.6, attempt++));
    retryTimer = setTimeout(connect, delay);
  };

  connect();

  onCleanup(() => {
    closed = true;
    clearRetry();
    if (ws) {
      try {
        ws.close();
      } catch {
        /* ignore */
      }
      ws = null;
    }
  });
}
