package agent

import (
	"strings"
	"testing"
)

func TestSubstituteProjectIndexWhenAgentMD(t *testing.T) {
	// For unified roles, projectIndexPrompt now returns projectIndexRefWhenAgentMD directly,
	// so substituteProjectIndexWhenAgentMD is a no-op (replaces self with self).
	for _, role := range []string{"chat", "build", "plan"} {
		full := "header\n\n" + projectIndexPrompt(role) + "\n## 规则"
		out := substituteProjectIndexWhenAgentMD(full, role, true)
		if out != full {
			t.Fatalf("%s: should be no-op when projectIndexPrompt already returns ref block", role)
		}
	}

	// For breakdown, the full workflow block should NOT be substituted.
	full := "header\n\n" + projectIndexPrompt("breakdown") + "\n## 规则"
	unchanged := substituteProjectIndexWhenAgentMD(full, "breakdown", true)
	if unchanged != full {
		t.Fatal("breakdown should not substitute project index")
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
		t.Fatal("unified prompt should mention source read")
	}
	if !strings.Contains(chat, "AGENT.md") {
		t.Fatal("unified prompt should reference AGENT.md")
	}
}

func TestToolCallAndSessionSummaryPromptBehavior(t *testing.T) {
	if !strings.Contains(parallelToolCallsPrompt(), "已有上下文") {
		t.Fatal("parallel prompt should prefer existing context before tool calls")
	}
	if !strings.Contains(parallelToolCallsPrompt(), "停止探索并回复") {
		t.Fatal("parallel prompt should stop exploration once information is sufficient")
	}

	summary := sessionSummaryPrompt()
	if !strings.Contains(summary, "仅复杂任务") || !strings.Contains(summary, "关键节点") {
		t.Fatal("progress prompt should limit updates to complex-task milestones")
	}
	if !strings.Contains(summary, "会话结束且产生可复用任务结果") {
		t.Fatal("final summary should be conditional and end-of-session only")
	}
	if strings.Contains(summary, "任务总结（会话结束前必须执行）") {
		t.Fatal("summary prompt should not imply a mandatory per-turn tool obligation")
	}
}

func TestStripRedundantExplorationPrompts(t *testing.T) {
	// When AGENT.md present, projectNotesPrompt should be stripped
	system := "head\n\n" + projectIndexRefWhenAgentMD + "\n\n" + projectNotesPrompt(false)
	out := stripRedundantExplorationPrompts(system, "chat", true)
	if strings.Contains(out, "## 项目笔记") {
		t.Fatal("should strip project notes when AGENT.md present")
	}
	unchanged := stripRedundantExplorationPrompts(system, "chat", false)
	if unchanged != system {
		t.Fatal("should not strip without AGENT.md")
	}
}
