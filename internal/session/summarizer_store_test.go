package session

import (
	"testing"
)

func TestSummarizerConfigDefaultsToAutomatic(t *testing.T) {
	cfg, err := GetSummarizerConfig(freshDB(t))
	if err != nil {
		t.Fatalf("get summarizer config: %v", err)
	}
	if cfg.ModelID != "" {
		t.Fatalf("default model id = %q, want empty (automatic)", cfg.ModelID)
	}
}

func TestSummarizerConfigRoundtrip(t *testing.T) {
	database := freshDB(t)

	if err := SetSummarizerConfig(database, &SummarizerConfig{ModelID: "gpt-4o-mini"}); err != nil {
		t.Fatalf("set summarizer config: %v", err)
	}
	cfg, err := GetSummarizerConfig(database)
	if err != nil {
		t.Fatalf("get summarizer config: %v", err)
	}
	if cfg.ModelID != "gpt-4o-mini" {
		t.Fatalf("model id = %q, want gpt-4o-mini", cfg.ModelID)
	}
	if cfg.UpdatedAt == 0 {
		t.Fatal("UpdatedAt not set")
	}

	// Empty model id restores automatic selection.
	if err := SetSummarizerConfig(database, &SummarizerConfig{ModelID: ""}); err != nil {
		t.Fatalf("clear summarizer config: %v", err)
	}
	cfg, err = GetSummarizerConfig(database)
	if err != nil {
		t.Fatalf("get summarizer config: %v", err)
	}
	if cfg.ModelID != "" {
		t.Fatalf("model id = %q, want empty after clear", cfg.ModelID)
	}
}

func TestSummarizerConfigTrimsWhitespace(t *testing.T) {
	database := freshDB(t)
	if err := SetSummarizerConfig(database, &SummarizerConfig{ModelID: "  foo-model  "}); err != nil {
		t.Fatalf("set summarizer config: %v", err)
	}
	cfg, err := GetSummarizerConfig(database)
	if err != nil {
		t.Fatalf("get summarizer config: %v", err)
	}
	if cfg.ModelID != "foo-model" {
		t.Fatalf("model id = %q, want trimmed foo-model", cfg.ModelID)
	}
}

func TestSummarizerConfigNilDB(t *testing.T) {
	cfg, err := GetSummarizerConfig(nil)
	if err != nil {
		t.Fatalf("get with nil db: %v", err)
	}
	if cfg.ModelID != "" {
		t.Fatalf("nil db model id = %q, want empty", cfg.ModelID)
	}
	if err := SetSummarizerConfig(nil, &SummarizerConfig{ModelID: "x"}); err == nil {
		t.Fatal("set with nil db should error")
	}
}
