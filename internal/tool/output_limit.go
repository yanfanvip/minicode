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
	// MapToolOutputBytes caps project_context doc_tree output.
	MapToolOutputBytes = 8 * 1024
	// DocRetrieveToolOutputBytes caps doc_retrieve inline excerpts.
	DocRetrieveToolOutputBytes = 6 * 1024
	// CallGraphToolOutputBytes caps callgraph search results.
	CallGraphToolOutputBytes = 6 * 1024
	// OverviewToolOutputBytes caps project_context overview output.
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
	return trimmed + fmt.Sprintf("\n\n[output truncated at %d bytes — use read with offset/limit, subdir on project_context, or a narrower query]", maxBytes)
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
		return truncateHeadTail(s, BashToolOutputBytes)
	case "doc_retrieve":
		return TruncateToolOutput(s, DocRetrieveToolOutputBytes)
	case "callgraph":
		return TruncateToolOutput(s, CallGraphToolOutputBytes)
	case "fetch_page", "browser_extract":
		return TruncateToolOutput(s, ReadToolOutputBytes)
	default:
		return LimitToolOutput(s)
	}
}

// truncateHeadTail preserves head and tail portions of large output, discarding the middle.
// This is critical for tools like bash where errors/summaries appear at the tail.
func truncateHeadTail(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	head := maxBytes * 2 / 3
	tail := maxBytes - head
	headText := strings.TrimRight(s[:head], " \t\n\r")
	tailText := strings.TrimLeft(s[len(s)-tail:], " \t\n\r")
	return headText +
		fmt.Sprintf("\n\n[中间省略 %d 字节]\n\n", len(s)-maxBytes) +
		tailText
}
