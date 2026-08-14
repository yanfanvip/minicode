package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestLoadAgentMD_BuiltinFallback(t *testing.T) {
	dir := t.TempDir()
	out := LoadAgentMD(dir)
	if !strings.Contains(out, "agent-md") {
		t.Fatal("expected wrapped agent-md")
	}
	if !strings.Contains(out, "统一探索") {
		t.Fatalf("expected builtin AGENT content: %q", out[:min(200, len(out))])
	}
	if !strings.Contains(out, ".minicode/AGENT.md (builtin)") {
		t.Fatal("expected builtin path marker")
	}
}

func TestLoadAgentMD_WorkspaceOverridesBuiltin(t *testing.T) {
	dir := t.TempDir()
	if err := paths.EnsureStateDirs(dir); err != nil {
		t.Fatal(err)
	}
	custom := "# Custom rules\n\nUse grep first."
	if err := os.WriteFile(paths.AgentMDPath(dir), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	out := LoadAgentMD(dir)
	if strings.Contains(out, "(builtin)") {
		t.Fatal("workspace AGENT.md should override builtin")
	}
	if !strings.Contains(out, "Custom rules") {
		t.Fatal("expected workspace content")
	}
	if !strings.Contains(out, ".minicode/AGENT.md") {
		t.Fatal("expected .minicode path marker")
	}
}

func TestLoadAgentMD_LegacyRootMigrates(t *testing.T) {
	dir := t.TempDir()
	legacy := "# Legacy rules\n"
	if err := os.WriteFile(filepath.Join(dir, "AGENT.md"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	out := LoadAgentMD(dir)
	if !strings.Contains(out, "Legacy rules") {
		t.Fatal("expected migrated legacy content")
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENT.md")); !os.IsNotExist(err) {
		t.Fatal("expected legacy AGENT.md removed after migration")
	}
}

func TestFilterAgentMDForRole_KeepsOnlyMatchingMode(t *testing.T) {
	raw := LoadAgentMD(t.TempDir())
	planMD := filterAgentMDForRole(raw, "plan")
	if !strings.Contains(planMD, "Plan 模式") {
		t.Fatal("plan filter must keep Plan section")
	}
	if !strings.Contains(planMD, "统一探索") {
		t.Fatal("plan filter must keep shared exploration preface")
	}
	if strings.Contains(planMD, "Build 模式") {
		t.Fatal("plan filter must not inject Build mode instructions")
	}
	if strings.Contains(planMD, "git commit") {
		t.Fatal("plan filter must not include build commit workflow")
	}

	buildMD := filterAgentMDForRole(raw, "build")
	if !strings.Contains(buildMD, "Build 模式") {
		t.Fatal("build filter must keep Build section")
	}
	if strings.Contains(buildMD, "Plan 模式") {
		t.Fatal("build filter must not keep Plan section")
	}
}
