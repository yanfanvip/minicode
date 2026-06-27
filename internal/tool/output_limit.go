package tool

import (
	"fmt"
	"strings"
)

const (
	// DefaultReadFileLineLimit applies when read is called without an explicit limit.
	DefaultReadFileLineLimit = 200
	// MaxToolOutputBytes caps tool output returned to the model (per tool call).
	MaxToolOutputBytes = 12 * 1024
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
