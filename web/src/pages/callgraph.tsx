import { createSignal, createEffect, onMount, onCleanup, Show, For } from 'solid-js';
import { useNavigate } from '@solidjs/router';
import { useServer } from '../context/server';
import { useCallGraph } from '../context/callgraph';
import type { CallNode, CallNodeDetail, CallNodeSummary } from '../api/client';
import { getCallGraphNodeDetail, searchCallGraph } from '../api/client';
import { providerColor, providerLabel, selectableModels } from '../lib/models';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';
import type * as D3 from 'd3';
import { loadD3 } from '../lib/d3-vendor';

// ─── D3 force graph ───

/** When true, layout runs synchronously with no drifting animation. */
const CALLGRAPH_STATIC_LAYOUT = true;
const CALLGRAPH_LAYOUT_TICKS = 280;

interface SimNode extends D3.SimulationNodeDatum {
  id: number;
  symbol: string;
  pkg: string;
  kind: string;
  filePath: string;
  line: number;
  doc: string;
}

interface SimLink extends D3.SimulationLinkDatum<SimNode> {
  source: number | SimNode;
  target: number | SimNode;
  callType: string;
}

function Sidebar() {
  return <SessionSidebar />;
}

// Color palette by package (hashed)
const PACKAGE_COLORS = [
  '#3b82f6', '#8b5cf6', '#ec4899', '#f97316', '#14b8a6',
  '#eab308', '#06b6d4', '#84cc16', '#f43f5e', '#6366f1',
  '#22d3ee', '#a3e635', '#fb923c', '#c084fc', '#2dd4bf',
];

function pkgColor(pkg: string): string {
  let hash = 0;
  for (let i = 0; i < pkg.length; i++) {
    hash = ((hash << 5) - hash + pkg.charCodeAt(i)) | 0;
  }
  return PACKAGE_COLORS[Math.abs(hash) % PACKAGE_COLORS.length];
}

function kindIcon(kind: string): string {
  switch (kind) {
    // Callable
    case 'function':    return 'F';
    case 'method':      return 'M';
    case 'constructor': return 'C';
    case 'init':        return 'I';
    // Structural
    case 'type':        return 'T';
    case 'interface':   return 'If';
    case 'enum':        return 'E';
    // Values
    case 'const':       return 'K';
    case 'variable':    return 'V';
    // Organization
    case 'module':      return 'Mod';
    case 'macro':       return 'Mc';
    default:            return '?';
  }
}

function truncateLabel(s: string, max = 22): string {
  return s.length > max ? s.slice(0, max - 1) + '…' : s;
}

const NODE_HEIGHT = 40;
const NODE_KIND_BADGE = 30;
const NODE_PAD_X = 12;

function nodeLabel(symbol: string): string {
  return truncateLabel(symbol, 28);
}

function nodeWidth(symbol: string): number {
  const label = nodeLabel(symbol);
  return Math.max(140, Math.min(260, label.length * 7.4 + NODE_KIND_BADGE + NODE_PAD_X * 2 + 8));
}

function nodeHalfWidth(symbol: string): number {
  return nodeWidth(symbol) / 2;
}

function nodeCollideRadius(symbol: string): number {
  const w = nodeWidth(symbol);
  return Math.hypot(w / 2, NODE_HEIGHT / 2) + 20;
}

function linkPath(d: SimLink): string {
  const sx = (d.source as SimNode).x ?? 0;
  const sy = (d.source as SimNode).y ?? 0;
  const tx = (d.target as SimNode).x ?? 0;
  const ty = (d.target as SimNode).y ?? 0;
  const dx = tx - sx;
  const dy = ty - sy;
  const dist = Math.hypot(dx, dy) || 1;
  const srcHalf = nodeHalfWidth((d.source as SimNode).symbol);
  const tgtHalf = nodeHalfWidth((d.target as SimNode).symbol);
  const shrink = 0.08;
  const x1 = sx + (dx / dist) * (srcHalf + 4);
  const y1 = sy + (dy / dist) * (NODE_HEIGHT / 2 + 2);
  const x2 = tx - (dx / dist) * (tgtHalf + 10);
  const y2 = ty - (dy / dist) * (NODE_HEIGHT / 2 + 2);
  const cx = (x1 + x2) / 2 + (-dy / dist) * dist * shrink;
  const cy = (y1 + y2) / 2 + (dx / dist) * dist * shrink;
  return `M${x1},${y1} Q${cx},${cy} ${x2},${y2}`;
}

// ─── Detail panel ───

