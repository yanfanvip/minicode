package debuglog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNew_Enabled(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer l.Close()

	if !l.Enabled() {
		t.Fatal("expected Enabled() == true")
	}
}

func TestNilLogger_Disabled(t *testing.T) {
	var l *Logger
	if l.Enabled() {
		t.Fatal("nil logger should be disabled")
	}
	// Should not panic
	l.LogUserInput("test")
	l.LLMRequest(1, "model", 10, 5)
	l.ToolCall("id", "tool", json.RawMessage(`{}`), "out", "", time.Second)
	l.Close()
}

func TestFullBodiesAreNotTruncated(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	requestTail := strings.Repeat("r", 12_000)
	responseTail := strings.Repeat("s", 14_000)
	toolOutput := strings.Repeat("o", 7_000)

	l.LLMRequestDetail(1, map[string]any{"request": requestTail})
	l.LLMResponseDetail(1, map[string]any{"response": responseTail})
	l.ToolCall("call_full", "bash", json.RawMessage(`{}`), toolOutput, "", time.Second)
	l.Close()

	data, err := os.ReadFile(filepath.Join(dir, "debug.log"))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	content := string(data)

	for name, want := range map[string]string{
		"request":  requestTail,
		"response": responseTail,
		"tool":     toolOutput,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("%s body was not logged in full", name)
		}
	}
	if strings.Contains(content, "(truncated)") {
		t.Error("full body log unexpectedly contains truncation marker")
	}
}

func TestTreeStructure(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer l.Close()

	l.LogUserInput("hello world")
	reqID := l.LLMRequest(1, "gpt-4o", 5, 3)
	l.LLMResponse(reqID, 100, 2, "tool_calls", 2*time.Second)
	l.LLMResponseUsage(reqID, 500, 200, 0, 100, 0)
	l.ToolCall("call_1", "bash", json.RawMessage(`{"command":"ls"}`), "file1\nfile2\n", "", 500*time.Millisecond)
	l.ToolCall("call_2", "read", json.RawMessage(`{"path":"main.go"}`), "package main\n", "", 200*time.Millisecond)
	reqID2 := l.LLMRequest(2, "gpt-4o", 8, 3)
	l.LLMResponse(reqID2, 200, 0, "stop", 1*time.Second)

	l.Close()

	logFile := filepath.Join(dir, "debug.log")
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}

	content := string(data)
	// Verify tree structure
	if !strings.Contains(content, "user: hello world") {
		t.Error("missing user input")
	}
	if !strings.Contains(content, "|- llm request #1") {
		t.Error("missing LLM request #1")
	}
	if !strings.Contains(content, "|- response #1") {
		t.Error("missing LLM response #1")
	}
	if !strings.Contains(content, "|  usage #1") {
		t.Error("missing usage #1")
	}
	if !strings.Contains(content, "|-- tool bash") {
		t.Error("missing tool bash")
	}
	if !strings.Contains(content, "|-- tool read") {
		t.Error("missing tool read")
	}
	if !strings.Contains(content, "|- llm request #2") {
		t.Error("missing LLM request #2")
	}
	if !strings.Contains(content, "|- response #2") {
		t.Error("missing LLM response #2")
	}
	if !strings.Contains(content, "time=") {
		t.Error("missing timing info")
	}

	t.Logf("Log output:\n%s", content)
}

func TestToolCallError(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer l.Close()

	l.ToolCall("call_err", "bash", json.RawMessage(`{"command":"fail"}`), "", "command failed", time.Second)
	l.Close()

	logFile := filepath.Join(dir, "debug.log")
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "error=command failed") {
		t.Errorf("missing error info in log:\n%s", content)
	}
}
