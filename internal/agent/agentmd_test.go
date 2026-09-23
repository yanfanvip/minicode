package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/tool"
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

func TestFilterAgentMDForRole_UnknownRole_ReturnsOnlyPreface(t *testing.T) {
	raw := LoadAgentMD(t.TempDir())
	// search/index/callgraph roles have no dedicated section; should get only
	// the shared preface, not the full document.
	for _, role := range []string{"search", "index", "callgraph"} {
		filtered := filterAgentMDForRole(raw, role)
		if !strings.Contains(filtered, "统一探索") {
			t.Fatalf("role %q must keep shared preface", role)
		}
		if strings.Contains(filtered, "Build 模式") {
			t.Fatalf("role %q must not contain Build mode section", role)
		}
		if strings.Contains(filtered, "Plan 模式") {
			t.Fatalf("role %q must not contain Plan mode section", role)
		}
		if strings.Contains(filtered, "Chat 模式") {
			t.Fatalf("role %q must not contain Chat mode section", role)
		}
	}
}

// TestAgentMDToolNameConsistency verifies that tool names referenced in
// AGENT.md (via **bold** or `code`) exist in the tool registry, preventing
// stale references after renames.
func TestAgentMDToolNameConsistency(t *testing.T) {
	raw := LoadAgentMD(t.TempDir())
	if raw == "" {
		t.Skip("no AGENT.md loaded")
	}

	// Build the set of registered tool IDs.
	reg := tool.NewRegistry()
	for _, td := range []tool.ToolDef{
		tool.BashTool{}, tool.ReadTool{}, tool.WriteTool{},
		tool.EditTool{}, tool.GlobTool{}, tool.GrepTool{},
		tool.CallGraphTool{}, tool.ProjectContextTool{},
		tool.DocRetrieveTool{}, tool.NotebookTool{},
		tool.TaskSummaryTool{}, tool.BrowserSearchTool{},
		tool.FetchPageTool{}, tool.BrowserScreenshotTool{}, tool.BrowserExtractTool{},
		tool.BreakdownTool{}, tool.SubmitPlanTool{},
		tool.ReadPlanTool{}, tool.EditPlanTool{},
		tool.SubmitDocIndexTool{}, tool.AskUserTool{},
		tool.MemoryRecallTool{},
	} {
		reg.Register(td)
	}

	// Tool names that appear in prose but are not actual tool IDs.
	// These are common words in AGENT.md that match the bold/backtick pattern
	// but refer to concepts, parameters, or categories rather than tools.
	allowedNonTool := map[string]bool{
		"architecture":  true,
		"flow":          true,
		"convention":    true,
		"category":      true,
		"topic":         true,
		"subdir":        true,
		"git":           true,
		"embed":         true,
		"notes":         true,
		"archives":      true,
		"plan":          true,
		"task":          true,
	}

	// Extract tool names from **bold** markers (must match word boundary).
	boldRe := regexp.MustCompile(`\*\*([a-z_][a-z0-9_]*)\*\*`)
	// Extract tool names from `code` inline markers — scan for backtick pairs.
	backtickRe := regexp.MustCompile("(?s)`([a-z_][a-z0-9_]*)(\\()?[` ]")

	seen := make(map[string]bool)
	var missing []string

	for _, re := range []*regexp.Regexp{boldRe, backtickRe} {
		matches := re.FindAllStringSubmatch(raw, -1)
		for _, m := range matches {
			name := m[1]
			if seen[name] || allowedNonTool[name] {
				continue
			}
			seen[name] = true
			if tool.CanonicalName(name) != name && reg.Get(tool.CanonicalName(name)) != nil {
				continue // will be resolved via canonicalization
			}
			if reg.Get(name) == nil {
				missing = append(missing, name)
			}
		}
	}

	if len(missing) > 0 {
		t.Errorf("tool names in AGENT.md not found in registry: %v\n"+
			"These may be stale references after a rename.", missing)
	}
}
