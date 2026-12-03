package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
)

// CallGraphTool lets the agent read and query the call graph store.
type CallGraphTool struct {
	Semantic semantic.API
	Store    *callgraph.Store
}

func NewCallGraphTool(sem semantic.API, legacy *callgraph.Store) CallGraphTool {
	return CallGraphTool{Semantic: sem, Store: legacy}
}

func (CallGraphTool) ID() string { return "callgraph" }

const validNodeKindList = "function, method, constructor, init, type, interface, enum, const, variable, module, macro"
const validCallTypeList = "direct, dynamic, interface, callback, async, implements, extends, overrides, instantiates, contains, aliases, imports, uses, reads, writes, decorates, throws"

// maxCallGraphBatchSize bounds add_nodes_batch the same way search/lookup
// clamp their limit to 100 — each node is written with its own UpsertNode
// call, so an unbounded batch means an unbounded number of writes.
const maxCallGraphBatchSize = 100

func (CallGraphTool) Description() string {
	return `查询代码符号索引和调用关系图谱（非文档/笔记搜索，那是 doc_retrieve 的职责）。通过符号名/签名搜索代码函数→用 search/lookup/explore；查调用链→用 callers/callees/reachable；查包依赖→用 architecture。详细 action 说明见 Parameters。`
}

func (t CallGraphTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
				"type": "object",
				"required": ["action", "directory"],
				"properties": {
					"action": {
						"type": "string",
						"description": "以下之一：stats、lookup、search、explore、module、refs、accesses、implementations、unreferenced、architecture、api_misuse、unused_deps、go_diagnostics、neighbors、nodes、edges、callees、callers、reachable、sync_changed、check_changed、sync_file、upsert_node、add_edge、add_nodes_batch、add_edges_batch、delete_nodes_by_file、clear\n\nsearch/lookup/explore：搜索代码符号（函数/方法/类型名），不是搜索文档内容。\nexplore：一次性搜索+callers+callees，替代 search→callers→callees 的多步调用。\nsync_changed：增量更新索引到与磁盘一致（只处理变化的文件；write/edit/bash 修改会自动同步，无需调用）。check_changed：仅报告过期文件，不做写入。"
					},
					"directory": {
						"type": "string",
						"description": "项目目录（通常是工作目录）"
					},
					"file_path": {
						"type": "string",
						"description": "用于 delete_nodes_by_file 的文件路径（相对于 directory）——删除属于此文件的所有节点和边"
					},
											"node_id": {
							"type": "integer",
							"description": "节点 ID（先用 search/lookup 获取）。需要它的 action：callees、callers、reachable、refs、accesses、implementations、edges"
						},
					"package": {
						"type": "string",
						"description": "用于 nodes 查询的包过滤器"
					},
					"kind": {
						"type": "string",
						"description": "用于 nodes 查询的节点类型过滤器。可调用：function、method、constructor、init。结构性：type、interface、enum。值类型：const、variable。组织型：module、macro。"
					},
					"query": {
						"type": "string",
						"description": "search/lookup/explore 时的代码符号查询：匹配函数名、方法名、类型名、签名（不区分大小写的子串）。注意：这是搜索代码符号，不是搜索文档内容（文档搜索请用 doc_retrieve）。"
					},
					"limit": {
						"type": "integer",
						"description": "search/lookup 最大结果数（默认 20，最大 100）"
					},
					"file": {
						"type": "string",
						"description": "search 时可选文件路径过滤"
					},
											"max_depth": {
							"type": "integer",
							"description": "reachable 最大深度（默认 5，最大 10）"
						},
						"depth": {
							"type": "integer",
							"description": "neighbors 的展开深度（默认 1，最大 3）。1=直接邻居，2=邻居的邻居"
						},
					"node": {
						"type": "object",
						"description": "用于 upsert_node 操作的节点数据",
						"properties": {
							"package": {"type": "string"},
							"symbol": {"type": "string"},
							"filePath": {"type": "string"},
							"line": {"type": "integer"},
							"kind": {"type": "string"},
							"signature": {"type": "string"},
							"doc": {"type": "string", "description": "必填：此函数做什么、与其他节点的关系以及为什么存在。包含：(1) 功能——简洁的行为摘要，(2) 关系——调用者/被调用者和数据流，(3) 存在原因——架构目的。不要留空。"}
						}
					},
					"edge": {
						"type": "object",
						"description": "用于 add_edge 操作的边数据",
						"properties": {
							"callerId": {"type": "integer"},
							"calleeId": {"type": "integer"},
							"callType": {"type": "string", "description": "关系类型。调用型：direct、dynamic、interface、callback、async。结构型：implements、extends、overrides、instantiates、contains、aliases。依赖型：imports、uses、reads、writes、decorates、throws。"}
						}
					},
					"nodes": {
						"type": "array",
						"description": "用于 add_nodes_batch 的节点数组",
						"items": {
							"type": "object",
							"properties": {
								"package": {"type": "string"},
								"symbol": {"type": "string"},
								"filePath": {"type": "string"},
								"line": {"type": "integer"},
								"kind": {"type": "string"},
								"signature": {"type": "string"},
								"doc": {"type": "string", "description": "必填：此函数做什么、与其他节点的关系以及为什么存在。不要留空。"}
							}
						}
					},
					"edges": {
						"type": "array",
						"description": "用于 add_edges_batch 的边数组",
						"items": {
							"type": "object",
							"properties": {
								"callerId": {"type": "integer"},
								"calleeId": {"type": "integer"},
								"callType": {"type": "string", "description": "关系类型。调用型：direct、dynamic、interface、callback、async。结构型：implements、extends、overrides、instantiates、contains、aliases。依赖型：imports、uses、reads、writes、decorates、throws。"}
							}
						}
					}
				}
			}`)
}

func (t CallGraphTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Semantic == nil && t.Store == nil {
		return Result{Title: "CallGraph", Output: "调用图存储不可用。"}, nil
	}

	var params struct {
		Action    string    `json:"action"`
		Directory string    `json:"directory"`
		FilePath  string    `json:"file_path"`
		File      string    `json:"file"`
		NodeID    flexInt64 `json:"node_id"`
		Package   string    `json:"package"`
		Kind      string    `json:"kind"`
		Query     string    `json:"query"`
		Limit     flexInt   `json:"limit"`
		Depth     flexInt   `json:"depth"`
		MaxDepth  flexInt   `json:"max_depth"`
		Node      *struct {
			Package   string  `json:"package"`
			Symbol    string  `json:"symbol"`
			FilePath  string  `json:"filePath"`
			Line      flexInt `json:"line"`
			Kind      string  `json:"kind"`
			Signature string  `json:"signature"`
			Doc       string  `json:"doc"`
		} `json:"node"`
		Edge *struct {
			CallerID flexInt64 `json:"callerId"`
			CalleeID flexInt64 `json:"calleeId"`
			CallType string    `json:"callType"`
		} `json:"edge"`
		Nodes []struct {
			Package   string  `json:"package"`
			Symbol    string  `json:"symbol"`
			FilePath  string  `json:"filePath"`
			Line      flexInt `json:"line"`
			Kind      string  `json:"kind"`
			Signature string  `json:"signature"`
			Doc       string  `json:"doc"`
		} `json:"nodes"`
		Edges []struct {
			CallerID flexInt64 `json:"callerId"`
			CalleeID flexInt64 `json:"calleeId"`
			CallType string    `json:"callType"`
		} `json:"edges"`
	}

	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse callgraph args: %w", err)
	}

	dir := params.Directory
	if dir == "" {
		dir = tctx.SessionDir
	}

	slog.Debug("callgraph tool invoked", "action", params.Action, "directory", dir)

	limit := int(params.Limit)
	depth := int(params.Depth)
	maxDepth := int(params.MaxDepth)
	nodeID := int64(params.NodeID)

	switch params.Action {
	case "stats":
		return t.stats(ctx, dir)
	case "lookup":
		return t.lookup(ctx, dir, params.Query, limit, params.File, params.Package, params.Kind)
	case "search":
		return t.search(ctx, dir, params.Query, limit, params.File, params.Package, params.Kind, false)
	case "explore":
		return t.explore(ctx, dir, params.Query, limit, depth)
	case "module":
		return t.module(ctx, dir, params.Query, limit)
	case "refs":
		return t.refs(ctx, dir, nodeID, limit)
	case "accesses":
		return t.accesses(ctx, dir, nodeID, limit)
	case "architecture":
		return t.architecture(ctx, dir)
	case "api_misuse":
		return t.apiMisuse(ctx, dir, limit)
	case "unused_deps":
		return t.unusedDeps(ctx, dir)
	case "go_diagnostics":
		return t.goDiagnostics(ctx, dir, limit)
	case "implementations":
		return t.implementations(ctx, dir, nodeID, params.Query)
	case "unreferenced":
		return t.unreferenced(ctx, dir, params.Kind, limit)
	case "neighbors":
		return t.neighbors(ctx, dir, params.Query, limit, depth)
	case "nodes":
		return t.nodes(ctx, dir, params.Package, params.Kind)
	case "edges":
		return t.edges(ctx, dir, nodeID, params.Package)
	case "callees":
		return t.callees(ctx, dir, nodeID)
	case "callers":
		return t.callers(ctx, dir, nodeID)
	case "reachable":
		return t.reachable(ctx, dir, nodeID, maxDepth)
	case "sync_file":
		return t.syncFile(ctx, dir, params.FilePath, tctx)
	case "sync_changed":
		return t.syncChanged(ctx, dir)
	case "check_changed":
		return t.checkChanged(ctx, dir)
	case "upsert_node":
		return t.upsertNode(dir, params.Node)
	case "add_edge":
		return t.addEdge(dir, params.Edge)
	case "add_nodes_batch":
		return t.addNodesBatch(dir, params.Nodes)
	case "add_edges_batch":
		return t.addEdgesBatch(dir, params.Edges)
	case "delete_nodes_by_file":
		return t.deleteNodesByFile(ctx, dir, params.FilePath)
	case "clear":
		return t.clear(dir)
	default:
		return Result{Title: "CallGraph", Output: fmt.Sprintf("未知操作：%s", params.Action)}, nil
	}
}

func formatDoc(doc string) string {
	if doc == "" {
		return ""
	}
	return "\n    " + strings.ReplaceAll(doc, "\n", "\n    ")
}

func limitCallgraphOutput(s string) string {
	return LimitToolOutputForTool("callgraph", s)
}

func (t CallGraphTool) requireLegacyStore() (*callgraph.Store, error) {
	if t.Store == nil {
		return nil, fmt.Errorf("callgraph legacy store unavailable")
	}
	return t.Store, nil
}

func (t CallGraphTool) stats(ctx context.Context, dir string) (Result, error) {
	if t.Semantic != nil {
		st, err := t.Semantic.Stats(ctx, dir)
		if err != nil {
			return Result{}, err
		}
		partial := ""
		if st.Partial {
			partial = "\n- 调用边：构建中（callers/callees 可能不完整）"
		}
		out := fmt.Sprintf("%s 的调用图统计：\n- 符号：%d\n- 导入：%d\n- 调用边：%d%s", dir, st.Symbols, st.Imports, st.Calls, partial)
		return Result{Title: "CallGraph 统计", Output: limitCallgraphOutput(out)}, nil
	}
	if t.Store == nil {
		return Result{Title: "CallGraph 统计", Output: "无数据。"}, nil
	}
	nodes, edges, err := t.Store.Stats(dir)
	if err != nil {
		return Result{}, err
	}
	out := fmt.Sprintf("%s 的调用图统计：\n- 节点：%d\n- 边：%d", dir, nodes, edges)
	return Result{Title: "CallGraph 统计", Output: limitCallgraphOutput(out)}, nil
}

func formatSymbolLine(id int64, pkg, name, file string, line int, kind, sig, doc string, docMax int) string {
	if sig != "" {
		sig = " " + sig
	}
	lineOut := fmt.Sprintf("[%d] %s.%s (%s:%d) %s%s", id, pkg, name, file, line, kind, sig)
	if doc != "" && docMax > 0 {
		if len(doc) > docMax {
			doc = doc[:docMax] + "..."
		}
		lineOut += formatDoc(doc)
	}
	return lineOut
}

// formatSymbolCompact produces a single-line representation with score and
// in/out degree when available (C1: remove start_byte/end_byte/created_at/updated_at).
func formatSymbolCompact(h semantic.SymbolHit) string {
	var score string
	if h.Score != 0 {
		score = fmt.Sprintf(" [score=%.2f]", h.Score)
	}
	lang := ""
	if h.Language != "" {
		lang = " " + h.Language
	}
	sig := h.Signature
	if sig != "" {
		sig = " " + sig
	}
	degree := ""
	if h.CallersCount > 0 || h.CalleesCount > 0 {
		degree = fmt.Sprintf(" [in=%d out=%d]", h.CallersCount, h.CalleesCount)
	}
	doc := h.Doc
	if doc != "" {
		if len(doc) > 80 {
			doc = doc[:80] + "..."
		}
		doc = formatDoc(doc)
	}
	return fmt.Sprintf("[%d] %s.%s (%s:%d) %s%s%s%s%s%s", h.ID, h.Package, h.Name, h.FilePath, h.Line, h.Kind, lang, sig, score, degree, doc)
}

func (t CallGraphTool) nodes(ctx context.Context, dir, pkg, kind string) (Result, error) {
	_ = ctx
	if pkg == "" && kind == "" {
		return Result{Title: "CallGraph", Output: "nodes 需要 package 或 kind 过滤，禁止全量 dump。"}, nil
	}
	if t.Store == nil {
		return Result{Title: "CallGraph 节点", Output: "未找到节点。"}, nil
	}
	nodes, err := t.Store.ListNodesByDirectory(dir, pkg, callgraph.NodeKind(kind))
	if err != nil {
		return Result{}, err
	}
	var lines []string
	for _, n := range nodes {
		lines = append(lines, formatSymbolLine(n.ID, n.Package, n.Symbol, n.FilePath, n.Line, string(n.Kind), n.Signature, n.Doc, 80))
	}
	if len(lines) == 0 {
		return Result{Title: "CallGraph 节点", Output: "未找到节点。"}, nil
	}
	return Result{Title: "CallGraph 节点", Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

func (t CallGraphTool) edges(ctx context.Context, dir string, nodeID int64, pkg string) (Result, error) {
	_ = ctx
	if nodeID == 0 && pkg == "" {
		return Result{Title: "CallGraph", Output: "edges 需要 node_id 或 package 过滤；请改用 callers/callees。"}, nil
	}
	// D2: for semantic store, use SQL JOIN instead of full-table-load.
	if t.Semantic != nil {
		return t.edgesSemantic(ctx, dir, nodeID, pkg)
	}
	if t.Store == nil {
		return Result{Title: "CallGraph 边", Output: "未找到边。"}, nil
	}
	// Legacy fallback: still loads all edges (the legacy store has no JOIN-friendly schema).
	edges, err := t.Store.ListEdgesByDirectory(dir)
	if err != nil {
		return Result{}, err
	}
	nodes, err := t.Store.ListNodesByDirectory(dir, pkg, "")
	if err != nil {
		return Result{}, err
	}
	nodeMap := make(map[int64]callgraph.CallNode, len(nodes))
	for _, n := range nodes {
		nodeMap[n.ID] = n
	}
	var lines []string
	for _, e := range edges {
		if nodeID != 0 && e.CallerID != nodeID && e.CalleeID != nodeID {
			continue
		}
		caller, callerOK := nodeMap[e.CallerID]
		callee, calleeOK := nodeMap[e.CalleeID]
		if !callerOK || !calleeOK {
			continue
		}
		if pkg != "" && caller.Package != pkg && callee.Package != pkg {
			continue
		}
		lines = append(lines, fmt.Sprintf("[%d] %s.%s → %s.%s (%s)", e.ID, caller.Package, caller.Symbol, callee.Package, callee.Symbol, e.CallType))
		if len(lines) >= 50 {
			break
		}
	}
	if len(lines) == 0 {
		return Result{Title: "CallGraph 边", Output: "未找到边。"}, nil
	}
	return Result{Title: "CallGraph 边", Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

// edgesSemantic uses SQL JOINs to find edges without loading all data (D2).
func (t CallGraphTool) edgesSemantic(ctx context.Context, dir string, nodeID int64, pkg string) (Result, error) {
	var lines []string
	if nodeID != 0 {
		// Get callers and callees for this specific node.
		callers, err := t.Semantic.Callers(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, 50)
		if err == nil {
			for _, r := range callers {
				c := r.Caller
				lines = append(lines, fmt.Sprintf("  ← [%d] %s.%s (%s:%d) [%s]", c.ID, c.Package, c.Name, c.FilePath, c.Line, r.CallType))
			}
		}
		callees, err := t.Semantic.Callees(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, 50)
		if err == nil {
			for _, r := range callees {
				c := r.Callee
				lines = append(lines, fmt.Sprintf("  → [%d] %s.%s (%s:%d) [%s]", c.ID, c.Package, c.Name, c.FilePath, c.Line, r.CallType))
			}
		}
	} else if pkg != "" {
		// D2: for package filter, search symbols in the package and get their edges.
		hits, err := t.Semantic.Search(ctx, semantic.Query{
			Directory: dir, Package: pkg, Limit: 30,
		})
		if err == nil {
			for _, h := range hits {
				ref := semantic.SymbolRef{ID: h.ID, Directory: dir}
				callers, _ := t.Semantic.Callers(ctx, ref, 5)
				callees, _ := t.Semantic.Callees(ctx, ref, 5)
				for _, r := range callers {
					c := r.Caller
					lines = append(lines, fmt.Sprintf("[%d] %s.%s → %s.%s (%s)", r.ID, c.Package, c.Name, h.Package, h.Name, r.CallType))
				}
				for _, r := range callees {
					cl := r.Callee
					lines = append(lines, fmt.Sprintf("[%d] %s.%s → %s.%s (%s)", r.ID, h.Package, h.Name, cl.Package, cl.Name, r.CallType))
				}
				if len(lines) >= 50 {
					break
				}
			}
		}
	}
	if len(lines) == 0 {
		return Result{Title: "CallGraph 边", Output: "未找到边。"}, nil
	}
	return Result{Title: "CallGraph 边", Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

// resyncStale catches the index up once when a query returns nothing while the
// index is behind the source tree — a file added since the last build otherwise
// reads as "no such symbol" forever. Callers retry their query a single time.
func (t CallGraphTool) resyncStale(ctx context.Context, dir string) bool {
	if t.Semantic == nil {
		return false
	}
	report, err := t.Semantic.DetectChanged(ctx, dir)
	if err != nil || report == nil || !report.Changed() {
		return false
	}
	if _, err := t.Semantic.SyncChanged(ctx, dir); err != nil {
		return false
	}
	return true
}

func (t CallGraphTool) semCallEdges(ctx context.Context, ref semantic.SymbolRef, callers bool) ([]semantic.CallEdgeHit, error) {
	if t.Semantic != nil {
		if callers {
			return t.Semantic.Callers(ctx, ref, 50)
		}
		return t.Semantic.Callees(ctx, ref, 50)
	}
	if t.Store == nil {
		return nil, nil
	}
	if callers {
		res, err := t.Store.CallersOf(ref.ID)
		if err != nil {
			return nil, err
		}
		out := make([]semantic.CallEdgeHit, len(res))
		for i, r := range res {
			out[i] = semantic.CallEdgeHit{
				ID: r.Edge.ID, CallType: r.Edge.CallType,
				Caller: semantic.SymbolHit{ID: r.Caller.ID, Package: r.Caller.Package, Name: r.Caller.Symbol, FilePath: r.Caller.FilePath, Line: r.Caller.Line},
			}
		}
		return out, nil
	}
	res, err := t.Store.CalleesOf(ref.ID)
	if err != nil {
		return nil, err
	}
	out := make([]semantic.CallEdgeHit, len(res))
	for i, r := range res {
		out[i] = semantic.CallEdgeHit{
			ID: r.Edge.ID, CallType: r.Edge.CallType,
			Callee: semantic.SymbolHit{ID: r.Callee.ID, Package: r.Callee.Package, Name: r.Callee.Symbol, FilePath: r.Callee.FilePath, Line: r.Callee.Line},
		}
	}
	return out, nil
}

func (t CallGraphTool) callees(ctx context.Context, dir string, nodeID int64) (Result, error) {
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "callees 查询需要 node_id 参数。"}, nil
	}
	results, err := t.semCallEdges(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, false)
	if err != nil {
		return Result{}, err
	}
	if len(results) == 0 && t.resyncStale(ctx, dir) {
		results, err = t.semCallEdges(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, false)
		if err != nil {
			return Result{}, err
		}
	}
	if len(results) == 0 {
		return Result{Title: "CallGraph 被调用者", Output: "未找到被调用者。"}, nil
	}
	var lines []string
	for _, r := range results {
		c := r.Callee
		lines = append(lines, fmt.Sprintf("  → [%d] %s.%s (%s:%d) [%s]", c.ID, c.Package, c.Name, c.FilePath, c.Line, r.CallType))
	}
	return Result{Title: fmt.Sprintf("node %d 的被调用者", nodeID), Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

func (t CallGraphTool) callers(ctx context.Context, dir string, nodeID int64) (Result, error) {
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "callers 查询需要 node_id 参数。"}, nil
	}
	results, err := t.semCallEdges(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, true)
	if err != nil {
		return Result{}, err
	}
	if len(results) == 0 && t.resyncStale(ctx, dir) {
		results, err = t.semCallEdges(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, true)
		if err != nil {
			return Result{}, err
		}
	}
	if len(results) == 0 {
		return Result{Title: "CallGraph 调用者", Output: "未找到调用者。"}, nil
	}
	var lines []string
	for _, r := range results {
		c := r.Caller
		lines = append(lines, fmt.Sprintf("  ← [%d] %s.%s (%s:%d) [%s]", c.ID, c.Package, c.Name, c.FilePath, c.Line, r.CallType))
	}
	return Result{Title: fmt.Sprintf("node %d 的调用者", nodeID), Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

func (t CallGraphTool) reachable(ctx context.Context, dir string, nodeID int64, maxDepth int) (Result, error) {
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "reachable 查询需要 node_id 参数。"}, nil
	}
	if maxDepth <= 0 {
		maxDepth = 5
	}
	if maxDepth > 10 {
		maxDepth = 10
	}

	// The semantic index is the accurate graph: scope-resolved edges plus
	// interface relationships, so a dispatched call keeps the chain going. The
	// legacy store is only a fallback for workspaces with no semantic index.
	if t.Semantic != nil {
		hits, err := t.Semantic.Reachable(ctx, dir, nodeID, maxDepth)
		if err == nil {
			if len(hits) == 0 {
				return Result{Title: "CallGraph 可达节点", Output: "未找到可达节点。"}, nil
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "自该符号可达 %d 个符号（按跳数分组）：\n", len(hits))
			depth := 0
			for _, h := range hits {
				if h.Depth != depth {
					depth = h.Depth
					fmt.Fprintf(&sb, "\n跳数 %d:\n", depth)
				}
				// C2: show via edge info when available.
				via := ""
				if h.ViaCallerID != 0 {
					via = fmt.Sprintf(" via [%d] (%s)", h.ViaCallerID, h.ViaCallType)
				}
				fmt.Fprintf(&sb, "  [%d] %s.%s (%s:%d)%s\n",
					h.Symbol.ID, h.Symbol.Package, h.Symbol.Name, h.Symbol.FilePath, h.Symbol.Line, via)
			}
			sb.WriteString("\n注意：反射、未能结构匹配的接口分派与工作区外调用不在图中。\n")
			return Result{Title: "CallGraph 可达节点", Output: limitCallgraphOutput(sb.String())}, nil
		}
		slog.Warn("semantic reachable failed, falling back to legacy store", "err", err)
	}

	if t.Store == nil {
		return Result{Title: "CallGraph 可达节点", Output: "未找到可达节点。"}, nil
	}
	nodes, err := t.Store.ReachableFrom(nodeID, maxDepth)
	if err != nil {
		return Result{}, err
	}
	var lines []string
	for _, n := range nodes {
		lines = append(lines, fmt.Sprintf("  [%d] %s.%s (%s:%d)", n.ID, n.Package, n.Symbol, n.FilePath, n.Line))
	}
	if len(lines) == 0 {
		return Result{Title: "CallGraph 可达节点", Output: "未找到可达节点。"}, nil
	}
	return Result{Title: "CallGraph 可达节点", Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

func (t CallGraphTool) lookup(ctx context.Context, dir, query string, limit int, file, pkg, kind string) (Result, error) {
	return t.search(ctx, dir, query, limit, file, pkg, kind, true)
}

func (t CallGraphTool) search(ctx context.Context, dir, query string, limit int, file, pkg, kind string, compact bool) (Result, error) {
	if query == "" {
		return Result{Title: "CallGraph", Output: "search 操作需要 query 参数。"}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	q := semantic.Query{
		Directory: dir, Text: query, File: file, Package: pkg,
		Kind: callgraph.NodeKind(kind), Limit: limit, Compact: compact,
	}
	var hits []semantic.SymbolHit
	var err error
	if compact && t.Semantic != nil {
		hits, err = t.Semantic.Lookup(ctx, q)
	} else if t.Semantic != nil {
		hits, err = t.Semantic.Search(ctx, q)
	} else if t.Store != nil {
		nodes, serr := t.Store.SearchNodes(dir, query, limit)
		if serr != nil {
			return Result{}, serr
		}
		for _, n := range nodes {
			hits = append(hits, semantic.SymbolHit{
				ID: n.ID, Package: n.Package, Name: n.Symbol, FilePath: n.FilePath, Line: n.Line,
				Kind: n.Kind, Signature: n.Signature, Doc: n.Doc,
			})
		}
	}
	if err != nil {
		return Result{}, err
	}
	if len(hits) == 0 && t.Semantic != nil && t.resyncStale(ctx, dir) {
		if compact {
			hits, err = t.Semantic.Lookup(ctx, q)
		} else {
			hits, err = t.Semantic.Search(ctx, q)
		}
		if err != nil {
			return Result{}, err
		}
	}
	if len(hits) == 0 {
		return Result{Title: "CallGraph 搜索", Output: fmt.Sprintf("未找到 %q 的结果。", query)}, nil
	}
	var lines []string
	for _, n := range hits {
		lines = append(lines, formatSymbolCompact(n))
	}
	action := "搜索"
	if compact {
		action = "Lookup"
	}
	return Result{Title: fmt.Sprintf("CallGraph %s：%q（%d 个结果）", action, query, len(hits)), Output: limitCallgraphOutput(strings.Join(lines, "\n"))}, nil
}

func (t CallGraphTool) neighbors(ctx context.Context, dir, query string, limit, depth int) (Result, error) {
	if query == "" {
		return Result{Title: "CallGraph", Output: "neighbors 需要 query 参数。"}, nil
	}
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	if limit <= 0 {
		limit = 10
	}
	if depth <= 0 {
		depth = 1
	}
	res, err := t.Semantic.Neighbors(ctx, semantic.Query{
		Directory: dir, Text: query, Limit: limit,
	}, depth)
	if err != nil {
		return Result{}, err
	}
	if res == nil {
		return Result{Title: "CallGraph Neighbors", Output: fmt.Sprintf("未找到 %q 的符号。", query)}, nil
	}
	var b strings.Builder
	s := res.Symbol
	fmt.Fprintf(&b, "[%d] %s.%s (%s:%d) %s\n", s.ID, s.Package, s.Name, s.FilePath, s.Line, s.Kind)
	if res.Partial {
		b.WriteString("（调用边可能仍在构建中）\n")
	}
	if len(res.Callers) > 0 {
		b.WriteString("callers:\n")
		for _, e := range res.Callers {
			c := e.Caller
			fmt.Fprintf(&b, "  ← [%d] %s.%s (%s:%d)\n", c.ID, c.Package, c.Name, c.FilePath, c.Line)
		}
	}
	if len(res.Callees) > 0 {
		b.WriteString("callees:\n")
		for _, e := range res.Callees {
			c := e.Callee
			fmt.Fprintf(&b, "  → [%d] %s.%s (%s:%d)\n", c.ID, c.Package, c.Name, c.FilePath, c.Line)
		}
	}
	return Result{Title: "CallGraph Neighbors", Output: limitCallgraphOutput(b.String())}, nil
}

// explore (D1) performs search + callers + callees in a single call.
func (t CallGraphTool) explore(ctx context.Context, dir, query string, limit, depth int) (Result, error) {
	if query == "" {
		return Result{Title: "CallGraph", Output: "explore 操作需要 query 参数。"}, nil
	}
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	if limit <= 0 {
		limit = 5
	}
	if depth <= 0 {
		depth = 5
	}
	results, err := t.Semantic.Explore(ctx, semantic.Query{
		Directory: dir, Text: query, Limit: limit,
	}, depth, depth)
	if err != nil {
		return Result{}, err
	}
	if len(results) == 0 && t.resyncStale(ctx, dir) {
		results, err = t.Semantic.Explore(ctx, semantic.Query{
			Directory: dir, Text: query, Limit: limit,
		}, depth, depth)
		if err != nil {
			return Result{}, err
		}
	}
	if len(results) == 0 {
		return Result{Title: "CallGraph Explore", Output: fmt.Sprintf("未找到 %q 的结果。", query)}, nil
	}
	var sb strings.Builder
	for i, r := range results {
		if i > 0 {
			sb.WriteString("\n---\n")
		}
		s := r.Symbol
		fmt.Fprintf(&sb, "[%d] %s.%s (%s:%d) %s", s.ID, s.Package, s.Name, s.FilePath, s.Line, s.Kind)
		if s.Language != "" {
			fmt.Fprintf(&sb, " %s", s.Language)
		}
		if r.Score != 0 {
			fmt.Fprintf(&sb, " [score=%.2f]", r.Score)
		}
		sb.WriteString("\n")
		if s.Doc != "" {
			doc := s.Doc
			if len(doc) > 120 {
				doc = doc[:120] + "..."
			}
			fmt.Fprintf(&sb, "  %s\n", doc)
		}
		if len(r.Callers) > 0 {
			fmt.Fprintf(&sb, "  callers (%d):\n", len(r.Callers))
			for _, c := range r.Callers {
				cr := c.Caller
				fmt.Fprintf(&sb, "    ← [%d] %s.%s (%s:%d)\n", cr.ID, cr.Package, cr.Name, cr.FilePath, cr.Line)
			}
		}
		if len(r.Callees) > 0 {
			fmt.Fprintf(&sb, "  callees (%d):\n", len(r.Callees))
			for _, c := range r.Callees {
				cl := c.Callee
				fmt.Fprintf(&sb, "    → [%d] %s.%s (%s:%d)\n", cl.ID, cl.Package, cl.Name, cl.FilePath, cl.Line)
			}
		}
	}
	return Result{Title: fmt.Sprintf("CallGraph Explore：%q（%d 个结果）", query, len(results)), Output: limitCallgraphOutput(sb.String())}, nil
}

func (t CallGraphTool) upsertNode(dir string, node *struct {
	Package   string  `json:"package"`
	Symbol    string  `json:"symbol"`
	FilePath  string  `json:"filePath"`
	Line      flexInt `json:"line"`
	Kind      string  `json:"kind"`
	Signature string  `json:"signature"`
	Doc       string  `json:"doc"`
}) (Result, error) {
	if node == nil {
		return Result{Title: "CallGraph", Output: "upsert_node 操作需要 node 数据。"}, nil
	}
	store, err := t.requireLegacyStore()
	if err != nil {
		return Result{Title: "CallGraph", Output: err.Error()}, nil
	}
	kind := callgraph.NodeKind(node.Kind)
	if !callgraph.ValidNodeKind(kind) {
		return Result{Title: "CallGraph", Output: fmt.Sprintf("无效的节点类型 %q；有效值："+validNodeKindList, node.Kind)}, nil
	}
	n := callgraph.CallNode{
		Directory: dir,
		Package:   node.Package,
		Symbol:    node.Symbol,
		FilePath:  node.FilePath,
		Line:      int(node.Line),
		Kind:      kind,
		Signature: node.Signature,
		Doc:       node.Doc,
	}
	result, err := store.UpsertNode(n)
	if err != nil {
		return Result{}, fmt.Errorf("upsert call node: %w", err)
	}
	var output string
	if result.Doc != "" {
		output = fmt.Sprintf("节点 [%d] %s.%s\n  文档：%s", result.ID, result.Package, result.Symbol, result.Doc)
	} else {
		output = fmt.Sprintf("节点 [%d] %s.%s（无文档）", result.ID, result.Package, result.Symbol)
	}
	return Result{Title: "CallGraph 节点已更新", Output: output}, nil
}

func (t CallGraphTool) addEdge(dir string, edge *struct {
	CallerID flexInt64 `json:"callerId"`
	CalleeID flexInt64 `json:"calleeId"`
	CallType string    `json:"callType"`
}) (Result, error) {
	if edge == nil {
		return Result{Title: "CallGraph", Output: "add_edge 操作需要 edge 数据。"}, nil
	}
	store, err := t.requireLegacyStore()
	if err != nil {
		return Result{Title: "CallGraph", Output: err.Error()}, nil
	}
	ct := callgraph.CallType(edge.CallType)
	if !callgraph.ValidCallType(ct) {
		return Result{Title: "CallGraph", Output: fmt.Sprintf("无效的调用类型 %q；有效值："+validCallTypeList, edge.CallType)}, nil
	}
	e := callgraph.CallEdge{
		Directory: dir,
		CallerID:  int64(edge.CallerID),
		CalleeID:  int64(edge.CalleeID),
		CallType:  ct,
	}
	result, err := store.AddEdge(e)
	if err != nil {
		return Result{}, fmt.Errorf("add call edge: %w", err)
	}
	return Result{Title: "CallGraph 边已添加", Output: fmt.Sprintf("边 [%d] %d → %d (%s)", result.ID, result.CallerID, result.CalleeID, result.CallType)}, nil
}

func (t CallGraphTool) addNodesBatch(dir string, nodes []struct {
	Package   string  `json:"package"`
	Symbol    string  `json:"symbol"`
	FilePath  string  `json:"filePath"`
	Line      flexInt `json:"line"`
	Kind      string  `json:"kind"`
	Signature string  `json:"signature"`
	Doc       string  `json:"doc"`
}) (Result, error) {
	if len(nodes) == 0 {
		return Result{Title: "CallGraph", Output: "未提供节点。"}, nil
	}
	if len(nodes) > maxCallGraphBatchSize {
		return Result{Title: "CallGraph", Output: fmt.Sprintf("add_nodes_batch 一次最多 %d 个节点，收到 %d 个；请分批调用。", maxCallGraphBatchSize, len(nodes))}, nil
	}
	store, err := t.requireLegacyStore()
	if err != nil {
		return Result{Title: "CallGraph", Output: err.Error()}, nil
	}
	var results []callgraph.CallNode
	for _, node := range nodes {
		kind := callgraph.NodeKind(node.Kind)
		if !callgraph.ValidNodeKind(kind) {
			return Result{Title: "CallGraph", Output: fmt.Sprintf("节点 %s.%s 的类型 %q 无效；有效值："+validNodeKindList, node.Package, node.Symbol, node.Kind)}, nil
		}
		n := callgraph.CallNode{
			Directory: dir,
			Package:   node.Package,
			Symbol:    node.Symbol,
			FilePath:  node.FilePath,
			Line:      int(node.Line),
			Kind:      kind,
			Signature: node.Signature,
			Doc:       node.Doc,
		}
		result, err := store.UpsertNode(n)
		if err != nil {
			return Result{}, fmt.Errorf("upsert call node %s.%s: %w", n.Package, n.Symbol, err)
		}
		results = append(results, *result)
	}
	var lines []string
	for _, r := range results {
		if r.Doc != "" {
			lines = append(lines, fmt.Sprintf("[%d] %s.%s\n    文档：%s", r.ID, r.Package, r.Symbol, r.Doc))
		} else {
			lines = append(lines, fmt.Sprintf("[%d] %s.%s（无文档）", r.ID, r.Package, r.Symbol))
		}
	}
	return Result{Title: fmt.Sprintf("CallGraph：%d 个节点已更新", len(results)), Output: strings.Join(lines, "\n")}, nil
}

func (t CallGraphTool) addEdgesBatch(dir string, edges []struct {
	CallerID flexInt64 `json:"callerId"`
	CalleeID flexInt64 `json:"calleeId"`
	CallType string    `json:"callType"`
}) (Result, error) {
	if len(edges) == 0 {
		return Result{Title: "CallGraph", Output: "未提供边。"}, nil
	}
	store, err := t.requireLegacyStore()
	if err != nil {
		return Result{Title: "CallGraph", Output: err.Error()}, nil
	}
	var cgEdges []callgraph.CallEdge
	for _, e := range edges {
		ct := callgraph.CallType(e.CallType)
		if !callgraph.ValidCallType(ct) {
			return Result{Title: "CallGraph", Output: fmt.Sprintf("边 %d→%d 的调用类型 %q 无效；有效值："+validCallTypeList, e.CallerID, e.CalleeID, e.CallType)}, nil
		}
		cgEdges = append(cgEdges, callgraph.CallEdge{
			Directory: dir,
			CallerID:  int64(e.CallerID),
			CalleeID:  int64(e.CalleeID),
			CallType:  ct,
		})
	}
	if err := store.AddEdgesBatch(cgEdges); err != nil {
		return Result{}, fmt.Errorf("add edges batch: %w", err)
	}
	return Result{Title: fmt.Sprintf("CallGraph：%d 条边已添加", len(cgEdges)), Output: fmt.Sprintf("已添加 %d 条边。", len(cgEdges))}, nil
}

func (t CallGraphTool) clear(dir string) (Result, error) {
	if t.Semantic != nil {
		if svc, ok := t.Semantic.(*semantic.Service); ok && svc.IndexStore() != nil {
			_ = svc.IndexStore().DeleteByDirectory(dir)
		}
	}
	if t.Store == nil {
		return Result{Title: "CallGraph 已清空", Output: fmt.Sprintf("已清空 %s 的调用图数据。索引同时已清空，如需恢复请调用 sync_changed 重建", dir)}, nil
	}
	if err := t.Store.DeleteNodesByDirectory(dir); err != nil {
		return Result{}, fmt.Errorf("clear call graph: %w", err)
	}
	return Result{Title: "CallGraph 已清空", Output: fmt.Sprintf("已清空 %s 的所有调用图数据。索引同时已清空，如需恢复请调用 sync_changed 重建", dir)}, nil
}

func (t CallGraphTool) syncFile(ctx context.Context, dir, filePath string, tctx Context) (Result, error) {
	if filePath == "" {
		return Result{Title: "CallGraph", Output: "sync_file 操作需要 file_path 参数。"}, nil
	}
	if tctx.SyncCallGraph != nil {
		if err := tctx.SyncCallGraph(filePath); err != nil {
			return Result{}, fmt.Errorf("sync file: %w", err)
		}
		return Result{Title: "CallGraph 文件已同步", Output: fmt.Sprintf("已重建 %s 在 %s 中的调用图数据", filePath, dir)}, nil
	}
	if t.Semantic != nil {
		if err := t.Semantic.SyncFile(ctx, dir, filePath); err != nil {
			return Result{}, fmt.Errorf("sync file: %w", err)
		}
		return Result{Title: "CallGraph 文件已同步", Output: fmt.Sprintf("已重建 %s 在 %s 中的调用图数据", filePath, dir)}, nil
	}
	if t.Store == nil {
		return Result{Title: "CallGraph", Output: "调用图存储不可用。"}, nil
	}
	if err := callgraph.SyncFileIfSource(t.Store, dir, filePath); err != nil {
		return Result{}, fmt.Errorf("sync file: %w", err)
	}
	return Result{Title: "CallGraph 文件已同步", Output: fmt.Sprintf("已重建 %s 在 %s 中的调用图数据", filePath, dir)}, nil
}

// syncChanged catches the index up with the source tree.
func (t CallGraphTool) syncChanged(ctx context.Context, dir string) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "语义索引不可用，无法增量同步。"}, nil
	}
	report, err := t.Semantic.SyncChanged(ctx, dir)
	if err != nil {
		return Result{}, fmt.Errorf("sync changed: %w", err)
	}
	if !report.Changed() {
		return Result{Title: "CallGraph 已是最新", Output: fmt.Sprintf("%s 的索引与磁盘一致，无需更新。", dir)}, nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "已增量更新 %s 的索引：\n", dir)
	fmt.Fprintf(&b, "  重新解析 %d 个文件（新增 %d、修改 %d），移除 %d 个已删除文件\n",
		report.FilesSynced, len(report.Added), len(report.Modified), report.FilesRemoved)
	fmt.Fprintf(&b, "  写入 %d 个符号、%d 条调用边\n", report.SymbolsWritten, report.CallsWritten)
	writeFileList(&b, "新增", report.Added)
	writeFileList(&b, "修改", report.Modified)
	writeFileList(&b, "删除", report.Removed)
	if len(report.Errors) > 0 {
		fmt.Fprintf(&b, "  %d 个文件解析失败：\n", len(report.Errors))
		for _, e := range report.Errors[:min(len(report.Errors), 10)] {
			fmt.Fprintf(&b, "    %s\n", e)
		}
	}
	return Result{Title: "CallGraph 已增量更新", Output: limitCallgraphOutput(b.String())}, nil
}

// checkChanged reports staleness without writing.
func (t CallGraphTool) checkChanged(ctx context.Context, dir string) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "语义索引不可用，无法判断是否过期。"}, nil
	}
	report, err := t.Semantic.DetectChanged(ctx, dir)
	if err != nil {
		return Result{}, fmt.Errorf("check changed: %w", err)
	}
	if !report.Changed() {
		return Result{Title: "CallGraph 已是最新", Output: fmt.Sprintf("%s 的索引与磁盘一致。", dir)}, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s 的索引已过期：新增 %d、修改 %d、删除 %d。用 sync_changed 更新。\n",
		dir, len(report.Added), len(report.Modified), len(report.Removed))
	writeFileList(&b, "新增", report.Added)
	writeFileList(&b, "修改", report.Modified)
	writeFileList(&b, "删除", report.Removed)
	return Result{Title: "CallGraph 索引已过期", Output: limitCallgraphOutput(b.String())}, nil
}

// writeFileList prints a bounded sample; a rename or a formatter run can touch
// hundreds of files and the count is the useful part.
func writeFileList(b *strings.Builder, label string, files []string) {
	if len(files) == 0 {
		return
	}
	const sample = 20
	fmt.Fprintf(b, "  %s（%d）：\n", label, len(files))
	for _, f := range files[:min(len(files), sample)] {
		fmt.Fprintf(b, "    %s\n", f)
	}
	if len(files) > sample {
		fmt.Fprintf(b, "    …还有 %d 个\n", len(files)-sample)
	}
}

func (t CallGraphTool) deleteNodesByFile(ctx context.Context, dir, filePath string) (Result, error) {
	if filePath == "" {
		return Result{Title: "CallGraph", Output: "delete_nodes_by_file 操作需要 file_path 参数。"}, nil
	}
	if t.Semantic != nil {
		if err := t.Semantic.DeleteFileIndex(ctx, dir, filePath); err != nil {
			return Result{}, fmt.Errorf("delete semantic index: %w", err)
		}
	}
	store, err := t.requireLegacyStore()
	if err != nil {
		return Result{Title: "CallGraph", Output: err.Error()}, nil
	}
	deleted, err := store.DeleteNodesByFile(dir, filePath)
	if err != nil {
		return Result{}, fmt.Errorf("delete nodes by file: %w", err)
	}
	return Result{Title: "CallGraph 节点已按文件删除", Output: fmt.Sprintf("已删除 %s 在 %s 中的 %d 个节点（及其边）", filePath, dir, deleted)}, nil
}

// module answers "which files make up X" by aggregating indexed evidence.
func (t CallGraphTool) module(ctx context.Context, dir, query string, limit int) (Result, error) {
	if query == "" {
		return Result{Title: "CallGraph", Output: "module 操作需要 query 参数（要定位的功能/模块名）。"}, nil
	}
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	res, err := t.Semantic.Module(ctx, dir, query, limit)
	if err != nil {
		return Result{}, err
	}
	if res == nil || len(res.Files) == 0 {
		return Result{Title: "CallGraph Module", Output: fmt.Sprintf("未找到与 %q 相关的文件。", query)}, nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "模块 %q 涉及 %d 个文件（按相关性排序，依据已列出）：\n", query, len(res.Files))
	for i, f := range res.Files {
		fmt.Fprintf(&sb, "\n%d. %s", i+1, f.FilePath)
		if f.Package != "" {
			fmt.Fprintf(&sb, "  [pkg %s]", f.Package)
		}
		fmt.Fprintf(&sb, "  score=%d\n", f.Score)
		if len(f.Evidence.Matched) > 0 {
			fmt.Fprintf(&sb, "   直接匹配: %s\n", strings.Join(f.Evidence.Matched, ", "))
		}
		if len(f.Evidence.CallsInto) > 0 {
			fmt.Fprintf(&sb, "   调用了模块符号: %s\n", strings.Join(f.Evidence.CallsInto, ", "))
		}
		if len(f.Evidence.CalledBy) > 0 {
			fmt.Fprintf(&sb, "   被模块符号调用: %s\n", strings.Join(f.Evidence.CalledBy, ", "))
		}
		if f.Evidence.ImportsModule {
			sb.WriteString("   导入了模块所在目录\n")
		}
		if f.Evidence.SameDir {
			sb.WriteString("   仅同目录（弱证据）\n")
		}
	}
	if res.Truncated {
		sb.WriteString("\n注意：结果已截断，覆盖不完整。\n")
	}
	return Result{Title: "CallGraph Module", Output: limitCallgraphOutput(sb.String())}, nil
}

// implementations reports structurally matched interface relationships.
func (t CallGraphTool) implementations(ctx context.Context, dir string, nodeID int64, query string) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	if nodeID == 0 && query == "" {
		return Result{Title: "CallGraph", Output: "implementations 需要 node_id 或 query。"}, nil
	}
	res, err := t.Semantic.Implementations(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir, Name: query})
	if err != nil {
		return Result{}, err
	}
	if res == nil {
		return Result{Title: "CallGraph Implementations", Output: "未找到该符号。"}, nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s (%s) %s:%d\n", res.Symbol.Name, res.Symbol.Kind, res.Symbol.FilePath, res.Symbol.Line)
	if len(res.Implementers) == 0 && len(res.Implements) == 0 {
		sb.WriteString("未记录实现关系。\n")
	}
	for _, r := range res.Implementers {
		fmt.Fprintf(&sb, "  被实现: %s  %s:%d\n", r.Name, r.FilePath, r.Line)
	}
	for _, r := range res.Implements {
		fmt.Fprintf(&sb, "  实现了: %s  %s:%d\n", r.Name, r.FilePath, r.Line)
	}
	sb.WriteString("\n注意：实现关系按方法名结构匹配推断，非类型检查结果，可能有漏报或误报。\n")
	return Result{Title: "CallGraph Implementations", Output: limitCallgraphOutput(sb.String())}, nil
}

// refs lists every occurrence reaching a symbol, separating test usage.
func (t CallGraphTool) refs(ctx context.Context, dir string, nodeID int64, limit int) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "refs 需要 node_id 参数（先用 lookup 获取）。"}, nil
	}
	occs, err := t.Semantic.ReferencesDetailed(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, limit)
	if err != nil {
		return Result{}, err
	}
	if len(occs) == 0 && t.resyncStale(ctx, dir) {
		occs, err = t.Semantic.ReferencesDetailed(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, limit)
		if err != nil {
			return Result{}, err
		}
	}
	if len(occs) == 0 {
		return Result{Title: "CallGraph Refs", Output: "未找到引用（注意：反射/动态分派/外部调用方不可见）。"}, nil
	}
	prod, test := 0, 0
	var sb strings.Builder
	for _, o := range occs {
		tag := ""
		if o.FromTest {
			tag = " [test]"
			test++
		} else {
			prod++
		}
		fmt.Fprintf(&sb, "%s  %s:%d  (%s)%s\n", o.Caller.Name, o.FilePath, o.Line, o.CallType, tag)
	}
	fmt.Fprintf(&sb, "\n共 %d 处引用：生产代码 %d，测试代码 %d\n", len(occs), prod, test)
	return Result{Title: "CallGraph Refs", Output: limitCallgraphOutput(sb.String())}, nil
}

// unreferenced reports removal candidates, never a dead-code verdict.
func (t CallGraphTool) unreferenced(ctx context.Context, dir, kind string, limit int) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	var kinds []string
	if kind != "" {
		kinds = []string{kind}
	}
	res, err := t.Semantic.Unreferenced(ctx, dir, kinds, limit)
	if err != nil {
		return Result{}, err
	}
	var sb strings.Builder
	if len(res.Candidates) == 0 {
		sb.WriteString("未发现无引用符号。\n")
	} else {
		fmt.Fprintf(&sb, "发现 %d 个**无引用候选**（非死代码判定，删除前必须人工确认）：\n", len(res.Candidates))
		for i, c := range res.Candidates {
			fmt.Fprintf(&sb, "\n%d. %s (%s)  %s:%d  置信度=%s\n",
				i+1, c.Symbol.Name, c.Symbol.Kind, c.Symbol.FilePath, c.Symbol.Line, c.Confidence)
			for _, cav := range c.Caveats {
				fmt.Fprintf(&sb, "   风险: %s\n", cav)
			}
		}
	}
	if len(res.Excluded) > 0 {
		sb.WriteString("\n已排除（判定为可达）：")
		keys := make([]string, 0, len(res.Excluded))
		for k := range res.Excluded {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&sb, " %s=%d", k, res.Excluded[k])
		}
		sb.WriteString("\n")
	}
	sb.WriteString("\n本分析的固有盲区：\n")
	for _, l := range res.Limitations {
		fmt.Fprintf(&sb, "  - %s\n", l)
	}
	if res.Truncated {
		sb.WriteString("\n结果已截断。\n")
	}
	return Result{Title: "CallGraph Unreferenced", Output: limitCallgraphOutput(sb.String())}, nil
}

// accesses reports who writes and who reads a symbol.
func (t CallGraphTool) accesses(ctx context.Context, dir string, nodeID int64, limit int) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "accesses 需要 node_id（先用 lookup 获取）。"}, nil
	}
	res, err := t.Semantic.Accesses(ctx, semantic.SymbolRef{ID: nodeID, Directory: dir}, limit)
	if err != nil {
		return Result{}, err
	}
	if res == nil {
		return Result{Title: "CallGraph Accesses", Output: "未找到该符号。"}, nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s：写 %d 处，读 %d 处\n", res.Symbol.Name, len(res.Writes), len(res.Reads))
	if len(res.Writes) > 0 {
		sb.WriteString("\n写入：\n")
		for _, w := range res.Writes {
			tag := ""
			if w.FromTest {
				tag = " [test]"
			}
			fmt.Fprintf(&sb, "  %s  %s:%d%s\n", w.Caller.Name, w.FilePath, w.Line, tag)
		}
	}
	if len(res.Reads) > 0 {
		sb.WriteString("\n读取：\n")
		for i, r := range res.Reads {
			if i >= 20 {
				fmt.Fprintf(&sb, "  …其余 %d 处省略\n", len(res.Reads)-i)
				break
			}
			tag := ""
			if r.FromTest {
				tag = " [test]"
			}
			fmt.Fprintf(&sb, "  %s  %s:%d%s\n", r.Caller.Name, r.FilePath, r.Line, tag)
		}
	}
	sb.WriteString("\n说明：\n")
	for _, c := range res.Caveats {
		fmt.Fprintf(&sb, "  - %s\n", c)
	}
	return Result{Title: "CallGraph Accesses", Output: limitCallgraphOutput(sb.String())}, nil
}

// architecture reports the package dependency graph and its cycles.
func (t CallGraphTool) architecture(ctx context.Context, dir string) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	res, err := t.Semantic.Architecture(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "包依赖图：%d 个包\n", len(res.Packages))
	if len(res.MostDependedOn) > 0 {
		fmt.Fprintf(&sb, "\n被依赖最多（改动影响面最大）：\n  %s\n", strings.Join(res.MostDependedOn, "\n  "))
	}
	if len(res.MostDepending) > 0 {
		fmt.Fprintf(&sb, "\n依赖最多（最易受上游变更影响）：\n  %s\n", strings.Join(res.MostDepending, "\n  "))
	}
	if len(res.Cycles) == 0 {
		sb.WriteString("\n未发现包级循环依赖。\n")
	} else {
		fmt.Fprintf(&sb, "\n循环依赖 %d 组：\n", len(res.Cycles))
		for _, c := range res.Cycles {
			fmt.Fprintf(&sb, "  %s\n", strings.Join(c.Packages, " -> "))
		}
	}
	// C5: top fan-in/fan-out symbols (most connected nodes).
	if svc, ok := t.Semantic.(*semantic.Service); ok && svc.IndexStore() != nil {
		topSymbols, err := svc.IndexStore().TopDegreeSymbols(dir, 5)
		if err == nil && len(topSymbols) > 0 {
			sb.WriteString("\n关键符号（扇入+扇出最高）：\n")
			for _, s := range topSymbols {
				fmt.Fprintf(&sb, "  [%d] %s.%s (%s:%d) degree=%d\n", s.ID, s.Package, s.Name, s.FilePath, s.Line, s.Degree)
			}
		}
	}
	sb.WriteString("\n局限：\n")
	for _, l := range res.Limitations {
		fmt.Fprintf(&sb, "  - %s\n", l)
	}
	return Result{Title: "CallGraph Architecture", Output: limitCallgraphOutput(sb.String())}, nil
}

// apiMisuse reports API misuse patterns detected from the semantic index.
func (t CallGraphTool) apiMisuse(ctx context.Context, dir string, limit int) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	res, err := t.Semantic.APIMisuse(ctx, dir, limit)
	if err != nil {
		return Result{}, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "API 误用检测：发现 %d 条线索\n", len(res.Findings))
	byRule := map[string]int{}
	for _, f := range res.Findings {
		byRule[f.Rule]++
	}
	for rule, count := range byRule {
		fmt.Fprintf(&sb, "  %s: %d 条\n", rule, count)
	}
	for _, f := range res.Findings {
		fmt.Fprintf(&sb, "\n[%s] %s\n  %s → %s\n  %s:%d\n  %s\n",
			f.Severity, f.Title, f.Caller.Name, f.Callee.Name, f.FilePath, f.Line, f.Why)
	}
	if res.Truncated {
		sb.WriteString("\n结果已截断。\n")
	}
	sb.WriteString("\n局限：\n")
	for _, l := range res.Limitations {
		fmt.Fprintf(&sb, "  - %s\n", l)
	}
	return Result{Title: "CallGraph API Misuse", Output: limitCallgraphOutput(sb.String())}, nil
}

// unusedDeps reports declared but unused dependencies.
func (t CallGraphTool) unusedDeps(ctx context.Context, dir string) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	res, err := t.Semantic.UnusedDeps(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "依赖使用分析：声明 %d 个，实际使用 %d 个，未使用 %d 个\n",
		res.TotalDeclared, res.TotalUsed, len(res.Findings))
	if len(res.Findings) > 0 {
		sb.WriteString("\n未使用的依赖：\n")
		for _, f := range res.Findings {
			fmt.Fprintf(&sb, "  [%s] %s — %s\n", f.DeclaredIn, f.Module, f.Reason)
		}
	} else {
		sb.WriteString("\n所有声明的依赖均被使用。\n")
	}
	sb.WriteString("\n局限：\n")
	for _, l := range res.Limitations {
		fmt.Fprintf(&sb, "  - %s\n", l)
	}
	return Result{Title: "CallGraph Unused Deps", Output: limitCallgraphOutput(sb.String())}, nil
}

// goDiagnostics runs Go static analysis passes.
func (t CallGraphTool) goDiagnostics(ctx context.Context, dir string, limit int) (Result, error) {
	if t.Semantic == nil {
		return Result{Title: "CallGraph", Output: "semantic API 不可用。"}, nil
	}
	res, err := t.Semantic.GoDiagnostics(ctx, dir, limit)
	if err != nil {
		return Result{}, err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Go 深度诊断：扫描 %d 个文件，发现 %d 个问题\n", res.FilesAnalyzed, len(res.Findings))
	byPass := map[string]int{}
	for _, f := range res.Findings {
		byPass[f.Pass]++
	}
	if len(byPass) > 0 {
		sb.WriteString("\n按分析器分类：\n")
		for pass, count := range byPass {
			fmt.Fprintf(&sb, "  %s: %d\n", pass, count)
		}
	}
	for _, f := range res.Findings {
		fmt.Fprintf(&sb, "\n[%s/%s] %s\n  %s:%d\n",
			f.Pass, f.Severity, f.Title, f.FilePath, f.Line)
	}
	if res.Truncated {
		sb.WriteString("\n结果已截断。\n")
	}
	if len(res.Errors) > 0 {
		sb.WriteString("\n错误：\n")
		for _, e := range res.Errors {
			fmt.Fprintf(&sb, "  - %s\n", e)
		}
	}
	sb.WriteString("\n局限：\n")
	for _, l := range res.Limitations {
		fmt.Fprintf(&sb, "  - %s\n", l)
	}
	return Result{Title: "CallGraph Go Diagnostics", Output: limitCallgraphOutput(sb.String())}, nil
}
