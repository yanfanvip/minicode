package lsp

import "testing"

func TestManager_Available_Go(t *testing.T) {
	m := NewManager("")
	// gopls may or may not be on PATH in CI; test should not fail if absent.
	_ = m.Available("go")
}

func TestManager_SpecFor(t *testing.T) {
	m := NewManager("")
	spec, ok := m.SpecFor("python")
	if !ok || spec.Command != "pyright-langserver" {
		t.Fatalf("unexpected python spec: %#v", spec)
	}
}
