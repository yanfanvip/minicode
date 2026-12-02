package tool

import (
	"fmt"
	"strings"
	"unicode/utf8"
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
// Head and tail are both preserved (head-heavy split) so the crucial long-tail
// content of the output — final matches, closing errors/summaries — survives
// truncation instead of being silently dropped.
func TruncateToolOutput(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	head := maxBytes * 3 / 4
	tail := maxBytes - head
	headEnd := trimToRuneStart(s, head)
	tailStart := trimToRuneEnd(s, len(s)-tail)
	headText := strings.TrimRight(s[:headEnd], " \t\n\r")
	tailText := strings.TrimLeft(s[tailStart:], " \t\n\r")
	return headText +
		fmt.Sprintf("\n\n[中间省略 %d 字节]\n\n", len(s)-maxBytes) + tailText +
		fmt.Sprintf("\n\n[output truncated at %d bytes — use read with offset/limit, subdir on project_context, or a narrower query]", maxBytes)
}

// trimToRuneStart moves i backwards so s[:i] ends on a rune boundary.
func trimToRuneStart(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// trimToRuneEnd moves i forwards so s[i:] starts on a rune boundary.
func trimToRuneEnd(s string, i int) int {
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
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
	headEnd := trimToRuneStart(s, head)
	tailStart := trimToRuneEnd(s, len(s)-tail)
	headText := strings.TrimRight(s[:headEnd], " \t\n\r")
	tailText := strings.TrimLeft(s[tailStart:], " \t\n\r")
	return headText +
		fmt.Sprintf("\n\n[中间省略 %d 字节]\n\n", len(s)-maxBytes) +
		tailText
}
