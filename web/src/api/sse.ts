import { onCleanup } from 'solid-js';
import { getAPIPath } from '../lib/webroot';
import { withWorkspaceQuery } from '../lib/workspace';

export interface SSEEvent {
  /**
   * Global monotonically increasing sequence number assigned by the server
   * bus at publish time. Present on all business events; used to deduplicate
   * the mirrored SSE/WebSocket copies and drop stale out-of-order updates.
   * Absent on transport-local events (server.connected/heartbeat/...).
   */
  seq?: number;
  type: string;
  properties?: any;
}

export function createSSE(url: string, onEvent: (event: SSEEvent) => void) {
  const es = new EventSource(`${getAPIPath()}${withWorkspaceQuery(url)}`);

  es.onmessage = (e) => {
    try {
      const event = JSON.parse(e.data) as SSEEvent;
      onEvent(event);
    } catch (_err) {
      if (e.data && e.data.trim()) {
        console.warn('SSE: failed to parse event data:', e.data.slice(0, 200));
      }
    }
  };

  // Do NOT close or recreate on error — the browser reconnects automatically
  // using the retry interval sent by the server (200 ms). Closing here would
  // create a new EventSource and lose all registered handlers temporarily.
  es.onerror = () => {
    onEvent({ type: 'server.disconnected' });
    // browser will reconnect on its own
  };

  // Only close when the component tree is torn down (app exit / hot-reload).
  onCleanup(() => es.close());
}
