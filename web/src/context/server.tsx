import { createContext, useContext, type ParentComponent } from 'solid-js';
import { createSignal } from 'solid-js';
import { getPath, getConfig, getVCS, getMode } from '../api/client';
import { createSSE, type SSEEvent } from '../api/sse';
import { getActiveWorkspace, setPersistedWorkspace } from '../lib/workspace';

interface ServerContextValue {
  directory: () => string;
  branch: () => string;
  isGitRepo: () => boolean;
  hasRemote: () => boolean;
  ghInstalled: () => boolean;
  mode: () => 'build' | 'plan';
  connected: () => boolean;
  /** Increments on every SSE reconnect (server.connected). */
  connectionEpoch: () => number;
  memoryEnabled: () => boolean;
  memoryProvider: () => string;
  searchRunning: () => boolean;
  // Monotonically increasing counter that ticks on every relevant SSE event.
  // Consumers use this as a reactive dependency to know when to re-fetch.
  eventTick: () => number;
  lastEvent: () => SSEEvent | null;
}

const ServerContext = createContext<ServerContextValue>();

// Read workspace from URL query parameter. Works with both Windows and Linux paths.
function getWorkspaceFromURL(): string {
  return getActiveWorkspace();
}

export const ServerProvider: ParentComponent = (props) => {
  // If workspace is set via URL, use it immediately as the directory.
  // Otherwise, fall back to the server's default directory from /api/path.
  const urlWorkspace = getWorkspaceFromURL();
  const [directory, setDirectory] = createSignal(urlWorkspace);
  const [branch, setBranch] = createSignal('');
  const [isGitRepo, setIsGitRepo] = createSignal(true);
  const [hasRemote, setHasRemote] = createSignal(true);
  const [ghInstalled, setGhInstalled] = createSignal(true);
  const [mode, setMode] = createSignal<'build' | 'plan'>('build');
  const [connected, setConnected] = createSignal(false);
  const [connectionEpoch, setConnectionEpoch] = createSignal(0);
  const [memoryEnabled, setMemoryEnabled] = createSignal(false);
  const [memoryProvider, setMemoryProvider] = createSignal('');
  const [searchRunning, setSearchRunning] = createSignal(false);
  const [eventTick, setEventTick] = createSignal(0);
  const [lastEvent, setLastEvent] = createSignal<SSEEvent | null>(null);

  // Load server info — only fetch from /api/path if no workspace was provided via URL.
  // When workspace is in the URL, the /api/path endpoint will also return it,
  // but we already have it so we just validate/use it.
  if (!urlWorkspace) {
    getPath().then((info) => {
      setDirectory(info.directory);
      setPersistedWorkspace(info.directory);
    }).catch(() => { /* ignore */ });
  } else {
    // Validate the URL-provided workspace by fetching /api/path with it.
    // If the server returns a different directory, use the server's response
    // (which means the workspace was resolved successfully).
    getPath().then((info) => {
      setDirectory(info.directory);
      setPersistedWorkspace(info.directory);
    }).catch(() => {
      // If the path endpoint fails, keep using the URL-provided workspace.
      // The individual API calls will fail if the directory doesn't exist.
    });
  }

  // Load VCS info
  getVCS().then((info) => {
    if (info.branch) setBranch(info.branch);
    setIsGitRepo(info.isGitRepo ?? true);
    setHasRemote(info.hasRemote ?? true);
    setGhInstalled(info.ghInstalled ?? true);
  }).catch(() => { /* ignore */ });

  // Load server mode
  getMode().then((info) => {
    if (info.mode) setMode(info.mode as 'build' | 'plan');
  }).catch(() => { /* ignore */ });

  getConfig().then((config) => {
    setMemoryEnabled(config.memoryEnabled);
    setMemoryProvider(config.memoryProvider ?? '');
    setSearchRunning((config as any).searchRunning ?? false);
  }).catch(() => { /* ignore */ });

  // Connect to SSE
  createSSE('/event', (event) => {
    if (event.type === 'server.connected') {
      setConnected(true);
      setConnectionEpoch((n) => n + 1);
    } else if (event.type === 'server.disconnected') {
      setConnected(false);
    } else if (event.type === 'server.config') {
      setMemoryEnabled(!!event.properties?.memoryEnabled);
      setMemoryProvider(event.properties?.memoryProvider ?? '');
    } else if (event.type === 'server.heartbeat') {
      // keep alive
    } else {
      setLastEvent(event);
      setEventTick((n) => n + 1);
    }
  });

  const value: ServerContextValue = {
    directory,
    branch,
    isGitRepo,
    hasRemote,
    ghInstalled,
    mode,
    connected,
    connectionEpoch,
    memoryEnabled,
    memoryProvider,
    searchRunning,
    eventTick,
    lastEvent,
  };

  return (
    <ServerContext.Provider value={value}>
      {props.children}
    </ServerContext.Provider>
  );
};

export function useServer() {
  const ctx = useContext(ServerContext);
  if (!ctx) throw new Error('useServer must be used within ServerProvider');
  return ctx;
}