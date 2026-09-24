package agent

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

func TestCompressStaleToolResults_SkipsOrientationTools(t *testing.T) {
	full := stringsRepeat("x", 500)
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "project_context", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 1
	cfg.ToolWindowKeep = 1
	out := compressToolResultsSmart(msgs, cfg)
	var overview string
	_ = json.Unmarshal(out[0].Content, &overview)
	if overview != full {
		t.Fatal("project_context should not be compressed")
	}
	var last string
	_ = json.Unmarshal(out[3].Content, &last)
	if last != full {
		t.Fatal("recent read should stay full")
	}
}

func stringsRepeat(s string, n int) string {
	b := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		b = append(b, s...)
	}
	return string(b)
}
