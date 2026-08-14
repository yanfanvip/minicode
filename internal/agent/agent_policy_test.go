package agent

import (
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/tool"
)

func TestChatAgentIsReadOnly(t *testing.T) {
	for _, tid := range []string{"bash", "write", "edit"} {
		if ChatAgent.HasTool(tid) {
			t.Errorf("ChatAgent must not have %q (read-only mode)", tid)
		}
	}
	for _, tid := range []string{"read", "glob", "grep"} {
		if !ChatAgent.HasTool(tid) {
			t.Errorf("ChatAgent should keep read tool %q", tid)
		}
	}
}

func TestPlanAgentIsReadOnly(t *testing.T) {
	for _, tid := range []string{"bash", "write", "edit"} {
		if PlanAgent.HasTool(tid) {
			t.Errorf("PlanAgent must not have %q (planning must not execute)", tid)
		}
	}
	for _, tid := range []string{"read", "glob", "grep", "submit_plan", "read_plan", "edit_plan"} {
		if !PlanAgent.HasTool(tid) {
			t.Errorf("PlanAgent should keep planning tool %q", tid)
		}
	}
	if PlanAgent.AllowMCP {
		t.Fatal("PlanAgent must not allow MCP side effects")
	}
}

func TestBreakdownAgentDoesNotImplement(t *testing.T) {
	for _, tid := range []string{"bash", "write", "edit"} {
		if BreakdownAgent.HasTool(tid) {
			t.Errorf("BreakdownAgent must not have %q", tid)
		}
	}
	if !BreakdownAgent.HasTool("submit_task_breakdown") {
		t.Fatal("BreakdownAgent must keep submit_task_breakdown")
	}
}

func TestAllowMCPByAgent(t *testing.T) {
	want := map[string]bool{
		"build":     true,
		"task":      true,
		"plan":      false,
		"note":      true,
		"search":    true,
		"chat":      false,
		"breakdown": false,
		"index":     false,
		"callgraph": false,
	}
	for _, a := range allAgents() {
		got := a.AllowMCP
		if got != want[a.ID] {
			t.Errorf("agent %q AllowMCP=%v, want %v", a.ID, got, want[a.ID])
		}
	}
}

func TestAuthorizeToolCall_MCPRequiresAllowMCP(t *testing.T) {
	if err := authorizeToolCall(ChatAgent, "some_mcp_tool", true); err == nil {
		t.Fatal("chat must reject MCP tools")
	}
	if err := authorizeToolCall(BuildAgent, "some_mcp_tool", true); err != nil {
		t.Fatalf("build should allow MCP: %v", err)
	}
}

func TestAuthorizeToolCall_BuiltinWhitelist(t *testing.T) {
	if err := authorizeToolCall(ChatAgent, "write", false); err == nil {
		t.Fatal("chat must reject write")
	}
	if err := authorizeToolCall(ChatAgent, "read", false); err != nil {
		t.Fatalf("chat should allow read: %v", err)
	}
	if err := authorizeToolCall(BuildAgent, "Bash", false); err != nil {
		t.Fatalf("build should allow bash via canonical name: %v", err)
	}
}

func TestShouldPublishAskUserWaiting(t *testing.T) {
	if !shouldPublishAskUserWaiting("ask_user") {
		t.Fatal("ask_user should publish waiting event")
	}
	if shouldPublishAskUserWaiting("bash") {
		t.Fatal("bash must not publish ask_user.waiting")
	}
	if !shouldPublishAskUserWaiting(tool.CanonicalName("Ask_User")) {
		t.Fatal("canonical Ask_User should publish waiting event")
	}
}

func TestPlanAgentRequiresRevisionFromPersistedPlan(t *testing.T) {
	for _, rule := range []string{
		"已有方案后的每轮追问必须先调用 read_plan",
		"不得用本轮回答覆盖方案",
		"若用户仅询问或讨论，则只在聊天中回答，不修改方案",
		"缺关键信息时必须调用 ask_user",
		"禁止在对话中“开始实现”",
	} {
		if !strings.Contains(PlanAgent.System, rule) {
			t.Errorf("PlanAgent revision policy missing %q", rule)
		}
	}
}
