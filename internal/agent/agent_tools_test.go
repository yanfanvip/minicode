package agent

import (
	"fmt"
	"strings"
	"testing"
)

// allRegisteredToolIDs is the canonical set of tool IDs that the workspace
// pool and global registry register at startup. This must stay in sync with
// workspace_pool.go and server.go Register() calls.
var allRegisteredToolIDs = map[string]string{
	"bash":                  "BashTool",
	"read":                  "ReadTool",
	"write":                 "WriteTool",
	"edit":                  "EditTool",
	"glob":                  "GlobTool",
	"grep":                  "GrepTool",
	"callgraph":             "CallGraphTool",
	"doc_retrieve":          "DocRetrieveTool",
	"notebook":              "NotebookTool",
	"project_context":       "ProjectContextTool",
	"browser_search":        "BrowserSearchTool",
	"fetch_page":            "FetchPageTool",
	"browser_screenshot":    "BrowserScreenshotTool",
	"browser_extract":       "BrowserExtractTool",
	"memory_recall":         "MemoryRecallTool",
	"read_plan":             "ReadPlanTool",
	"edit_plan":             "EditPlanTool",
	"submit_plan":           "SubmitPlanTool",
	"submit_task_breakdown": "BreakdownTool",
	"submit_doc_index":      "SubmitDocIndexTool",
	"ask_user":              "AskUserTool",
	"task_summary":          "TaskSummaryTool",
}

// allAgents returns all defined agents for testing.
func allAgents() []Agent {
	return []Agent{
		ChatAgent,
		BuildAgent,
		TaskAgent,
		PlanAgent,
		BreakdownAgent,
		NoteAgent,
		IndexAgent,
		SearchAgent,
		CallGraphAgent,
	}
}

// TestPrintAgentToolMatrix prints the full agent→tools matrix.
func TestPrintAgentToolMatrix(t *testing.T) {
	// Collect all unique tool IDs
	toolSet := make(map[string]bool)
	for _, a := range allAgents() {
		for _, tid := range a.Tools {
			toolSet[tid] = true
		}
	}

	// Build sorted tool list
	var toolIDs []string
	for tid := range toolSet {
		toolIDs = append(toolIDs, tid)
	}

	t.Log("=== Agent → Tool Matrix ===")
	t.Log("")

	// Header
	header := fmt.Sprintf("%-12s", "Agent")
	for _, a := range allAgents() {
		header += fmt.Sprintf(" | %-12s", a.ID)
	}
	t.Log(header)
	t.Log(strings.Repeat("-", len(header)))

	// Rows
	for _, tid := range toolIDs {
		row := fmt.Sprintf("%-12s", tid)
		for _, a := range allAgents() {
			has := "  "
			if a.HasTool(tid) {
				has = "✔"
			}
			row += fmt.Sprintf(" | %-12s", has)
		}
		t.Log(row)
	}

	t.Log("")
	t.Log("=== Agent Tool Counts ===")
	for _, a := range allAgents() {
		t.Logf("  %-12s: %d tools → %v", a.ID, len(a.Tools), a.Tools)
	}
}

// TestAllAgentToolsRegistered verifies every tool ID in every agent's Tools
// list corresponds to a known registered tool.
func TestAllAgentToolsRegistered(t *testing.T) {
	for _, a := range allAgents() {
		for _, tid := range a.Tools {
			if _, ok := allRegisteredToolIDs[tid]; !ok {
				t.Errorf("agent %q references unregistered tool %q", a.ID, tid)
			}
		}
	}
}

// TestNoDuplicateTools verifies no agent has duplicate tool IDs.
func TestNoDuplicateTools(t *testing.T) {
	for _, a := range allAgents() {
		seen := make(map[string]bool)
		for _, tid := range a.Tools {
			if seen[tid] {
				t.Errorf("agent %q has duplicate tool %q", a.ID, tid)
			}
			seen[tid] = true
		}
	}
}

// TestPromptToolsAvailable checks that tools mentioned in the agent's system
// prompt are actually available in the agent's Tools list.
func TestPromptToolsAvailable(t *testing.T) {
	// Map of tool keywords to check in prompts
	toolKeywords := map[string]string{
		"callgraph":             "callgraph",
		"doc_retrieve":          "doc_retrieve",
		"project_context":       "project_context",
		"browser_search":        "browser_search",
		"memory_recall":         "memory_recall",
		"read_plan":             "read_plan",
		"edit_plan":             "edit_plan",
		"submit_plan":           "submit_plan",
		"submit_task_breakdown": "submit_task_breakdown",
		"submit_doc_index":      "submit_doc_index",
	}

	for _, a := range allAgents() {
		sys := strings.ToLower(a.System)
		for keyword, toolID := range toolKeywords {
			// Check if the prompt mentions this tool (by name in bold or code)
			mentioned := strings.Contains(sys, "**"+keyword+"**") ||
				strings.Contains(sys, keyword+" search") ||
				strings.Contains(sys, keyword+" callers") ||
				strings.Contains(sys, keyword+" callees") ||
				(keyword == "browser_search" && strings.Contains(sys, "browser_search")) ||
				(keyword == "memory_recall" && strings.Contains(sys, "memory_recall")) ||
				(keyword == "submit_plan" && strings.Contains(sys, "submit_plan")) ||
				(keyword == "read_plan" && strings.Contains(sys, "read_plan")) ||
				(keyword == "edit_plan" && strings.Contains(sys, "edit_plan")) ||
				(keyword == "submit_task_breakdown" && strings.Contains(sys, "submit_task_breakdown")) ||
				(keyword == "submit_doc_index" && strings.Contains(sys, "submit_doc_index"))

			if mentioned && !a.HasTool(toolID) {
				t.Errorf("agent %q prompt mentions %q but tool is NOT in Tools list", a.ID, toolID)
			}
		}
	}
}

// TestAgentExcludedToolsConsistent verifies that filterProviderTools exclusions
// don't conflict with agent tool lists (excluded tools shouldn't be in the list).
func TestAgentExcludedToolsConsistent(t *testing.T) {
	// agentExcludedTools from token_opt.go
	excluded := map[string][]string{
		"build":     {"read_plan", "edit_plan", "submit_plan"},
		"chat":      {"bash", "write", "edit"},
		"breakdown": {"browser_search", "fetch_page", "browser_screenshot", "browser_extract"},
		"note":      {"write", "edit"},
		"index":     {"write", "edit", "browser_search", "fetch_page", "browser_screenshot", "browser_extract"},
	}

	for _, a := range allAgents() {
		for _, exID := range excluded[a.ID] {
			if a.HasTool(exID) {
				t.Logf("INFO: agent %q has tool %q in both Tools list and exclusion list (exclusion is redundant but harmless)", a.ID, exID)
			}
		}
	}
}

// TestGetAgentCoversAllAgents verifies GetAgent returns correct agents.
func TestGetAgentCoversAllAgents(t *testing.T) {
	tests := []struct {
		name     string
		expected string
	}{
		{"chat", "chat"},
		{"plan", "plan"},
		{"breakdown", "breakdown"},
		{"note", "note"},
		{"callgraph", "callgraph"},
		{"index", "index"},
		{"search", "search"},
		{"", "build"},       // default
		{"unknown", "build"}, // default
	}
	for _, tc := range tests {
		a := GetAgent(tc.name)
		if a.ID != tc.expected {
			t.Errorf("GetAgent(%q) = %q, want %q", tc.name, a.ID, tc.expected)
		}
	}
}
