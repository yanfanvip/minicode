package mcp

import "testing"

func TestIsBenignStdioShutdown(t *testing.T) {
	if !isBenignStdioShutdown("Error reading from stdout: read |0: file already closed") {
		t.Fatal("expected benign")
	}
	if isBenignStdioShutdown("Error reading from stdout: unexpected JSON") {
		t.Fatal("unexpected JSON should not be benign")
	}
}
