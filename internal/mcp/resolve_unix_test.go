//go:build !windows

package mcp

import "testing"

func TestNormalizeImportedConfig_UnwrapsWindowsCmd(t *testing.T) {
	cfg := ServerConfig{
		Command: "cmd",
		Args:    []string{"/c", "npx", "-y", "bing-cn-mcp"},
	}
	out := normalizeImportedConfig(cfg)
	if out.Command != "npx" {
		t.Fatalf("command = %q, want npx", out.Command)
	}
	if len(out.Args) != 2 || out.Args[0] != "-y" {
		t.Fatalf("args = %v", out.Args)
	}
}

func TestPrepareServerConfig_NpxUsesShellWrapper(t *testing.T) {
	prepared, err := PrepareServerConfig(ServerConfig{
		Command: "npx",
		Args:    []string{"-y", "bing-cn-mcp"},
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	base := prepared.Command
	if base == "" {
		t.Fatal("empty command")
	}
	// Should be wrapped via login shell, not bare npx path.
	if isNpxCommand(prepared.Command) && len(prepared.Args) == len([]string{"-y", "bing-cn-mcp"}) {
		t.Fatalf("expected shell wrapper, got direct npx: %+v", prepared)
	}
}
