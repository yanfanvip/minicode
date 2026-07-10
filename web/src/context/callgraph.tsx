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

  onCleanup(() => {
    if (refreshDebounce) clearTimeout(refreshDebounce);
  });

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
    setBuilding(true);
    try {
      const result = await buildCallGraph(server.directory() || undefined, rebuild);
      if (result?.running) {
        setBuilding(true);
      }
    } catch (e) {
      console.error('start call graph build failed:', e);
      try {
        const status = await getCallGraphBuildStatus();
        if (status.running) {
          setBuilding(true);
          return;
        }
      } catch {
        // ignore secondary status check failure
      }
      setBuilding(false);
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

  createEffect(on(server.connected, (isConnected) => {
    if (!isConnected) return;
    refresh();
    getCallGraphBuildStatus()
      .then((status) => {
        if (status.running) {
          setBuilding(true);
        } else {
          setBuilding(false);
        }
      })
      .catch((e) => console.error('callgraph: build status check failed:', e));
  }, { defer: true }));

  createEffect(on(server.eventTick, () => {
    const last = server.lastEvent();
    if (!last) return;
    const dir = (last.properties as { directory?: string })?.directory;
    if (!dir || dir !== server.directory()) return;

    if (last.type === 'callgraph.built') {
      setBuilding(false);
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
