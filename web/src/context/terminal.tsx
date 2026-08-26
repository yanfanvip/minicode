import { createContext, useContext, createSignal, onMount, onCleanup, type ParentComponent } from 'solid-js';
import { useServer } from './server';

const HEIGHT_KEY = 'minicode-terminal-height';
const DEFAULT_HEIGHT = 280;
const MIN_HEIGHT = 120;
const MAX_HEIGHT_RATIO = 0.7;

export interface TerminalSession {
  /** Unique session identifier. */
  id: string;
  /** Server-assigned session ID (for reconnection). */
  serverSessionId: string | null;
  /** Whether the WebSocket is actively connected. */
  connected: boolean;
  /** Human-readable label. */
  label: string;
  /** Working directory for this session. */
  directory: string;
  /** Creation timestamp (ms since epoch) from the server. */
  createdAt: number;
}

interface TerminalContextValue {
  /** Whether the terminal panel is visible. */
  visible: () => boolean;
  /** Panel height in pixels. */
  height: () => number;
  /** Open the terminal panel. */
  open: () => void;
  /** Close the terminal panel. */
  close: () => void;
  /** Toggle the terminal panel. */
  toggle: () => void;
  /** Set the panel height. */
  setHeight: (h: number) => void;

  /** All tracked sessions. */
  sessions: () => TerminalSession[];
  /** Set the session list. */
  setSessions: (updater: (prev: TerminalSession[]) => TerminalSession[]) => void;
  /** ID of the currently active (displayed) session. */
  activeSessionId: () => string | null;
  /** Set the active session ID. */
  setActiveSessionId: (id: string | null) => void;
  /** Incremented to trigger re-render / reconnect of the active terminal. */
  sessionKey: () => number;
  /** Bump the session key. */
  bumpSessionKey: () => void;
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

let sessionCounter = 0;

export const TerminalProvider: ParentComponent = (props) => {
  const [visible, setVisible] = createSignal(false);
  const [height, setHeightState] = createSignal(loadHeight());
  const [sessions, setSessions] = createSignal<TerminalSession[]>([]);
  const [activeSessionId, setActiveSessionId] = createSignal<string | null>(null);
  const [sessionKey, setSessionKey] = createSignal(0);

  const open = () => setVisible(true);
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

  const bumpSessionKey = () => setSessionKey(k => k + 1);

  /** Create a new session entry and set it active. */
  const createSession = (directory: string) => {
    const id = `session-${++sessionCounter}-${Date.now()}`;
    const label = `终端 ${sessionCounter}`;
    setSessions(prev => [...prev, { id, serverSessionId: null, connected: false, label, directory, createdAt: Date.now() }]);
    setActiveSessionId(id);
    bumpSessionKey();
    return id;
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
    sessions,
    setSessions,
    activeSessionId,
    setActiveSessionId,
    sessionKey,
    bumpSessionKey,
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
