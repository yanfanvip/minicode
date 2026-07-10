package tool

import "testing"

func TestNoteWorkspaceDir(t *testing.T) {
	if got := NoteWorkspaceDir(Context{SessionDir: "/wt", ProjectDir: "/proj"}); got != "/proj" {
		t.Fatalf("expected project dir, got %q", got)
	}
	if got := NoteWorkspaceDir(Context{SessionDir: "/only"}); got != "/only" {
		t.Fatalf("expected session dir fallback, got %q", got)
	}
}
