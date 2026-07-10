package packs

import "testing"

func TestDetectPack_Go(t *testing.T) {
	p := DetectPack("internal/agent/loop.go")
	if p == nil || p.ID != "go" {
		t.Fatalf("expected go pack, got %#v", p)
	}
}

func TestDetectPack_CSharp(t *testing.T) {
	p := DetectPack("src/Program.cs")
	if p == nil || p.ID != "csharp" {
		t.Fatalf("expected csharp pack, got %#v", p)
	}
}

func TestAll_IncludesNewLanguages(t *testing.T) {
	ids := map[string]bool{}
	for _, p := range All() {
		ids[p.ID] = true
	}
	for _, want := range []string{"go", "csharp", "kotlin", "ruby", "php"} {
		if !ids[want] {
			t.Fatalf("missing pack %s", want)
		}
	}
}
