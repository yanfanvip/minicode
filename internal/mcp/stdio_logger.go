package mcp

import (
	"fmt"
	"log/slog"
	"strings"
)

// quietStdioLogger routes mcp-go stdio transport logs away from stderr.
// Intentional hub reload / client Close closes pipes; the library logs that as ERROR.
type quietStdioLogger struct{}

func (quietStdioLogger) Infof(format string, v ...any) {
	slog.Debug("mcp stdio", "msg", fmt.Sprintf(format, v...))
}

func (quietStdioLogger) Errorf(format string, v ...any) {
	msg := fmt.Sprintf(format, v...)
	if isBenignStdioShutdown(msg) {
		slog.Debug("mcp stdio closed", "detail", msg)
		return
	}
	slog.Warn("mcp stdio", "err", msg)
}

func isBenignStdioShutdown(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "file already closed") ||
		strings.Contains(lower, "broken pipe") ||
		strings.Contains(lower, "use of closed file") ||
		strings.Contains(lower, "io: read/write on closed pipe") ||
		strings.Contains(lower, "eof")
}
