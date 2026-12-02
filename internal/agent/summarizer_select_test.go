package agent

// 总结模型设置（SummarizerModelID）选择逻辑回归：用户在设置中显式指定的
// 模型优先于 selectSummarizerModel 启发式；未指定/无法解析时回退自动选择。

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func summarizerTestDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.OpenGlobal(filepath.Join(t.TempDir(), "summarizer.db"))
	if err != nil {
		t.Fatalf("open global db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestSummarizerModelOverride(t *testing.T) {
	database := summarizerTestDB(t)
	reg := provider.NewRegistry()
	reg.Register(&e2eMockProvider{})

	// No setting -> automatic.
	lr := &LoopRunner{GlobalDB: database, Registry: reg}
	if got := lr.summarizerModelOverride(); got != "" {
		t.Fatalf("override without setting = %q, want empty", got)
	}

	// Explicitly chosen resolvable model wins.
	if err := session.SetSummarizerConfig(database, &session.SummarizerConfig{ModelID: "mock-model"}); err != nil {
		t.Fatalf("set summarizer config: %v", err)
	}
	if got := lr.summarizerModelOverride(); got != "mock-model" {
		t.Fatalf("override = %q, want mock-model", got)
	}

	// Whitespace is trimmed before lookup.
	if err := session.SetSummarizerConfig(database, &session.SummarizerConfig{ModelID: "  mock-model  "}); err != nil {
		t.Fatalf("set summarizer config: %v", err)
	}
	if got := lr.summarizerModelOverride(); got != "mock-model" {
		t.Fatalf("override = %q, want trimmed mock-model", got)
	}

	// Without a registry the setting is ignored (heuristic path decides).
	noReg := &LoopRunner{GlobalDB: database}
	if got := noReg.summarizerModelOverride(); got != "" {
		t.Fatalf("override without registry = %q, want empty", got)
	}

	// Without a global DB the setting is unreachable -> automatic.
	noDB := &LoopRunner{Registry: reg}
	if got := noDB.summarizerModelOverride(); got != "" {
		t.Fatalf("override without db = %q, want empty", got)
	}
}

func TestSummarizeReasoningUsesOverride(t *testing.T) {
	database := summarizerTestDB(t)
	mock := &e2eMockProvider{}
	reg := provider.NewRegistry()
	reg.Register(mock)

	if err := session.SetSummarizerConfig(database, &session.SummarizerConfig{ModelID: "mock-model"}); err != nil {
		t.Fatalf("set summarizer config: %v", err)
	}
	lr := &LoopRunner{GlobalDB: database, Registry: reg}

	// Long text triggers the LLM path; content is irrelevant here — only the
	// routed model matters. The heuristic for provider "mock" would pick the
	// session model ("chat-model"), so the recorded request proves the
	// user-chosen summarizer model is used instead.
	longText := ""
	for i := 0; i < 200; i++ {
		longText += "推理步骤。"
	}
	_, _ = lr.summarizeReasoning(context.Background(), mock, "chat-model", longText)

	if len(mock.calls) == 0 {
		t.Fatal("expected a summarizer stream request")
	}
	if got := mock.calls[0].Model; got != "mock-model" {
		t.Fatalf("summarizer request model = %q, want mock-model", got)
	}
}
