package tool

import (
	"fmt"
	"strings"
)

const (
	// DefaultReadFileLineLimit applies when read is called without an explicit limit.
	DefaultReadFileLineLimit = 70
	// MaxToolOutputBytes caps tool output returned to the model (per tool call).
	MaxToolOutputBytes = 12 * 1024
	// ReadToolOutputBytes is the cap for read/grep/glob results.
	ReadToolOutputBytes = 6 * 1024
	// BashToolOutputBytes caps shell command output.
	BashToolOutputBytes = 6 * 1024
	// MapToolOutputBytes caps codebase_map output.
	MapToolOutputBytes = 8 * 1024
	// DocSearchToolOutputBytes caps doc_search results to reduce token usage.
	DocSearchToolOutputBytes = 4 * 1024
	// DocRetrieveToolOutputBytes caps doc_retrieve inline excerpts.
	DocRetrieveToolOutputBytes = 6 * 1024
	// CallGraphToolOutputBytes caps callgraph search results.
	CallGraphToolOutputBytes = 6 * 1024
	// OverviewToolOutputBytes caps project_overview output.
	OverviewToolOutputBytes = 4 * 1024
	// GrepMaxMatches limits grep hits before truncation.
	GrepMaxMatches = 30
)

// TruncateToolOutput shortens large tool output with a continuation hint.
func TruncateToolOutput(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	trimmed := strings.TrimRight(s[:maxBytes], " \t\n\r")
	return trimmed + fmt.Sprintf("\n\n[output truncated at %d bytes — use read with offset/limit, subdir on codebase_map, or a narrower query]", maxBytes)
}

// LimitToolOutput applies the default MaxToolOutputBytes cap.
func LimitToolOutput(s string) string {
	return TruncateToolOutput(s, MaxToolOutputBytes)
}

// LimitToolOutputForTool applies a per-tool output cap.
func LimitToolOutputForTool(toolName, s string) string {
	switch CanonicalName(toolName) {
	case "read", "grep", "glob":
		return TruncateToolOutput(s, ReadToolOutputBytes)
	case "bash":
		return TruncateToolOutput(s, BashToolOutputBytes)
	case "codebase_map":
		return TruncateToolOutput(s, MapToolOutputBytes)
	case "doc_search":
		return TruncateToolOutput(s, DocSearchToolOutputBytes)
	case "doc_retrieve":
		return TruncateToolOutput(s, DocRetrieveToolOutputBytes)
	case "callgraph":
		return TruncateToolOutput(s, CallGraphToolOutputBytes)
	case "project_overview":
		return TruncateToolOutput(s, OverviewToolOutputBytes)
	default:
		return LimitToolOutput(s)
	}
}
