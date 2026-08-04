import { createContext, useContext, type ParentComponent, onCleanup } from 'solid-js';
import { createSignal, createEffect, on } from 'solid-js';
import {
  type CallNode, type CallEdge, type CallGraphStats,
  getCallGraphStats, getCallGraphNodes, getCallGraphEdges,
  getSemanticGraph, buildCallGraph, getCallGraphBuildStatus,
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
  /** True when the graph came from the semantic index rather than the legacy store. */
  semantic: () => boolean;
  includeTests: () => boolean;
  setIncludeTests: (v: boolean) => void;
}

const CallGraphContext = createContext<CallGraphContextValue>();

/** Debounce window for coalescing rapid callgraph.updated SSE events. */
const CALLGRAPH_REFRESH_DEBOUNCE_MS = 300;
const CALLGRAPH_DEFAULT_OVERVIEW_LIMIT = 300;

export const CallGraphProvider: ParentComponent = (props) => {
  const server = useServer();
  const [stats, setStats] = createSignal<CallGraphStats | null>(null);
  const [nodes, setNodes] = createSignal<CallNode[]>([]);
  const [edges, setEdges] = createSignal<CallEdge[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [building, setBuilding] = createSignal(false);
  const [selectedNode, setSelectedNode] = createSignal<CallNode | null>(null);
  const [semantic, setSemantic] = createSignal(false);
  const [includeTests, setIncludeTests] = createSignal(false);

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
      // The semantic index is the accurate graph: scope-resolved edges, interface
      // relationships, visibility and reachability. One round trip returns nodes
      // and edges already induced, so the client does not join them.
      try {
        const g = await getSemanticGraph({
          directory: dir,
          limit: CALLGRAPH_DEFAULT_OVERVIEW_LIMIT,
          includeTests: includeTests(),
        });
        setNodes((g.nodes || []) as unknown as CallNode[]);
        setEdges((g.edges || []).map((e, i) => ({
          id: i, callerId: e.source, calleeId: e.target, callType: e.kind,
        })) as CallEdge[]);
        setStats({ nodes: g.total, edges: (g.edges || []).length });
        setSemantic(true);
        return;
      } catch (semErr) {
        // Older workspaces may have no semantic index yet; the legacy store still
        // answers, just without the analysis dimensions.
        console.warn('semantic graph unavailable, falling back to legacy store:', semErr);
        setSemantic(false);
      }
      const [s, n, e] = await Promise.all([
        getCallGraphStats(dir),
        getCallGraphNodes(dir, undefined, undefined, CALLGRAPH_DEFAULT_OVERVIEW_LIMIT),
        getCallGraphEdges(dir, CALLGRAPH_DEFAULT_OVERVIEW_LIMIT),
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

  createEffect(on(server.directory, (dir) => {
    if (refreshDebounce) {
      clearTimeout(refreshDebounce);
      refreshDebounce = null;
    }
    if (dir) refresh();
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
    semantic,
    includeTests,
    setIncludeTests: (v: boolean) => { setIncludeTests(v); void refresh(); },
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
