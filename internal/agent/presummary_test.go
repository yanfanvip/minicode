package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestNeedsPreSummary(t *testing.T) {
	prior := []*session.MessageWithParts{
		textMsg(session.RoleUser, "先帮我看看 loop.go"),
		textMsg(session.RoleAssistant, "好的，我看过了"),
		textMsg(session.RoleUser, "placeholder"), // current question overwritten per case
	}

	withQ := func(q string) []*session.MessageWithParts {
		h := make([]*session.MessageWithParts, len(prior))
		copy(h, prior)
		h[2] = textMsg(session.RoleUser, q)
		return h
	}

	tests := []struct {
		name string
		q    string
		hist []*session.MessageWithParts
		want bool
	}{
		{"no history", "继续优化", nil, false},
		{"only current user", "继续优化", []*session.MessageWithParts{textMsg(session.RoleUser, "继续优化")}, false},
		{"continue word", "继续刚才的优化", withQ("继续刚才的优化"), true},
		{"ref word", "那个函数怎么改", withQ("那个函数怎么改"), true},
		{"code keyword", "请帮我修复报错", withQ("请帮我修复报错"), true},
		{"short unrelated", "天气如何", withQ("天气如何"), false},
		{"default long", "帮我从整体上重新梳理一下当前进度并给出下一步建议", withQ("帮我从整体上重新梳理一下当前进度并给出下一步建议"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := needsPreSummary(tt.q, tt.hist)
			if got != tt.want {
				t.Fatalf("needsPreSummary(%q) = %v, want %v", tt.q, got, tt.want)
			}
		})
	}
}

func TestStripLastQAFromMemory(t *testing.T) {
	in := "### Topic\nfoo\n\n### Last Response\nhello\n\n### Last Question\nworld"
	got := stripLastQAFromMemory(in)
	if got != "### Topic\nfoo" {
		t.Fatalf("got %q", got)
	}
	if stripLastQAFromMemory("only facts") != "only facts" {
		t.Fatalf("should keep plain memory")
	}
	if stripLastQAFromMemory("") != "" {
		t.Fatalf("empty")
	}
}

func TestFormatAndCapTaskContext(t *testing.T) {
	formatted := formatTaskContextAddendum("### Goal\ndo stuff")
	if !strings.Contains(formatted, taskContextHeader) {
		t.Fatalf("missing header: %s", formatted)
	}
	again := formatTaskContextAddendum(formatted)
	if strings.Count(again, taskContextHeader) != 1 {
		t.Fatalf("header duplicated: %s", again)
	}
	long := strings.Repeat("字", MaxTaskContextChars+100)
	capped := capTaskContextText(long)
	if len(capped) > MaxTaskContextChars+80 {
		t.Fatalf("cap failed: %d", len(capped))
	}
}

func TestMergeTaskContextIntoCompactionSummary(t *testing.T) {
	existing := formatSummaryAddendum("old history summary")
	task := formatTaskContextAddendum("### Goal\nfinish presummary")
	merged := mergeCompactionSummary(existing, task)
	if !strings.Contains(merged, "old history summary") {
		t.Fatalf("lost prior summary: %s", merged)
	}
	if !strings.Contains(merged, taskContextHeader) {
		t.Fatalf("missing task context: %s", merged)
	}
}

func TestRenderPriorHistoryForPreSummary(t *testing.T) {
	hist := []*session.MessageWithParts{
		textMsg(session.RoleUser, "请读 loop.go"),
		textMsg(session.RoleAssistant, "已阅读"),
		textMsg(session.RoleUser, "继续改"),
	}
	out := renderPriorHistoryForPreSummary(hist)
	if !strings.Contains(out, "请读 loop.go") {
		t.Fatalf("expected prior user text, got %q", out)
	}
	if strings.Contains(out, "继续改") {
		t.Fatalf("should not include current question: %q", out)
	}
}

