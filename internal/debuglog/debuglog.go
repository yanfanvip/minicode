// Package debuglog provides per-request debug logging for agent loops.
// When enabled (via /debug prefix in user input), it writes a tree-structured
// log file capturing LLM requests, responses, tool calls, and timing.
package debuglog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Logger writes structured debug logs to a file during an agent loop.
type Logger struct {
	mu      sync.Mutex
	f       *os.File
	seq     int // auto-increment request id
	enabled bool
}

// New creates a Logger that writes to <dir>/debug.log.
// dir is typically .minicode/debug/<timestamp>/.
func New(dir string) (*Logger, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create debug dir: %w", err)
	}
	logFile := filepath.Join(dir, "debug.log")
	f, err := os.Create(logFile)
	if err != nil {
		return nil, fmt.Errorf("create debug log: %w", err)
	}
	l := &Logger{f: f, enabled: true}
	l.writeHeader()
	return l, nil
}

// Enabled reports whether the logger is active.
func (l *Logger) Enabled() bool {
	if l == nil {
		return false
	}
	return l.enabled
}

// Close closes the underlying log file.
func (l *Logger) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}

func (l *Logger) writeHeader() {
	l.printf("=== Debug Log Started: %s ===\n", time.Now().Format("2006-01-02 15:04:05"))
	l.printf("\n")
}

func (l *Logger) printf(format string, args ...any) {
	if l.f == nil {
		return
	}
	fmt.Fprintf(l.f, format, args...)
}

// LogUserInput logs the initial user input.
func (l *Logger) LogUserInput(input string) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.printf("user: %s\n", formatLogValue(input))
}

// LLMRequest logs an LLM request start. Returns a request ID for matching the response.
func (l *Logger) LLMRequest(step int, model string, messages int, tools int) int {
	if !l.Enabled() {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	id := l.seq
	l.printf("|- llm request #%d [step=%d, model=%s, messages=%d, tools=%d]\n", id, step, model, messages, tools)
	return id
}

// LLMRequestDetail logs the full request body (JSON).
func (l *Logger) LLMRequestDetail(id int, body any) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	pretty, err := json.MarshalIndent(body, "  ", "  ")
	if err != nil {
		l.printf("|  request body: (marshal error: %v)\n", err)
		return
	}
	s := string(pretty)
	l.printf("|  request body:\n|    %s\n", strings.ReplaceAll(s, "\n", "\n|    "))
}

// LLMResponseDetail logs the complete response body without truncation.
func (l *Logger) LLMResponseDetail(id int, body any) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	pretty, err := json.MarshalIndent(body, "  ", "  ")
	if err != nil {
		l.printf("|  response body: (marshal error: %v)\n", err)
		return
	}
	l.printf("|  response body #%d:\n|    %s\n", id, strings.ReplaceAll(string(pretty), "\n", "\n|    "))
}

// LLMResponse logs an LLM response.
func (l *Logger) LLMResponse(id int, textLen int, toolCalls int, finishReason string, duration time.Duration) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.printf("|- response #%d [text=%d chars, tools=%d, finish=%s] time=%s\n",
		id, textLen, toolCalls, finishReason, duration.Round(time.Millisecond))
}

// LLMResponseUsage logs token usage for a response.
func (l *Logger) LLMResponseUsage(id int, inputTokens, outputTokens, reasoningTokens, cacheRead, cacheWrite int) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	total := inputTokens + outputTokens + reasoningTokens + cacheRead + cacheWrite
	l.printf("|  usage #%d [input=%d, output=%d, reasoning=%d, cache_read=%d, cache_write=%d, total=%d]\n",
		id, inputTokens, outputTokens, reasoningTokens, cacheRead, cacheWrite, total)
}

// LLMError logs an LLM error.
func (l *Logger) LLMError(id int, err error, duration time.Duration) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.printf("|- error #%d [%v] time=%s\n", id, err, duration.Round(time.Millisecond))
}

// ToolCall logs a tool call with request and response.
func (l *Logger) ToolCall(callID, toolName string, input json.RawMessage, output string, toolErr string, duration time.Duration) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if toolErr != "" {
		l.printf("|-- tool %s (%s)  request=%s  error=%s  time=%s\n",
			toolName, callID, formatLogValue(string(input)), formatLogValue(toolErr), duration.Round(time.Millisecond))
	} else {
		l.printf("|-- tool %s (%s)  request=%s  response=%s  time=%s\n",
			toolName, callID, formatLogValue(string(input)), formatLogValue(output), duration.Round(time.Millisecond))
	}
}

// LogMessage logs a generic message line (for misc events).
func (l *Logger) LogMessage(format string, args ...any) {
	if !l.Enabled() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.printf("| "+format+"\n", args...)
}

func formatLogValue(value string) string {
	// Preserve every byte of the value while keeping it on one tree-log line.
	value = strings.ReplaceAll(value, "\r", "")
	return strings.ReplaceAll(value, "\n", "\\n")
}

func truncateStr(s string, maxLen int) string {
	// Replace newlines with literal \n for single-line display
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "")
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
