package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// CallGraphTool lets the agent read and query the call graph store.
// Graph data is built statically via tree-sitter (gotreesitter); this tool
// provides structured read access and per-file resync after edits.
type CallGraphTool struct {
	Store *callgraph.Store
}

func NewCallGraphTool(s *callgraph.Store) CallGraphTool {
	return CallGraphTool{Store: s}
}

func (CallGraphTool) ID() string { return "callgraph" }

const validNodeKindList = "function, method, constructor, init, type, interface, enum, const, variable, module, macro"
const validCallTypeList = "direct, dynamic, interface, callback, async, implements, extends, overrides, instantiates, contains, aliases, imports, uses, reads, writes, decorates, throws"

func (CallGraphTool) Description() string {
	return `读取或更新持久化的代码知识图谱（符号和关系）。` +
		`操作：stats、nodes、edges、callees、callers、reachable、search、sync_file、` +
		`upsert_node、add_edge、add_nodes_batch、add_edges_batch、delete_nodes_by_file、clear。` +
		`完整图谱构建由 tree-sitter 自动执行——符号查找优先使用 "search"。` +
		`编辑文件后，使用 "sync_file" 刷新其节点和边。`
}

func (t CallGraphTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
				"type": "object",
				"required": ["action", "directory"],
				"properties": {
					"action": {
						"type": "string",
						"description": "以下之一：stats、nodes、edges、callees、callers、reachable、search、sync_file、upsert_node、add_edge、add_nodes_batch、add_edges_batch、delete_nodes_by_file、clear"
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
						"description": "用于 callees/callers/reachable 查询的节点 ID"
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
						"description": "用于 search 操作的搜索查询。匹配符号名称、文档文本和函数签名（不区分大小写的子串）。用于通过名称或概念发现函数，无需知道确切名称。"
					},
					"limit": {
						"type": "integer",
						"description": "search 操作的最大结果数（默认 20，最大 100）"
					},
					"max_depth": {
						"type": "integer",
						"description": "reachable 查询的最大深度（默认 20）"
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
	if t.Store == nil {
		return Result{Title: "CallGraph", Output: "调用图存储不可用。"}, nil
	}

	var params struct {
		Action    string `json:"action"`
		Directory string `json:"directory"`
		FilePath  string `json:"file_path"`
		NodeID    int64  `json:"node_id"`
		Package   string `json:"package"`
		Kind      string `json:"kind"`
		Query     string `json:"query"`
		Limit     int    `json:"limit"`
		MaxDepth  int    `json:"max_depth"`
		Node      *struct {
			Package   string `json:"package"`
			Symbol    string `json:"symbol"`
			FilePath  string `json:"filePath"`
			Line      int    `json:"line"`
			Kind      string `json:"kind"`
			Signature string `json:"signature"`
			Doc       string `json:"doc"`
		} `json:"node"`
		Edge *struct {
			CallerID int64  `json:"callerId"`
			CalleeID int64  `json:"calleeId"`
			CallType string `json:"callType"`
		} `json:"edge"`
		Nodes []struct {
			Package   string `json:"package"`
			Symbol    string `json:"symbol"`
			FilePath  string `json:"filePath"`
			Line      int    `json:"line"`
			Kind      string `json:"kind"`
			Signature string `json:"signature"`
			Doc       string `json:"doc"`
		} `json:"nodes"`
		Edges []struct {
			CallerID int64  `json:"callerId"`
			CalleeID int64  `json:"calleeId"`
			CallType string `json:"callType"`
		} `json:"edges"`
	}

	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse callgraph args: %w", err)
	}

	dir := params.Directory
	if dir == "" {
		dir = tctx.SessionDir
	}

	slog.Info("callgraph tool invoked", "action", params.Action, "directory", dir)

	switch params.Action {
	case "stats":
		return t.stats(dir)
	case "nodes":
		return t.nodes(dir, params.Package, params.Kind)
	case "edges":
		return t.edges(dir)
	case "callees":
		return t.callees(params.NodeID)
	case "callers":
		return t.callers(params.NodeID)
	case "reachable":
		return t.reachable(params.NodeID, params.MaxDepth)
	case "search":
		return t.search(dir, params.Query, params.Limit)
	case "sync_file":
		return t.syncFile(dir, params.FilePath, tctx)
	case "upsert_node":
		return t.upsertNode(dir, params.Node)
	case "add_edge":
		return t.addEdge(dir, params.Edge)
	case "add_nodes_batch":
		return t.addNodesBatch(dir, params.Nodes)
	case "add_edges_batch":
		return t.addEdgesBatch(dir, params.Edges)
	case "delete_nodes_by_file":
		return t.deleteNodesByFile(dir, params.FilePath)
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

func (t CallGraphTool) stats(dir string) (Result, error) {
	nodes, edges, err := t.Store.Stats(dir)
	if err != nil {
		return Result{}, err
	}
	out := fmt.Sprintf("%s 的调用图统计：\n- 节点：%d\n- 边：%d", dir, nodes, edges)
	return Result{Title: "CallGraph 统计", Output: out}, nil
}

func (t CallGraphTool) nodes(dir, pkg, kind string) (Result, error) {
	nodes, err := t.Store.ListNodesByDirectory(dir, pkg, callgraph.NodeKind(kind))
	if err != nil {
		return Result{}, err
	}
	if len(nodes) == 0 {
		return Result{Title: "CallGraph 节点", Output: "未找到节点。"}, nil
	}
	var lines []string
	for _, n := range nodes {
		sig := n.Signature
		if sig != "" {
			sig = " " + sig
		}
		line := fmt.Sprintf("[%d] %s.%s (%s:%d) %s%s", n.ID, n.Package, n.Symbol, n.FilePath, n.Line, n.Kind, sig)
		if n.Doc != "" {
			line += formatDoc(n.Doc)
		}
		lines = append(lines, line)
	}
	return Result{Title: "CallGraph 节点", Output: strings.Join(lines, "\n")}, nil
}

func (t CallGraphTool) edges(dir string) (Result, error) {
	edges, err := t.Store.ListEdgesByDirectory(dir)
	if err != nil {
		return Result{}, err
	}
	if len(edges) == 0 {
		return Result{Title: "CallGraph 边", Output: "未找到边。"}, nil
	}

	nodes, err := t.Store.ListNodesByDirectory(dir, "", "")
	if err != nil {
		return Result{}, err
	}
	nodeMap := make(map[int64]callgraph.CallNode, len(nodes))
	for _, n := range nodes {
		nodeMap[n.ID] = n
	}

	var lines []string
	for _, e := range edges {
		caller, callerOK := nodeMap[e.CallerID]
		callee, calleeOK := nodeMap[e.CalleeID]
		if !callerOK || !calleeOK {
			lines = append(lines, fmt.Sprintf("[%d] WARN: dangling edge (caller=%d found=%v, callee=%d found=%v)", e.ID, e.CallerID, callerOK, e.CalleeID, calleeOK))
			continue
		}
		lines = append(lines, fmt.Sprintf("[%d] %s.%s → %s.%s (%s)", e.ID, caller.Package, caller.Symbol, callee.Package, callee.Symbol, e.CallType))
	}
	return Result{Title: "CallGraph 边", Output: strings.Join(lines, "\n")}, nil
}

func (t CallGraphTool) callees(nodeID int64) (Result, error) {
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "callees 查询需要 node_id 参数。"}, nil
	}
	results, err := t.Store.CalleesOf(nodeID)
	if err != nil {
		return Result{}, err
	}
	if len(results) == 0 {
		return Result{Title: "CallGraph 被调用者", Output: "未找到被调用者。"}, nil
	}
	// Get the caller info for context
	caller, err := t.Store.GetNode(nodeID)
	if err != nil || caller == nil {
		return Result{Title: "CallGraph 被调用者", Output: "未找到节点。"}, nil
	}
	var lines []string
	lines = append(lines, fmt.Sprintf("%s.%s 调用了：", caller.Package, caller.Symbol))
	for _, r := range results {
		line := fmt.Sprintf("  → [%d] %s.%s (%s:%d) [%s]", r.Callee.ID, r.Callee.Package, r.Callee.Symbol, r.Callee.FilePath, r.Callee.Line, r.Edge.CallType)
		if r.Callee.Doc != "" {
			line += formatDoc(r.Callee.Doc)
		}
		lines = append(lines, line)
	}
	return Result{Title: fmt.Sprintf("%s.%s 的被调用者", caller.Package, caller.Symbol), Output: strings.Join(lines, "\n")}, nil
}

func (t CallGraphTool) callers(nodeID int64) (Result, error) {
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "callers 查询需要 node_id 参数。"}, nil
	}
	results, err := t.Store.CallersOf(nodeID)
	if err != nil {
		return Result{}, err
	}
	if len(results) == 0 {
		return Result{Title: "CallGraph 调用者", Output: "未找到调用者。"}, nil
	}
	// Get the callee info for context
	callee, err := t.Store.GetNode(nodeID)
	if err != nil || callee == nil {
		return Result{Title: "CallGraph 调用者", Output: "未找到节点。"}, nil
	}
	var lines []string
	lines = append(lines, fmt.Sprintf("%s.%s 被以下函数调用：", callee.Package, callee.Symbol))
	for _, r := range results {
		line := fmt.Sprintf("  ← [%d] %s.%s (%s:%d) [%s]", r.Caller.ID, r.Caller.Package, r.Caller.Symbol, r.Caller.FilePath, r.Caller.Line, r.Edge.CallType)
		if r.Caller.Doc != "" {
			line += formatDoc(r.Caller.Doc)
		}
		lines = append(lines, line)
	}
	return Result{Title: fmt.Sprintf("%s.%s 的调用者", callee.Package, callee.Symbol), Output: strings.Join(lines, "\n")}, nil
}