func TestConvertMessagesSendsPreSummaryAsAssistantText(t *testing.T) {
	title := "任务上下文提取"
	out := "### Goal\nfix bug"
	toolData, _ := json.Marshal(session.ToolPartData{
		Tool:   preSummaryToolName,
		CallID: "msg_presummary",
		State: session.ToolState{
			Status: session.ToolCompleted,
			Title:  &title,
			Output: &out,
		},
	})
	msgs := []*session.MessageWithParts{
		textMsg(session.RoleUser, "继续修这个 bug"),
		{
			Info: session.MessageInfo{Role: session.RoleAssistant},
			Parts: []session.Part{{
				Type: session.PartTool,
				Data: toolData,
			}},
		},
		textMsg(session.RoleAssistant, "好的，开始修"),
	}
	got := convertMessages(msgs, messageConvertOpts{})
	if len(got) != 3 {
		t.Fatalf("expected 3 provider messages (user + pre_summary text + assistant), got %d: %+v", len(got), got)
	}
	for _, m := range got {
		if len(m.ToolCalls) > 0 {
			t.Fatalf("pre_summary must not become tool_calls: %s", m.ToolCalls)
		}
	}
	if got[0].Role != "user" || got[1].Role != "assistant" || got[2].Role != "assistant" {
		t.Fatalf("unexpected roles: %s %s %s", got[0].Role, got[1].Role, got[2].Role)
	}
	var preText string
	if err := json.Unmarshal(got[1].Content, &preText); err != nil {
		t.Fatalf("unmarshal pre_summary content: %v", err)
	}
	if !strings.Contains(preText, "【任务上下文提取】") || !strings.Contains(preText, "### Goal\nfix bug") {
		t.Fatalf("pre_summary text not sent to model: %q", preText)
	}
}

func TestIsPreSummaryMessage(t *testing.T) {
	title := "任务上下文提取"
	out := "ctx"
	toolData, _ := json.Marshal(session.ToolPartData{
		Tool:   preSummaryToolName,
		CallID: "c1",
		State:  session.ToolState{Status: session.ToolCompleted, Title: &title, Output: &out},
	})
	display := &session.MessageWithParts{
		Info:  session.MessageInfo{Role: session.RoleAssistant},
		Parts: []session.Part{{Type: session.PartTool, Data: toolData}},
	}
	if !isPreSummaryMessage(display) {
		t.Fatal("expected pre_summary message to be detected")
	}
	if isPreSummaryMessage(textMsg(session.RoleAssistant, "hello")) {
		t.Fatal("plain assistant text must not be treated as pre_summary")
	}
}

func textMsg(role session.MessageRole, text string) *session.MessageWithParts {
	data, _ := json.Marshal(session.TextPartData{Text: text})
	return &session.MessageWithParts{
		Info: session.MessageInfo{Role: role},
		Parts: []session.Part{{
			Type: session.PartText,
			Data: data,
		}},
	}
}

func TestExtractTaskContextFromSummary(t *testing.T) {
	tests := []struct {
		name    string
		summary string
		want    string
	}{
		{
			name:    "empty summary",
			summary: "",
			want:    "",
		},
		{
			name:    "no task context section",
			summary: "### Goal\nfoo\n\n### Progress\nbar",
			want:    "",
		},
		{
			name:    "has task context in middle",
			summary: "### Goal\nfoo\n\n## Task Context\n- 待选方案A\n- 遗留问题X\n\n### Progress\nbar",
			want:    "## Task Context\n- 待选方案A\n- 遗留问题X",
		},
		{
			name:    "task context at end",
			summary: "### Goal\nfoo\n\n## Task Context\n- 待选方案A\n- 遗留问题X",
			want:    "## Task Context\n- 待选方案A\n- 遗留问题X",
		},
		{
			name:    "only task context",
			summary: "## Task Context\n- 优化提示\n- 待办事项",
			want:    "## Task Context\n- 优化提示\n- 待办事项",
		},
		{
			name:    "task context with continuation",
			summary: "## Task Context\n重要信息\n\n## 其他\n更多内容",
			want:    "## Task Context\n重要信息",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractTaskContextFromSummary(tt.summary)
			if got != tt.want {
				t.Fatalf("extractTaskContextFromSummary() = %q, want %q", got, tt.want)
			}
		})
	}
}
