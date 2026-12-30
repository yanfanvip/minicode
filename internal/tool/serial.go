package tool

import (
	"encoding/json"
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
	return false
}
