import { createContext, useContext, createSignal, onMount, onCleanup, type ParentComponent } from 'solid-js';
import { useServer } from './server';

const HEIGHT_KEY = 'minicode-terminal-height';
const SESSION_ID_KEY = 'minicode-terminal-session-id';
const DEFAULT_HEIGHT = 280;
const MIN_HEIGHT = 120;
const MAX_HEIGHT_RATIO = 0.7;

interface TerminalContextValue {
  visible: () => boolean;
  height: () => number;
  open: () => void;
  close: () => void;
  toggle: () => void;
  setHeight: (h: number) => void;
  /** Incremented each time the panel opens so xterm reconnects. */
  sessionKey: () => number;
  /** Whether a WebSocket is actively connected to the terminal backend. */
  connected: () => boolean;
  /** Set the connected state (called from terminal-panel). */
  setConnected: (v: boolean) => void;
  /** The current session ID for reconnection. */
  sessionId: () => string | null;
  /** Set the session ID (called from terminal-panel after connect). */
  setSessionId: (id: string | null) => void;
}

const TerminalContext = createContext<TerminalContextValue>();

function loadHeight(): number {
  try {
    const v = parseInt(localStorage.getItem(HEIGHT_KEY) || '', 10);
    if (v >= MIN_HEIGHT) return v;
  } catch { /* ignore */ }
  return DEFAULT_HEIGHT;
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!target || !(target instanceof HTMLElement)) return false;
  if (target.closest('.terminal-panel')) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  return target.isContentEditable;
}

export const TerminalProvider: ParentComponent = (props) => {
  const [visible, setVisible] = createSignal(false);
  const [height, setHeightState] = createSignal(loadHeight());
  const [sessionKey, setSessionKey] = createSignal(0);
  const [connected, setConnected] = createSignal(false);

  // Persist session ID across panel close/reopen AND page refresh.
  const [sessionId, _setSessionId] = createSignal<string | null>(() => {
    try {
      return localStorage.getItem(SESSION_ID_KEY);
    } catch { return null; }
  });
  const setSessionId = (id: string | null) => {
    _setSessionId(id);
    try {
      if (id) localStorage.setItem(SESSION_ID_KEY, id);
      else localStorage.removeItem(SESSION_ID_KEY);
    } catch { /* ignore */ }
  };

  const open = () => {
    setSessionKey(k => k + 1);
    setVisible(true);
  };
  const close = () => setVisible(false);
  const toggle = () => {
    if (visible()) close();
    else open();
  };

  const setHeight = (h: number) => {
    const maxH = Math.floor(window.innerHeight * MAX_HEIGHT_RATIO);
    const clamped = Math.max(MIN_HEIGHT, Math.min(h, maxH));
    setHeightState(clamped);
    try {
      localStorage.setItem(HEIGHT_KEY, String(clamped));
    } catch { /* ignore */ }
  };

  onMount(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.code !== 'Backquote') return;
      if (isEditableTarget(e.target)) return;
      e.preventDefault();
      toggle();
    };
    document.addEventListener('keydown', onKeyDown);
    onCleanup(() => document.removeEventListener('keydown', onKeyDown));
  });

  const value: TerminalContextValue = {
    visible,
    height,
    open,
    close,
    toggle,
    setHeight,
    sessionKey,
    connected,
    setConnected,
    sessionId,
    setSessionId,
  };

  return (
    <TerminalContext.Provider value={value}>
      {props.children}
    </TerminalContext.Provider>
  );
};

export function useTerminal() {
  const ctx = useContext(TerminalContext);
  if (!ctx) throw new Error('useTerminal must be used within TerminalProvider');
  return ctx;
}

/** Hook for components that need workspace directory when connecting. */
export function useTerminalDirectory() {
  const server = useServer();
  return () => server.directory();
}
