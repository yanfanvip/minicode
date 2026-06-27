import { createContext, useContext, type ParentComponent } from 'solid-js';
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

export const CallGraphProvider: ParentComponent = (props) => {
  const server = useServer();
  const [stats, setStats] = createSignal<CallGraphStats | null>(null);
  const [nodes, setNodes] = createSignal<CallNode[]>([]);
  const [edges, setEdges] = createSignal<CallEdge[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [building, setBuilding] = createSignal(false);
  const [selectedNode, setSelectedNode] = createSignal<CallNode | null>(null);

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
      await buildCallGraph(server.directory() || undefined, rebuild);
    } catch (e) {
      console.error('start call graph build failed:', e);
      setBuilding(false);
    }
  }

  createEffect(on(server.directory, (dir) => {
    if (dir) refresh();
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
    if (!last || last.type !== 'callgraph.built') return;
    const dir = (last.properties as { directory?: string })?.directory;
    if (dir && dir === server.directory()) {
      setBuilding(false);
      refresh();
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
