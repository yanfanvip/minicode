import { createContext, useContext, type ParentComponent, onCleanup } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import {
  type CallNode, type CallEdge, type CallGraphStats,
  getCallGraphStats, getCallGraphNodes, getCallGraphEdges,
  buildCallGraph, getCallGraphBuildStatus,
} from '../api/client';
import { useServer } from './server';

interface CallGraphContextValue {
  stats: () => CallGraphStats | null;
  nodes: () => CallNode[];
  edges: () => CallEdge[];
  loading: () => boolean;
  building: () => boolean;
  selectedNode: () => CallNode | null;
  setSelectedNode: (node: CallNode | null) => void;
  refresh: () => Promise<void>;
  build: (rebuild?: boolean) => Promise<void>;
}

const CallGraphContext = createContext<CallGraphContextValue>();

/** Debounce window for coalescing rapid callgraph.updated SSE events. */
const CALLGRAPH_REFRESH_DEBOUNCE_MS = 300;

export const CallGraphProvider: ParentComponent = (props) => {
  const server = useServer();
  const [stats, setStats] = createSignal<CallGraphStats | null>(null);
  const [nodes, setNodes] = createSignal<CallNode[]>([]);
  const [edges, setEdges] = createSignal<CallEdge[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [building, setBuilding] = createSignal(false);
  const [selectedNode, setSelectedNode] = createSignal<CallNode | null>(null);

  let refreshDebounce: ReturnType<typeof setTimeout> | null = null;
  let buildPollTimer: ReturnType<typeof setInterval> | null = null;

  onCleanup(() => {
    if (refreshDebounce) clearTimeout(refreshDebounce);
    stopBuildPolling();
  });

  function stopBuildPolling() {
    if (buildPollTimer !== null) {
      clearInterval(buildPollTimer);
      buildPollTimer = null;
    }
  }

  function startBuildPolling() {
    stopBuildPolling();
    buildPollTimer = setInterval(() => {
      void syncBuildStatus();
    }, 1000);
  }

  async function syncBuildStatus() {
    try {
      const status = await getCallGraphBuildStatus();
      if (status.running) {
        setBuilding(true);
        startBuildPolling();
        return;
      }
      if (building()) {
        setBuilding(false);
        stopBuildPolling();
        await refresh();
      }
    } catch (e) {
      console.error('callgraph: build status check failed:', e);
    }
  }

  function scheduleRefresh(immediate = false) {
    if (refreshDebounce) {
      clearTimeout(refreshDebounce);
      refreshDebounce = null;
    }
    if (immediate) {
      void refresh();
      return;
    }
    const targetDir = server.directory();
    refreshDebounce = setTimeout(() => {
      refreshDebounce = null;
      if (server.directory() !== targetDir) return;
      void refresh();
    }, CALLGRAPH_REFRESH_DEBOUNCE_MS);
  }

  async function refresh() {
    const dir = server.directory();
    if (!dir) return;
    setLoading(true);
    try {
      const [s, n, e] = await Promise.all([
        getCallGraphStats(dir),
        getCallGraphNodes(dir),
        getCallGraphEdges(dir),
      ]);
      setStats(s);
      setNodes(n || []);
      setEdges(e || []);
    } catch (e) {
      console.error('refresh call graph failed:', e);
    } finally {
      setLoading(false);
    }
  }

  async function build(rebuild = false) {
    if (building()) return;
    try {
      const result = await buildCallGraph(server.directory() || undefined, rebuild);
      if (result?.running) {
        setBuilding(true);
        startBuildPolling();
      } else {
        setBuilding(false);
        stopBuildPolling();
      }
    } catch (e) {
      console.error('start call graph build failed:', e);
      await syncBuildStatus();
      if (!building()) {
        stopBuildPolling();
      }
    }
  }

  const autoBuildAttempted = new Set<string>();

  createEffect(on(server.directory, (dir) => {
    if (refreshDebounce) {
      clearTimeout(refreshDebounce);
      refreshDebounce = null;
    }
    if (dir) refresh();
  }));

  createEffect(on(() => [server.directory(), stats(), building()] as const, ([dir, s, isBuilding]) => {
    if (!dir || isBuilding || (s && s.nodes > 0)) return;
    if (autoBuildAttempted.has(dir)) return;
    autoBuildAttempted.add(dir);
    void build(false);
  }));

  createEffect(on(server.connectionEpoch, () => {
    refresh();
    void syncBuildStatus();
  }, { defer: true }));

  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last) return;
    const dir = (last.properties as { directory?: string })?.directory;
    if (!dir || dir !== server.directory()) return;

    if (last.type === 'callgraph.built') {
      setBuilding(false);
      stopBuildPolling();
      scheduleRefresh(true);
      return;
    }
    if (last.type === 'callgraph.updated') {
      scheduleRefresh(false);
    }
  }));

  const value: CallGraphContextValue = {
    stats,
    nodes,
    edges,
    loading,
    building,
    selectedNode,
    setSelectedNode,
    refresh,
    build,
  };

  return (
    <CallGraphContext.Provider value={value}>
      {props.children}
    </CallGraphContext.Provider>
  );
};

export function useCallGraph() {
  const ctx = useContext(CallGraphContext);
  if (!ctx) throw new Error('useCallGraph must be used within CallGraphProvider');
  return ctx;
}
