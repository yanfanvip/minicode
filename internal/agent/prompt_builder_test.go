package agent

import (
	"strings"
	"testing"
)

func TestSubstituteProjectIndexWhenAgentMD(t *testing.T) {
	full := "header\n\n" + projectIndexPrompt("chat") + "\n## 规则"
	out := substituteProjectIndexWhenAgentMD(full, "chat", true)
	if out == full {
		t.Fatal("expected substitution when AGENT.md present")
	}
	if !strings.Contains(out, "AGENT.md") || !strings.Contains(out, "## 规则") {
		t.Fatalf("unexpected output: %q", out)
	}
	if !strings.Contains(out, "read 源码") {
		t.Fatal("substituted ref should mention source read")
	}
	unchanged := substituteProjectIndexWhenAgentMD(full, "breakdown", true)
	if unchanged != full {
		t.Fatal("breakdown should not substitute project index")
	}
	for _, role := range []string{"build", "plan"} {
		roleFull := "header\n\n" + projectIndexPrompt(role) + "\n## 规则"
		roleOut := substituteProjectIndexWhenAgentMD(roleFull, role, true)
		if roleOut == roleFull {
			t.Fatalf("%s should substitute when AGENT.md present", role)
		}
	}
}

func TestUnifiedExplorationPrompt_ChatBuildPlanEqual(t *testing.T) {
	chat := projectIndexPrompt("chat")
	build := projectIndexPrompt("build")
	plan := projectIndexPrompt("plan")
	if chat != build || build != plan {
		t.Fatal("chat, build, plan should share identical exploration workflow prompt")
	}
	if !strings.Contains(chat, "read 源码") {
		t.Fatal("unified prompt should allow source read")
	}
	if !strings.Contains(chat, "doc_retrieve") {
		t.Fatal("unified prompt should use doc_retrieve")
	}
	if !strings.Contains(chat, "以源码为准") {
		t.Fatal("unified prompt should define doc-code conflict resolution")
	}
}

func TestStripRedundantExplorationPrompts(t *testing.T) {
	system := "head\n\n" + unifiedExplorationWorkflowPrompt() + "\n\n" + projectNotesPrompt(false)
	out := stripRedundantExplorationPrompts(system, "chat", true)
	if strings.Contains(out, "## 项目笔记") {
		t.Fatal("should strip project notes when AGENT.md present")
	}
	unchanged := stripRedundantExplorationPrompts(system, "chat", false)
	if unchanged != system {
		t.Fatal("should not strip without AGENT.md")
	}
}