func (t CallGraphTool) reachable(nodeID int64, maxDepth int) (Result, error) {
	if nodeID == 0 {
		return Result{Title: "CallGraph", Output: "reachable 查询需要 node_id 参数。"}, nil
	}
	if maxDepth <= 0 {
		maxDepth = 20
	}
	nodes, err := t.Store.ReachableFrom(nodeID, maxDepth)
	if err != nil {
		return Result{}, err
	}
	if len(nodes) == 0 {
		return Result{Title: "CallGraph 可达节点", Output: "未找到可达节点。"}, nil
	}
	var lines []string
	for _, n := range nodes {
		line := fmt.Sprintf("  [%d] %s.%s (%s:%d)", n.ID, n.Package, n.Symbol, n.FilePath, n.Line)
		if n.Doc != "" {
			line += formatDoc(n.Doc)
		}
		lines = append(lines, line)
	}
	return Result{Title: "CallGraph 可达节点", Output: strings.Join(lines, "\n")}, nil
}

func (t CallGraphTool) search(dir, query string, limit int) (Result, error) {
	if query == "" {
		return Result{Title: "CallGraph", Output: "search 操作需要 query 参数。"}, nil
	}
	// 降低默认 limit 以减少 token 占用
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	nodes, err := t.Store.SearchNodes(dir, query, limit)
	if err != nil {
		return Result{}, err
	}
	if len(nodes) == 0 {
		return Result{Title: "CallGraph 搜索", Output: fmt.Sprintf("未找到 %q 的结果。", query)}, nil
	}
	var lines []string
	for _, n := range nodes {
		sig := n.Signature
		if sig != "" {
			sig = " " + sig
		}
		line := fmt.Sprintf("[%d] %s.%s (%s:%d) %s%s", n.ID, n.Package, n.Symbol, n.FilePath, n.Line, n.Kind, sig)
		// 限制 doc 长度，最多显示前 100 字符
		if n.Doc != "" {
			docPreview := n.Doc
			if len(docPreview) > 100 {
				docPreview = docPreview[:100] + "..."
			}
			line += formatDoc(docPreview)
		}
		lines = append(lines, line)
	}
	output := strings.Join(lines, "\n")
	// 应用工具输出限制
	output = LimitToolOutputForTool("callgraph", output)
	return Result{Title: fmt.Sprintf("CallGraph 搜索：%q（%d 个结果）", query, len(nodes)), Output: output}, nil
}

