package agent

import (
	"strings"
	"testing"
)

func TestBreakdownPrompt_ChineseRules(t *testing.T) {
	prompt := BreakdownPrompt("## 目标\n实现 X", nil, nil)
	if strings.Contains(prompt, "任务分解规则") {
		t.Fatalf("rules should live in BreakdownAgent system, not user prompt")
	}
	if !strings.Contains(prompt, "submit_task_breakdown") {
		t.Fatalf("expected tool name preserved")
	}
	if !strings.Contains(prompt, "最终确认计划") {
		t.Fatalf("expected plan section in prompt")
	}
}
