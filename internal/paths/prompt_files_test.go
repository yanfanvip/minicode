package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyPromptFiles(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "MEMORY.md")
	if err := os.WriteFile(legacy, []byte("# legacy memory"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyPromptFiles(dir); err != nil {
		t.Fatal(err)
	}
	target := MemoryMDPath(dir)
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected migrated file: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("expected legacy file removed")
	}
}

func TestIsAgentWritableStateFile(t *testing.T) {
	dir := t.TempDir()
	if err := EnsureStateDirs(dir); err != nil {
		t.Fatal(err)
	}
	stateRoot := StateRoot(dir)
	agent := AgentMDPath(dir)
	memory := MemoryMDPath(dir)
	notes := filepath.Join(stateRoot, "notes", "foo.md")

	if !IsAgentWritableStateFile(stateRoot, agent) {
		t.Fatal("AGENT.md should be writable")
	}
	if !IsAgentWritableStateFile(stateRoot, memory) {
		t.Fatal("MEMORY.md should be writable")
	}
	if IsAgentWritableStateFile(stateRoot, notes) {
		t.Fatal("notes should not be writable via prompt whitelist")
	}
	if IsAgentWritableStateFile(stateRoot, filepath.Join(dir, "main.go")) {
		t.Fatal("project source should not match")
	}
}

func TestIsWorkspacePromptRelPath(t *testing.T) {
	if !IsWorkspacePromptRelPath(".minicode/AGENT.md") {
		t.Fatal("expected agent path")
	}
	if IsWorkspacePromptRelPath("AGENT.md") {
		t.Fatal("root path should not match")
	}
}