func (t CallGraphTool) upsertNode(dir string, node *struct {
	Package   string `json:"package"`
	Symbol    string `json:"symbol"`
	FilePath  string `json:"filePath"`
	Line      int    `json:"line"`
	Kind      string `json:"kind"`
	Signature string `json:"signature"`
	Doc       string `json:"doc"`
}) (Result, error) {
	if node == nil {
		return Result{Title: "CallGraph", Output: "upsert_node 操作需要 node 数据。"}, nil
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
		Line:      node.Line,
		Kind:      kind,
		Signature: node.Signature,
		Doc:       node.Doc,
	}
	result, err := t.Store.UpsertNode(n)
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
	CallerID int64  `json:"callerId"`
	CalleeID int64  `json:"calleeId"`
	CallType string `json:"callType"`
}) (Result, error) {
	if edge == nil {
		return Result{Title: "CallGraph", Output: "add_edge 操作需要 edge 数据。"}, nil
	}
	ct := callgraph.CallType(edge.CallType)
	if !callgraph.ValidCallType(ct) {
		return Result{Title: "CallGraph", Output: fmt.Sprintf("无效的调用类型 %q；有效值："+validCallTypeList, edge.CallType)}, nil
	}
	e := callgraph.CallEdge{
		Directory: dir,
		CallerID:  edge.CallerID,
		CalleeID:  edge.CalleeID,
		CallType:  ct,
	}
	result, err := t.Store.AddEdge(e)
	if err != nil {
		return Result{}, fmt.Errorf("add call edge: %w", err)
	}
	return Result{Title: "CallGraph 边已添加", Output: fmt.Sprintf("边 [%d] %d → %d (%s)", result.ID, result.CallerID, result.CalleeID, result.CallType)}, nil
}

