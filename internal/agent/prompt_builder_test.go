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
	if !strings.Contains(summary, "多步/复杂任务先建 TODO 清单") {
		t.Fatal("prompt should require a TODO checklist for multi-step tasks")
	}
	if !strings.Contains(summary, "每完成一项立即") || !strings.Contains(summary, `"action":"done"`) {
		t.Fatal("prompt should require closing checklist items as they finish")
	}
	if !strings.Contains(summary, "简单问答、纯探索、信息/调查类任务不要建清单") {
		t.Fatal("prompt should not ask for a checklist on trivial tasks")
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

func TestBuildSystemPrompt_MemoryMDBodyStaysOutOfSystem(t *testing.T) {
	// MEMORY.md body is injected via L1's dynamic block; the system prompt
	// must keep only the hint line so BaseSystem stays stable across turns.
	agent := Agent{ID: "build", Name: "Build", System: "sys body", Tools: []string{"write"}}
	prompt := buildSystemPrompt(agent, "/w", "/w", true, "", true, nil, nil, 0, 0)
	if strings.Contains(prompt, "MEMORY.md（项目长期记忆）") {
		t.Fatal("MEMORY.md body must not be part of the system prompt")
	}
	missing := buildSystemPrompt(agent, "/w", "/w", true, "", false, nil, nil, 0, 0)
	if !strings.Contains(missing, "未找到 MEMORY.md") {
		t.Fatal("missing-MEMORY.md hint expected when file absent")
	}
	present := buildSystemPrompt(agent, "/w", "/w", true, "", true, nil, nil, 0, 0)
	if strings.Contains(present, "未找到 MEMORY.md") {
		t.Fatal("missing-MEMORY.md hint must not appear when file present")
	}
}
