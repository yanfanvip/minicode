package tool

import (
	"strings"
	"testing"
)

func TestTruncateToolOutput(t *testing.T) {
	long := strings.Repeat("x", MaxToolOutputBytes+100)
	got := LimitToolOutput(long)
	if len(got) <= MaxToolOutputBytes {
		t.Fatalf("expected truncation footer, len=%d", len(got))
	}
	if !strings.Contains(got, "truncated") {
		t.Fatalf("missing footer: %q", got[len(got)-80:])
	}
}

func TestTruncateToolOutput_ShortUnchanged(t *testing.T) {
	s := "hello"
	if LimitToolOutput(s) != s {
		t.Fatal("short output should be unchanged")
	}
}