func (t CallGraphTool) addNodesBatch(dir string, nodes []struct {
	Package   string `json:"package"`
	Symbol    string `json:"symbol"`
	FilePath  string `json:"filePath"`
	Line      int    `json:"line"`
	Kind      string `json:"kind"`
	Signature string `json:"signature"`
	Doc       string `json:"doc"`
}) (Result, error) {
	if len(nodes) == 0 {
		return Result{Title: "CallGraph", Output: "未提供节点。"}, nil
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
			Line:      node.Line,
			Kind:      kind,
			Signature: node.Signature,
			Doc:       node.Doc,
		}
		result, err := t.Store.UpsertNode(n)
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
	CallerID int64  `json:"callerId"`
	CalleeID int64  `json:"calleeId"`
	CallType string `json:"callType"`
}) (Result, error) {
	if len(edges) == 0 {
		return Result{Title: "CallGraph", Output: "未提供边。"}, nil
	}
	var cgEdges []callgraph.CallEdge
	for _, e := range edges {
		ct := callgraph.CallType(e.CallType)
		if !callgraph.ValidCallType(ct) {
			return Result{Title: "CallGraph", Output: fmt.Sprintf("边 %d→%d 的调用类型 %q 无效；有效值："+validCallTypeList, e.CallerID, e.CalleeID, e.CallType)}, nil
		}
		cgEdges = append(cgEdges, callgraph.CallEdge{
			Directory: dir,
			CallerID:  e.CallerID,
			CalleeID:  e.CalleeID,
			CallType:  ct,
		})
	}
	if err := t.Store.AddEdgesBatch(cgEdges); err != nil {
		return Result{}, fmt.Errorf("add edges batch: %w", err)
	}
	return Result{Title: fmt.Sprintf("CallGraph：%d 条边已添加", len(cgEdges)), Output: fmt.Sprintf("已添加 %d 条边。", len(cgEdges))}, nil
}

func (t CallGraphTool) clear(dir string) (Result, error) {
	if err := t.Store.DeleteNodesByDirectory(dir); err != nil {
		return Result{}, fmt.Errorf("clear call graph: %w", err)
	}
	return Result{Title: "CallGraph 已清空", Output: fmt.Sprintf("已清空 %s 的所有调用图数据", dir)}, nil
}

func (t CallGraphTool) syncFile(dir, filePath string, tctx Context) (Result, error) {
	if filePath == "" {
		return Result{Title: "CallGraph", Output: "sync_file 操作需要 file_path 参数。"}, nil
	}
	if tctx.SyncCallGraph != nil {
		if err := tctx.SyncCallGraph(filePath); err != nil {
			return Result{}, fmt.Errorf("sync file: %w", err)
		}
		return Result{Title: "CallGraph 文件已同步", Output: fmt.Sprintf("已重建 %s 在 %s 中的调用图数据", filePath, dir)}, nil
	}
	if err := callgraph.SyncFileIfSource(t.Store, dir, filePath); err != nil {
		return Result{}, fmt.Errorf("sync file: %w", err)
	}
	return Result{Title: "CallGraph 文件已同步", Output: fmt.Sprintf("已重建 %s 在 %s 中的调用图数据", filePath, dir)}, nil
}

func (t CallGraphTool) deleteNodesByFile(dir, filePath string) (Result, error) {
	if filePath == "" {
		return Result{Title: "CallGraph", Output: "delete_nodes_by_file 操作需要 file_path 参数。"}, nil
	}
	deleted, err := t.Store.DeleteNodesByFile(dir, filePath)
	if err != nil {
		return Result{}, fmt.Errorf("delete nodes by file: %w", err)
	}
	return Result{Title: "CallGraph 节点已按文件删除", Output: fmt.Sprintf("已删除 %s 在 %s 中的 %d 个节点（及其边）", filePath, dir, deleted)}, nil
}