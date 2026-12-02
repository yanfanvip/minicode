package tool

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateToolOutput_PreservesHeadAndTail(t *testing.T) {
	head := strings.Repeat("h", 3000)
	middle := strings.Repeat("m", 3000)
	tail := "CRITICAL-TAIL-CONTENT"
	out := TruncateToolOutput(head+middle+tail, 1000)
	if !strings.Contains(out, "hhhh") {
		t.Fatal("head must survive truncation")
	}
	if !strings.Contains(out, tail) {
		t.Fatal("tail must survive truncation — the long tail carries the crucial content")
	}
	if !strings.Contains(out, "[中间省略") {
		t.Fatal("omission marker expected")
	}
	if !strings.Contains(out, "use read with offset/limit") {
		t.Fatal("continuation hint expected")
	}
}

func TestTruncateToolOutput_UTF8Boundary(t *testing.T) {
	s := strings.Repeat("中文字内容", 1000) // multi-byte runes
	out := TruncateToolOutput(s, 1000)
	if !utf8.ValidString(out) {
		t.Fatal("truncation must not split multi-byte runes")
	}
}

func TestTruncateToolOutput_ShortInputUnchanged(t *testing.T) {
	s := "short output"
	if out := TruncateToolOutput(s, 100); out != s {
		t.Fatalf("short input must pass through, got %q", out)
	}
	if out := TruncateToolOutput(s, 0); out != s {
		t.Fatalf("non-positive limit must pass through, got %q", out)
	}
}