function NodeDetailPanel(props: { detail: CallNodeDetail | null; loading: boolean; onSelectNode: (id: number) => void }) {
  const navigate = useNavigate();

  return (
    <Show when={props.detail !== null} fallback={
      <div class="flex flex-col items-center justify-center h-full text-center px-6 py-12">
        <svg class="w-12 h-12 text-zinc-700 mb-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.2">
          <path stroke-linecap="round" stroke-linejoin="round" d="M13.81 9.06l.28.28a2.69 2.69 0 010 3.81l-5.66 5.66a2.69 2.69 0 01-3.81 0l-.28-.28a2.69 2.69 0 010-3.81l5.66-5.66a2.69 2.69 0 013.81 0zM17.19 9.06l.28.28a2.69 2.69 0 010 3.81l-.28.28" />
        </svg>
        <p class="text-[13px] text-zinc-500 font-medium">Call Graph 浏览器</p>
        <p class="text-[12px] text-zinc-600 mt-1.5 max-w-[200px]">
          点击图中的任意节点，查看详情、调用方与被调用方。
        </p>
      </div>
    }>
      {() => {
        const d = props.detail!;
        return (
          <div class="flex flex-col h-full overflow-hidden">
            {/* Header */}
            <div class="shrink-0 px-4 pt-4 pb-3 border-b border-[color:var(--border-subtle)]">
              <div class="flex items-center gap-2">
                <span
                  class="inline-flex items-center justify-center w-6 h-6 rounded text-[10px] font-bold shrink-0"
                  style={{ background: pkgColor(d.node.package) + '22', color: pkgColor(d.node.package) }}
                >
                  {kindIcon(d.node.kind)}
                </span>
                <div class="min-w-0 flex-1">
                  <h3 class="text-[14px] font-semibold text-zinc-100 truncate">{d.node.symbol}</h3>
                  <p class="text-[11px] text-zinc-500 font-mono truncate">{d.node.package}</p>
                </div>
              </div>
              <div class="flex items-center gap-2 mt-2 flex-wrap">
                <span class="text-[10px] px-1.5 py-0.5 rounded bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-400 font-mono">
                  {d.node.kind}
                </span>
                <span class="text-[10px] text-zinc-500 font-mono">
                  {d.node.filePath}:{d.node.line}
                </span>
              </div>
              <Show when={d.node.signature}>
                <div class="mt-2 px-2 py-1.5 rounded bg-[color:var(--bg-base)] border border-[color:var(--border-subtle)] text-[11px] font-mono text-zinc-400 break-all">
                  {d.node.signature}
                </div>
              </Show>
            </div>

            {/* Doc */}
            <Show when={d.node.doc}>
              <div class="shrink-0 px-4 py-3 border-b border-[color:var(--border-subtle)]">
                <p class="text-[11px] text-zinc-400 leading-relaxed">{d.node.doc}</p>
              </div>
            </Show>

            {/* Scrollable callees + callers */}
            <div class="flex-1 overflow-y-auto">
              {/* Callees */}
              <div class="px-4 py-3">
                <h4 class="text-[11px] font-semibold text-zinc-500 uppercase tracking-wider mb-2">
                  调用 ({d.callees.length})
                </h4>
                <Show when={d.callees.length === 0} fallback={
                  <div class="space-y-1">
                    <For each={d.callees}>
                      {(c) => (
                        <button
                          onClick={() => props.onSelectNode(c.id)}
                          class="w-full text-left flex items-center gap-2 px-2 py-1.5 rounded-md hover:bg-[color:var(--bg-hover)]/50 transition group"
                        >
                          <span
                            class="w-2 h-2 rounded-full shrink-0"
                            style={{ background: pkgColor(c.package) }}
                          />
                          <span class="text-[12px] text-zinc-300 group-hover:text-zinc-100 truncate flex-1 min-w-0 font-mono">
                            {truncateLabel(c.symbol)}
                          </span>
                          <span class="text-[10px] text-zinc-600 shrink-0">{c.callType}</span>
                        </button>
                      )}
                    </For>
                  </div>
                }>
                  <p class="text-[11px] text-zinc-600 italic">无出站调用</p>
                </Show>
              </div>

              {/* Callers */}
              <div class="px-4 py-3">
                <h4 class="text-[11px] font-semibold text-zinc-500 uppercase tracking-wider mb-2">
                  被调用 ({d.callers.length})
                </h4>
                <Show when={d.callers.length === 0} fallback={
                  <div class="space-y-1">
                    <For each={d.callers}>
                      {(c) => (
                        <button
                          onClick={() => props.onSelectNode(c.id)}
                          class="w-full text-left flex items-center gap-2 px-2 py-1.5 rounded-md hover:bg-[color:var(--bg-hover)]/50 transition group"
                        >
                          <span
                            class="w-2 h-2 rounded-full shrink-0"
                            style={{ background: pkgColor(c.package) }}
                          />
                          <span class="text-[12px] text-zinc-300 group-hover:text-zinc-100 truncate flex-1 min-w-0 font-mono">
                            {truncateLabel(c.symbol)}
                          </span>
                          <span class="text-[10px] text-zinc-600 shrink-0">{c.callType}</span>
                        </button>
                      )}
                    </For>
                  </div>
                }>
                  <p class="text-[11px] text-zinc-600 italic">无入站调用</p>
                </Show>
              </div>
            </div>
          </div>
        );
      }}
    </Show>
  );
}

function DetailPanelShell(props: {
  selectedDetail: CallNodeDetail | null;
  detailLoading: boolean;
  onClose: () => void;
  onSelectNode: (id: number) => void;
  class?: string;
}) {
  return (
    <div class={`flex flex-col overflow-hidden ${props.class ?? ''}`}>
      <div class="shrink-0 px-4 py-2.5 border-b border-[color:var(--border-subtle)] flex items-center justify-between">
        <span class="text-[12px] font-semibold text-zinc-300">节点详情</span>
        <Show when={props.selectedDetail || props.detailLoading}>
          <button
            type="button"
            onClick={props.onClose}
            class="w-8 h-8 -mr-1 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
            title="关闭详情"
            aria-label="关闭详情"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </Show>
      </div>

      <Show when={props.detailLoading}>
        <div class="flex-1 flex items-center justify-center min-h-[200px]">
          <div class="w-5 h-5 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
        </div>
      </Show>

      <Show when={!props.detailLoading}>
        <div class="flex-1 min-h-0 overflow-hidden">
          <NodeDetailPanel
            detail={props.selectedDetail}
            loading={props.detailLoading}
            onSelectNode={props.onSelectNode}
          />
        </div>
      </Show>
    </div>
  );
}

