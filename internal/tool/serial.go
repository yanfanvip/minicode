package tool

import (
	"encoding/json"
	"strings"
)

// ParallelPolicy allows a tool to opt out of parallel execution with other tools.
type ParallelPolicy interface {
	PermitsParallel() bool
}

var serialTools = map[string]bool{
	"bash":                  true,
	"write":                 true,
	"edit":                  true,
	"notebook":              true,
	"task_summary":          true,
	"submit_plan":           true,
	"edit_plan":             true,
	"submit_doc_index":      true,
	"submit_task_breakdown": true,
	"ask_user":              true,
}

var callgraphMutatingActions = map[string]bool{
	"sync_file":            true,
	"upsert_node":          true,
	"add_edge":             true,
	"add_nodes_batch":      true,
	"add_edges_batch":      true,
	"delete_nodes_by_file": true,
	"clear":                true,
}

// NeedsSerialExecution reports whether a tool call must run alone (no parallel batch).
func NeedsSerialExecution(name string, input json.RawMessage, primary, fallback *Registry) bool {
	if t := ResolveFromRegistries(name, primary, fallback); t != nil {
		if pp, ok := t.(ParallelPolicy); ok && !pp.PermitsParallel() {
			return true
		}
	}
	id := CanonicalName(name)
	if serialTools[id] {
		return true
	}
	if id == "callgraph" {
		return callgraphMutatingAction(input)
	}
	return false
}

func callgraphMutatingAction(input json.RawMessage) bool {
	var params struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(input, &params); err != nil {
		return false
	}
	return callgraphMutatingActions[strings.ToLower(strings.TrimSpace(params.Action))]
}