// ─── Main page ───

export default function CallGraphExplorer() {
  const server = useServer();
  const cg = useCallGraph();
  const navigate = useNavigate();
  const [searchQuery, setSearchQuery] = createSignal('');
  const [searchResults, setSearchResults] = createSignal<CallNode[]>([]);
  const [searching, setSearching] = createSignal(false);
  const [showSearch, setShowSearch] = createSignal(false);
  const [selectedDetail, setSelectedDetail] = createSignal<CallNodeDetail | null>(null);
  const [detailLoading, setDetailLoading] = createSignal(false);
  const [packageFilter, setPackageFilter] = createSignal('');
  const [kindFilter, setKindFilter] = createSignal('');

  const [showBuildModal, setShowBuildModal] = createSignal(false);
  const [modalIsRebuild, setModalIsRebuild] = createSignal(false);

  const openBuildModal = (rebuild: boolean) => {
    setModalIsRebuild(rebuild);
    setShowBuildModal(true);
  };

  const handleConfirmBuild = () => {
    setShowBuildModal(false);
    cg.build(modalIsRebuild());
  };

  let svgRef: SVGSVGElement | undefined;
  let containerRef: HTMLDivElement | undefined;

  const handleSelectNode = async (nodeID: number) => {
    setDetailLoading(true);
    try {
      const detail = await getCallGraphNodeDetail(nodeID);
      setSelectedDetail(detail);
    } catch (e) {
      console.error('failed to load node detail:', e);
    } finally {
      setDetailLoading(false);
    }
  };

  const handleSearch = async () => {
    const q = searchQuery().trim();
    if (!q) return;
    setSearching(true);
    try {
      const results = await searchCallGraph(q, server.directory());
      setSearchResults(results || []);
    } catch (e) {
      console.error('call graph search failed:', e);
    } finally {
      setSearching(false);
    }
  };

  // Unique packages for filter dropdown
  const packages = () => {
    const pkgs = new Set(cg.nodes().map(n => n.package));
    return Array.from(pkgs).sort();
  };

  // Filtered nodes for force graph
  const filteredNodes = () => {
    let nodes = cg.nodes();
    const pf = packageFilter();
    const kf = kindFilter();
    if (pf) nodes = nodes.filter(n => n.package === pf);
    if (kf) nodes = nodes.filter(n => n.kind === kf);
    return nodes;
  };

  const filteredEdges = () => {
    const nodeIds = new Set(filteredNodes().map(n => n.id));
    return cg.edges().filter(e => nodeIds.has(e.callerId) && nodeIds.has(e.calleeId));
  };

  // D3 force simulation
  let d3Api: D3 | undefined;
  const [d3Ready, setD3Ready] = createSignal(false);
  let simulation: D3.Simulation<SimNode, SimLink> | undefined;
  let zoomBehavior: D3.ZoomBehavior<SVGSVGElement, unknown> | undefined;

  const renderGraph = () => {
    const d3 = d3Api;
    if (!d3 || !svgRef || !containerRef) return;

    const nodes = filteredNodes();
    const edges = filteredEdges();
    if (nodes.length === 0) return;

    // Clear previous
    if (simulation) {
      simulation.stop();
      simulation = undefined;
    }

    const svg = d3.select(svgRef);
    svg.selectAll('*').remove();

    const width = containerRef.clientWidth;
    const height = containerRef.clientHeight;

    svg.attr('width', width).attr('height', height);

    const g = svg.append('g');

    // Zoom
    zoomBehavior = d3.zoom<SVGSVGElement, unknown>()
      .scaleExtent([0.1, 4])
      .on('zoom', (event: D3.D3ZoomEvent<SVGSVGElement, unknown>) => {
        g.attr('transform', event.transform.toString());
      });

    svg.call(zoomBehavior);

    // Build simulation data
    const simNodes: SimNode[] = nodes.map(n => ({
      id: n.id,
      symbol: n.symbol,
      pkg: n.package,
      kind: n.kind,
      filePath: n.filePath,
      line: n.line,
      doc: n.doc || '',
    }));

    const nodeIdMap = new Map(simNodes.map(n => [n.id, n]));
    // O(1) lookup for the original CallNode — used in the click handler to set
    // cg.selectedNode() so mouseleave can tell a node is still selected.
    const callNodeMap = new Map(nodes.map(n => [n.id, n]));

    const simLinks: SimLink[] = edges
      .filter(e => nodeIdMap.has(e.callerId) && nodeIdMap.has(e.calleeId))
      .map(e => ({
        source: e.callerId,
        target: e.calleeId,
        callType: e.callType,
      }));

    // Arrow marker definitions
    const defs = svg.append('defs');

    const callTypes = new Set(edges.map(e => e.callType));
    const linkColors: Record<string, string> = {
      direct: '#52525b',
      dynamic: '#f97316',
      interface: '#8b5cf6',
      callback: '#14b8a6',
    };

    for (const ct of callTypes) {
      defs.append('marker')
        .attr('id', `arrow-${ct}`)
        .attr('viewBox', '0 -5 10 10')
        .attr('refX', 8)
        .attr('refY', 0)
        .attr('markerWidth', 8)
        .attr('markerHeight', 8)
        .attr('orient', 'auto')
        .append('path')
        .attr('d', 'M0,-5L10,0L0,5')
        .attr('fill', linkColors[ct] || '#71717a');
    }

    const shadow = defs.append('filter')
      .attr('id', 'cg-node-shadow')
      .attr('x', '-30%')
      .attr('y', '-30%')
      .attr('width', '160%')
      .attr('height', '160%');
    shadow.append('feDropShadow')
      .attr('dx', 0)
      .attr('dy', 2)
      .attr('stdDeviation', 3)
      .attr('flood-color', '#000000')
      .attr('flood-opacity', 0.35);

    // Links
    const link = g.append('g')
      .attr('class', 'cg-links')
      .selectAll('path')
      .data(simLinks)
      .join('path')
      .attr('fill', 'none')
      .attr('stroke', (d: SimLink) => linkColors[d.callType] || '#71717a')
      .attr('stroke-width', 1.8)
      .attr('stroke-opacity', 0.55)
      .attr('marker-end', (d: SimLink) => `url(#arrow-${d.callType})`);

    // Node groups — card-style for readability
    const nodeGroup = g.append('g')
      .attr('class', 'cg-nodes')
      .selectAll<SVGGElement, SimNode>('g')
      .data(simNodes, (d: SimNode) => `${d.id}`)
      .join('g')
      .attr('class', 'cg-node')
      .attr('cursor', 'pointer')
      .call(d3.drag<SVGGElement, SimNode, SimNode>()
        .on('start', (event: D3.D3DragEvent<SVGGElement, SimNode, SimNode>) => {
          event.subject.fx = event.subject.x;
          event.subject.fy = event.subject.y;
        })
        .on('drag', (event: D3.D3DragEvent<SVGGElement, SimNode, SimNode>) => {
          event.subject.fx = event.x;
          event.subject.fy = event.y;
          event.subject.x = event.x;
          event.subject.y = event.y;
          updateGraphPositions();
        })
        .on('end', (event: D3.D3DragEvent<SVGGElement, SimNode, SimNode>) => {
          event.subject.fx = event.x;
          event.subject.fy = event.y;
          event.subject.x = event.x;
          event.subject.y = event.y;
          updateGraphPositions();
        })
      );

    nodeGroup.append('rect')
      .attr('class', 'node-bg')
      .attr('x', (d: SimNode) => -nodeHalfWidth(d.symbol))
      .attr('y', -NODE_HEIGHT / 2)
      .attr('width', (d: SimNode) => nodeWidth(d.symbol))
      .attr('height', NODE_HEIGHT)
      .attr('rx', 10)
      .attr('fill', (d: SimNode) => pkgColor(d.pkg))
      .attr('fill-opacity', 0.28)
      .attr('stroke', (d: SimNode) => pkgColor(d.pkg))
      .attr('stroke-width', 2)
      .attr('stroke-opacity', 0.75)
      .attr('filter', 'url(#cg-node-shadow)');

    nodeGroup.append('rect')
      .attr('class', 'node-kind')
      .attr('x', (d: SimNode) => -nodeHalfWidth(d.symbol) + 6)
      .attr('y', -NODE_HEIGHT / 2 + 6)
      .attr('width', NODE_KIND_BADGE)
      .attr('height', NODE_HEIGHT - 12)
      .attr('rx', 7)
      .attr('fill', (d: SimNode) => pkgColor(d.pkg))
      .attr('fill-opacity', 0.95);

    nodeGroup.append('text')
      .attr('class', 'node-kind-text')
      .attr('x', (d: SimNode) => -nodeHalfWidth(d.symbol) + 6 + NODE_KIND_BADGE / 2)
      .attr('y', 5)
      .attr('text-anchor', 'middle')
      .attr('fill', '#ffffff')
      .attr('font-size', '11px')
      .attr('font-weight', '700')
      .attr('font-family', 'var(--font-mono)')
      .attr('pointer-events', 'none')
      .text((d: SimNode) => kindIcon(d.kind).slice(0, 2));

    nodeGroup.append('text')
      .attr('class', 'node-label')
      .attr('x', (d: SimNode) => -nodeHalfWidth(d.symbol) + NODE_KIND_BADGE + 14)
      .attr('y', 5)
      .attr('fill', '#f4f4f5')
      .attr('font-size', '13px')
      .attr('font-weight', '600')
      .attr('font-family', 'var(--font-mono)')
      .attr('pointer-events', 'none')
      .text((d: SimNode) => nodeLabel(d.symbol));

    const applyNodeDim = (connectedIds?: Set<number>, focusId?: number) => {
      nodeGroup.select<SVGRectElement>('.node-bg')
        .attr('fill-opacity', (nd: SimNode) => (!connectedIds || connectedIds.has(nd.id)) ? (nd.id === focusId ? 0.42 : 0.32) : 0.08)
        .attr('stroke-opacity', (nd: SimNode) => (!connectedIds || connectedIds.has(nd.id)) ? (nd.id === focusId ? 1 : 0.8) : 0.12)
        .attr('stroke-width', (nd: SimNode) => nd.id === focusId ? 3 : 2);
      nodeGroup.select<SVGRectElement>('.node-kind')
        .attr('fill-opacity', (nd: SimNode) => (!connectedIds || connectedIds.has(nd.id)) ? 0.95 : 0.25);
      nodeGroup.select<SVGTextElement>('.node-label')
        .attr('fill', (nd: SimNode) => (!connectedIds || connectedIds.has(nd.id)) ? '#f4f4f5' : '#52525b');
      nodeGroup.select<SVGTextElement>('.node-kind-text')
        .attr('fill-opacity', (nd: SimNode) => (!connectedIds || connectedIds.has(nd.id)) ? 1 : 0.4);
    };

    const applyLinkDim = (connectedIds?: Set<number>, focusId?: number) => {
      link
        .attr('stroke-opacity', (l: SimLink) => {
          if (!connectedIds) return 0.55;
          const s = l.source as SimNode | number;
          const t = l.target as SimNode | number;
          const srcId = typeof s === 'number' ? s : s.id;
          const tgtId = typeof t === 'number' ? t : t.id;
          return connectedIds.has(srcId) && connectedIds.has(tgtId) ? 0.85 : 0.08;
        })
        .attr('stroke-width', (l: SimLink) => {
          if (focusId === undefined) return 1.8;
          const s = l.source as SimNode | number;
          const t = l.target as SimNode | number;
          const srcId = typeof s === 'number' ? s : s.id;
          const tgtId = typeof t === 'number' ? t : t.id;
          return srcId === focusId || tgtId === focusId ? 2.6 : 1.8;
        });
    };

    // Click handler
    nodeGroup.on('click', (_event: MouseEvent, d: SimNode) => {
      const connectedIds = new Set<number>([d.id]);
      link.each((l: SimLink) => {
        const s = l.source as SimNode | number;
        const t = l.target as SimNode | number;
        const srcId = typeof s === 'number' ? s : s.id;
        const tgtId = typeof t === 'number' ? t : t.id;
        if (srcId === d.id) connectedIds.add(tgtId);
        if (tgtId === d.id) connectedIds.add(srcId);
      });
      applyNodeDim(connectedIds, d.id);
      applyLinkDim(connectedIds, d.id);

      const found = callNodeMap.get(d.id);
      if (found) cg.setSelectedNode(found);

      handleSelectNode(d.id);
    });

    // Hover: highlight connected nodes
    nodeGroup.on('mouseenter', (_event: MouseEvent, d: SimNode) => {
      const connectedIds = new Set<number>();
      connectedIds.add(d.id);
      link.each((l: SimLink) => {
        const s = l.source as SimNode | number;
        const t = l.target as SimNode | number;
        const srcId = typeof s === 'number' ? s : s.id;
        const tgtId = typeof t === 'number' ? t : t.id;
        if (srcId === d.id) connectedIds.add(tgtId);
        if (tgtId === d.id) connectedIds.add(srcId);
      });

      applyNodeDim(connectedIds, d.id);
      applyLinkDim(connectedIds, d.id);
    });

    nodeGroup.on('mouseleave', () => {
      const selected = cg.selectedNode();
      if (!selected) {
        applyNodeDim();
        applyLinkDim();
      }
    });

    const updateGraphPositions = () => {
      link.attr('d', linkPath);
      nodeGroup.attr('transform', (d: SimNode) => `translate(${d.x ?? 0},${d.y ?? 0})`);
    };

    const fitGraphToView = () => {
      const bounds = (g.node() as SVGGElement | null)?.getBBox();
      if (!bounds || bounds.width <= 0 || bounds.height <= 0) return;
      const pad = 80;
      const scale = Math.min(
        (width - pad * 2) / bounds.width,
        (height - pad * 2) / bounds.height,
        1.15,
      );
      const tx = width / 2 - scale * (bounds.x + bounds.width / 2);
      const ty = height / 2 - scale * (bounds.y + bounds.height / 2);
      svg.call(
        zoomBehavior!.transform,
        d3.zoomIdentity.translate(tx, ty).scale(scale),
      );
    };

    // Force layout (static: compute positions off-screen, then render once)
    simulation = d3.forceSimulation<SimNode>(simNodes)
      .force('link', d3.forceLink<SimNode, SimLink>(simLinks)
        .id((d: SimNode) => d.id)
        .distance(160)
        .strength(0.6)
      )
      .force('charge', d3.forceManyBody().strength(-520))
      .force('center', d3.forceCenter(width / 2, height / 2))
      .force('collision', d3.forceCollide<SimNode>().radius((d) => nodeCollideRadius(d.symbol)));

    if (CALLGRAPH_STATIC_LAYOUT) {
      simulation.stop();
      for (let i = 0; i < CALLGRAPH_LAYOUT_TICKS; i++) {
        simulation.tick();
      }
      updateGraphPositions();
      fitGraphToView();
    } else {
      simulation
        .alpha(0.9)
        .alphaDecay(0.025)
        .on('tick', updateGraphPositions)
        .on('end', fitGraphToView);
    }
  };

  // Re-render graph when data changes
  createEffect(() => {
    d3Ready();
    // Track dependencies
    const nodeCount = filteredNodes().length;
    const edgeCount = filteredEdges().length;
    if (nodeCount > 0 && d3Api) {
      // Use requestAnimationFrame to ensure DOM is ready
      requestAnimationFrame(() => renderGraph());
    }
  });

  onCleanup(() => {
    if (simulation) {
      simulation.stop();
    }
  });

  // Handle window resize
  const handleResize = () => {
    if (simulation) {
      simulation.stop();
    }
    renderGraph();
  };

  onMount(() => {
    void loadD3().then((d3) => {
      d3Api = d3;
      setD3Ready(true);
    });
    window.addEventListener('resize', handleResize);
  });

  onCleanup(() => {
    window.removeEventListener('resize', handleResize);
  });

  const handleSearchSelect = (node: CallNode) => {
    cg.setSelectedNode(node);
    handleSelectNode(node.id);
    setShowSearch(false);
  };

  const handleResetView = () => {
    cg.setSelectedNode(null);
    setSelectedDetail(null);
    renderGraph();
  };

  return (
    <div class="app-page">
      <Sidebar />

      <div class="app-main overflow-hidden relative bg-[color:var(--bg-base)]">
        <MobileHeader title="调用图" />
        {/* Header */}
        <div class="hidden md:flex app-header border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] px-4 py-2.5 items-center gap-3">
          {/* Title */}
          <div class="flex items-center gap-2 shrink-0">
            <svg class="w-4 h-4 text-[color:var(--accent)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13.81 9.06l.28.28a2.69 2.69 0 010 3.81l-5.66 5.66a2.69 2.69 0 01-3.81 0l-.28-.28a2.69 2.69 0 010-3.81l5.66-5.66a2.69 2.69 0 013.81 0zM17.19 9.06l.28.28a2.69 2.69 0 010 3.81l-.28.28" />
            </svg>
            <h1 class="text-[14px] font-semibold text-zinc-100">Call Graph</h1>
          </div>

          <Show when={cg.stats()}>
            <span class="text-[11px] text-zinc-500 bg-[color:var(--bg-elevated)] px-2 py-0.5 rounded-md border border-[color:var(--border-subtle)]">
              {cg.stats()!.nodes} 个节点 · {cg.stats()!.edges} 条边
            </span>
          </Show>
          <Show when={cg.stats() && cg.nodes().length < (cg.stats()?.nodes ?? 0)}>
            <span class="text-[11px] text-amber-300/80 bg-amber-500/10 px-2 py-0.5 rounded-md border border-amber-500/20">
              当前显示前 {cg.nodes().length} 个关键节点
            </span>
          </Show>

          <div class="flex-1" />

          {/* Search */}
          <div class="relative">
            <button
              onClick={() => setShowSearch(!showSearch())}
              class={`h-7 px-2.5 rounded-md text-[12px] flex items-center gap-1.5 transition
                ${showSearch() ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)] border border-[color:var(--accent)]/30' : 'bg-[color:var(--bg-elevated)] text-zinc-400 border border-[color:var(--border-subtle)] hover:text-zinc-200 hover:border-[color:var(--border-default)]'}`}
            >
              <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35M17 10a7 7 0 11-14 0 7 7 0 0114 0z" />
              </svg>
              搜索
            </button>

            <Show when={showSearch()}>
              <div class="absolute right-0 top-9 w-72 bg-[color:var(--bg-surface)] border border-[color:var(--border-default)] rounded-lg shadow-lg z-50 overflow-hidden">
                <div class="p-2">
                  <div class="relative">
                    <svg class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35M17 10a7 7 0 11-14 0 7 7 0 0114 0z" />
                    </svg>
                    <input
                      type="text"
                      value={searchQuery()}
                      onInput={(e) => setSearchQuery(e.currentTarget.value)}
                      onKeyDown={(e) => { if (e.key === 'Enter') handleSearch(); }}
                      placeholder="搜索函数…"
                      class="w-full h-8 pl-8 pr-2 bg-[color:var(--bg-base)] border border-[color:var(--border-subtle)] rounded-md text-[12px] text-zinc-200 placeholder-zinc-600 focus:outline-none focus:border-[color:var(--border-default)] transition"
                      autofocus
                    />
                  </div>
                </div>

                <Show when={searching()}>
                  <div class="px-3 pb-2 flex items-center gap-2 text-[11px] text-zinc-500">
                    <div class="w-3 h-3 border border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
                    搜索中…
                  </div>
                </Show>

                <Show when={!searching() && searchResults().length > 0}>
                  <div class="max-h-64 overflow-y-auto border-t border-[color:var(--border-subtle)]">
                    <For each={searchResults()}>
                      {(n) => (
                        <button
                          onClick={() => handleSearchSelect(n)}
                          class="w-full text-left px-3 py-2 hover:bg-[color:var(--bg-hover)]/50 transition flex items-center gap-2"
                        >
                          <span class="w-2 h-2 rounded-full shrink-0" style={{ background: pkgColor(n.package) }} />
                          <div class="min-w-0 flex-1">
                            <div class="text-[12px] text-zinc-200 font-mono truncate">{n.symbol}</div>
                            <div class="text-[10px] text-zinc-500 truncate">{n.package} · {n.filePath}:{n.line}</div>
                          </div>
                          <span class="text-[10px] text-zinc-600">{n.kind}</span>
                        </button>
                      )}
                    </For>
                  </div>
                </Show>

                <Show when={!searching() && searchQuery() && searchResults().length === 0}>
                  <div class="px-3 py-4 text-center text-[11px] text-zinc-600">
                    未找到结果
                  </div>
                </Show>
              </div>
            </Show>
          </div>

          {/* Package filter */}
          <select
            value={packageFilter()}
            onChange={(e) => setPackageFilter(e.currentTarget.value)}
            class="h-7 px-2 rounded-md text-[12px] bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] focus:outline-none focus:border-[color:var(--border-default)] transition cursor-pointer appearance-none pr-6"
            style={{ 'background-image': `url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' fill='%2371717a' viewBox='0 0 24 24'%3E%3Cpath d='M7 10l5 5 5-5z'/%3E%3C/svg%3E")`, 'background-repeat': 'no-repeat', 'background-position': 'right 4px center' }}
          >
            <option value="">全部包</option>
            <For each={packages()}>
              {(p) => <option value={p}>{p}</option>}
            </For>
          </select>

          {/* Kind filter */}
          <select
            value={kindFilter()}
            onChange={(e) => setKindFilter(e.currentTarget.value)}
            class="h-7 px-2 rounded-md text-[12px] bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] focus:outline-none focus:border-[color:var(--border-default)] transition cursor-pointer appearance-none pr-6"
            style={{ 'background-image': `url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' fill='%2371717a' viewBox='0 0 24 24'%3E%3Cpath d='M7 10l5 5 5-5z'/%3E%3C/svg%3E")`, 'background-repeat': 'no-repeat', 'background-position': 'right 4px center' }}
          >
            <option value="">全部类型</option>
            <option value="function">函数</option>
            <option value="method">方法</option>
            <option value="constructor">构造函数</option>
            <option value="init">Init</option>
            <option value="type">类型</option>
            <option value="interface">接口</option>
            <option value="enum">枚举</option>
            <option value="const">常量</option>
            <option value="variable">变量</option>
            <option value="module">模块</option>
            <option value="macro">宏</option>
          </select>

          {/* Rebuild (shown when graph has data) */}
          <Show when={(cg.stats()?.nodes ?? 0) > 0}>
            <button
              onClick={() => openBuildModal(true)}
              disabled={cg.building() || cg.loading()}
              class="h-7 px-2.5 rounded-md text-[12px] bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-50 transition flex items-center gap-1.5"
              title="从头重建调用图"
            >
              <Show when={cg.building()} fallback={
                <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
                </svg>
              }>
                <div class="w-3 h-3 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
              </Show>
              重建
            </button>
          </Show>

          {/* Refresh */}
          <button
            onClick={() => cg.refresh()}
            disabled={cg.loading() || cg.building()}
            class="h-7 px-2.5 rounded-md text-[12px] bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-50 transition flex items-center gap-1.5"
          >
            <Show when={cg.loading()} fallback={
              <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
              </svg>
            }>
              <div class="w-3 h-3 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
            </Show>
            刷新
          </button>
        </div>

        {/* Main content: graph + detail panel */}
        <div class="flex-1 flex overflow-hidden">
          {/* Graph area */}
          <div class="flex-1 relative" ref={containerRef}>
            <Show when={filteredNodes().length === 0 && !cg.loading()}>
              <div class="absolute inset-0 flex flex-col items-center justify-center text-center z-10 px-6">
                <Show when={cg.building()} fallback={
                  <>
                    <svg class="w-12 h-12 text-zinc-700 mb-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M13.81 9.06l.28.28a2.69 2.69 0 010 3.81l-5.66 5.66a2.69 2.69 0 01-3.81 0l-.28-.28a2.69 2.69 0 010-3.81l5.66-5.66a2.69 2.69 0 013.81 0zM17.19 9.06l.28.28a2.69 2.69 0 010 3.81l-.28.28" />
                    </svg>
                    <p class="text-[14px] text-zinc-300 font-semibold">暂无调用图数据</p>
                    <p class="text-[12px] text-zinc-500 mt-2 max-w-[280px] leading-relaxed">
                      正在自动构建调用图；也可点击下方按钮立即开始。
                    </p>
                    <button
                      onClick={() => openBuildModal(false)}
                      class="mt-4 h-9 px-5 rounded-lg text-[13px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] transition flex items-center gap-2"
                    >
                      <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M5 3l14 9-14 9V3z" />
                      </svg>
                      立即构建
                    </button>
                  </>
                }>
                  <div class="w-10 h-10 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin mb-4" />
                  <p class="text-[14px] text-zinc-300 font-semibold">正在构建调用图…</p>
                  <p class="text-[12px] text-zinc-500 mt-1.5 max-w-[260px]">
                    正在读取源文件并映射所有符号与关系。
                  </p>
                </Show>
              </div>
            </Show>

            <Show when={cg.loading()}>
              <div class="absolute inset-0 flex items-center justify-center bg-[color:var(--bg-base)]/80 z-10">
                <div class="flex flex-col items-center gap-3">
                  <div class="w-6 h-6 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
                  <p class="text-[12px] text-zinc-500">正在加载调用图…</p>
                </div>
              </div>
            </Show>

            <Show when={cg.building() && filteredNodes().length > 0}>
              <div class="absolute top-3 left-1/2 -translate-x-1/2 z-20 flex items-center gap-2 bg-[color:var(--bg-surface)] border border-[color:var(--border-default)] rounded-full px-3 py-1.5 shadow-lg">
                <div class="w-3 h-3 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin shrink-0" />
                <span class="text-[11px] text-zinc-400">正在重建调用图…</span>
              </div>
            </Show>

            <svg
              ref={svgRef}
              class="callgraph-canvas w-full h-full bg-grid"
              style={{ 'background-color': 'var(--bg-base)' }}
            />

            {/* Legend */}
            <Show when={filteredNodes().length > 0}>
              <div class="absolute bottom-3 left-3 flex items-center gap-3 bg-[color:var(--bg-surface)]/95 backdrop-blur border border-[color:var(--border-subtle)] rounded-lg px-3 py-2.5 text-[11px] text-zinc-400 shadow-lg">
                <span class="flex items-center gap-1.5">
                  <span class="w-5 h-2.5 rounded-sm bg-zinc-600 border border-zinc-500" />
                  direct
                </span>
                <span class="flex items-center gap-1.5">
                  <span class="w-5 h-2.5 rounded-sm bg-orange-500/80 border border-orange-400/60" />
                  dynamic
                </span>
                <span class="flex items-center gap-1.5">
                  <span class="w-5 h-2.5 rounded-sm bg-violet-500/80 border border-violet-400/60" />
                  interface
                </span>
                <span class="flex items-center gap-1.5">
                  <span class="w-5 h-2.5 rounded-sm bg-teal-500/80 border border-teal-400/60" />
                  callback
                </span>
              </div>

              {/* Zoom controls */}
              <div class="absolute bottom-3 right-3 flex flex-col gap-1">
                <button
                  onClick={() => {
                    if (svgRef && zoomBehavior && d3Api) {
                      d3Api.select(svgRef).call(zoomBehavior.scaleBy, 1.3);
                    }
                  }}
                  class="w-7 h-7 rounded-md bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] text-zinc-500 hover:text-zinc-200 hover:border-[color:var(--border-default)] flex items-center justify-center transition"
                  title="放大"
                >
                  <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v16m8-8H4" />
                  </svg>
                </button>
                <button
                  onClick={() => {
                    if (svgRef && zoomBehavior && d3Api) {
                      d3Api.select(svgRef).call(zoomBehavior.scaleBy, 0.7);
                    }
                  }}
                  class="w-7 h-7 rounded-md bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] text-zinc-500 hover:text-zinc-200 hover:border-[color:var(--border-default)] flex items-center justify-center transition"
                  title="缩小"
                >
                  <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M20 12H4" />
                  </svg>
                </button>
                <button
                  onClick={() => {
                    if (svgRef && zoomBehavior && d3Api) {
                      d3Api.select(svgRef).call(zoomBehavior.transform, d3Api.zoomIdentity);
                    }
                  }}
                  class="w-7 h-7 rounded-md bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] text-zinc-500 hover:text-zinc-200 hover:border-[color:var(--border-default)] flex items-center justify-center transition"
                  title="重置视图"
                >
                  <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
                  </svg>
                </button>
              </div>
            </Show>
          </div>

          {/* Detail panel — desktop sidebar */}
          <DetailPanelShell
            class="hidden md:flex w-[320px] shrink-0 border-l border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)]"
            selectedDetail={selectedDetail()}
            detailLoading={detailLoading()}
            onClose={handleResetView}
            onSelectNode={handleSelectNode}
          />
        </div>

        {/* Detail panel — mobile right drawer */}
        <Show when={selectedDetail() !== null || detailLoading()}>
          <div class="md:hidden fixed inset-0 z-50 flex justify-end">
            <div
              class="absolute inset-0 bg-black/60"
              onClick={handleResetView}
              aria-hidden="true"
            />
            <DetailPanelShell
              class="relative w-[min(100vw-2rem,360px)] max-w-[85vw] h-full bg-[color:var(--bg-surface)] shadow-2xl animate-fade-in-right safe-top safe-bottom border-l border-[color:var(--border-subtle)]"
              selectedDetail={selectedDetail()}
              detailLoading={detailLoading()}
              onClose={handleResetView}
              onSelectNode={handleSelectNode}
            />
          </div>
        </Show>
      </div>

      {/* Build Call Graph Modal */}
      <Show when={showBuildModal()}>
        {/* Backdrop */}
        <div
          class="fixed inset-0 z-50 bg-black/60 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={(e) => { if (e.target === e.currentTarget) setShowBuildModal(false); }}
        >
          {/* Dialog */}
          <div class="w-full max-w-[440px] bg-[color:var(--bg-surface)] border border-[color:var(--border-default)] rounded-2xl shadow-[0_24px_64px_rgba(0,0,0,0.6)] flex flex-col overflow-hidden">

            {/* Header */}
            <div class="px-6 pt-6 pb-4 border-b border-[color:var(--border-subtle)]">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h2 class="text-[16px] font-semibold text-zinc-100">
                    {modalIsRebuild() ? '重建 Call Graph' : '构建 Call Graph'}
                  </h2>
                  <p class="text-[12px] text-zinc-500 mt-1 leading-relaxed">
                    {modalIsRebuild()
                      ? '清空现有图数据，使用 tree-sitter 静态分析重新扫描整个代码库。'
                      : '使用 tree-sitter（gotreesitter）静态分析代码库，提取符号与调用关系。'}
                  </p>
                </div>
                <button
                  onClick={() => setShowBuildModal(false)}
                  class="w-7 h-7 rounded-lg flex items-center justify-center text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-elevated)] transition shrink-0 mt-0.5"
                >
                  <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                  </svg>
                </button>
              </div>
            </div>

            {/* Info */}
            <div class="px-6 py-5 text-[13px] text-zinc-400 leading-relaxed">
              构建过程在本地完成，无需 LLM。支持 Go、Python、TypeScript/JavaScript 等 tree-sitter 可识别的语言。
            </div>

            {/* Footer */}
            <div class="px-6 py-4 border-t border-[color:var(--border-subtle)] flex items-center justify-end gap-3">
              <button
                onClick={() => setShowBuildModal(false)}
                class="h-9 px-4 rounded-lg text-[13px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-elevated)] transition"
              >
                取消
              </button>
              <button
                onClick={handleConfirmBuild}
                class="h-9 px-5 rounded-lg text-[13px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] disabled:opacity-50 disabled:cursor-not-allowed transition flex items-center gap-2"
              >
                <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M5 3l14 9-14 9V3z" />
                </svg>
                {modalIsRebuild() ? '重建' : '构建 Call Graph'}
              </button>
            </div>
          </div>
        </div>
      </Show>
    </div>
  );
}