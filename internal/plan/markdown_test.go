package plan

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

func TestFileName(t *testing.T) {
	p := &Plan{ID: "pln_abc", Title: "Add User Login"}
	if got := FileName(p); got != "add-user-login-pln_abc.md" {
		t.Fatalf("FileName() = %q", got)
	}
}

func TestRenderDocument_PrefersDraftContent(t *testing.T) {
	p := &Plan{
		ID:           "pln_draft",
		Title:        "Demo",
		DraftContent: "## 目标\n\n实现复古时钟\n",
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "现在我对项目结构已经清楚了。这是聊天里的废话。"})
	messages := []*session.MessageWithParts{{
		Info:  session.MessageInfo{Role: session.RoleAssistant},
		Parts: []session.Part{{Type: session.PartText, Data: textData}},
	}}
	out := RenderDocument(p, messages, nil)
	if !strings.Contains(out, "## 目标") {
		t.Fatalf("expected draft content in output:\n%s", out)
	}
	if strings.Contains(out, "现在我对项目结构") {
		t.Fatalf("should not fall back to assistant chat:\n%s", out)
	}
}

func TestRenderDocument_IncludesLatestAssistantPlan(t *testing.T) {
	p := &Plan{
		ID:        "pln_1",
		Title:     "Demo",
		Status:    StatusOpen,
		CreatedAt: 1_700_000_000_000,
		UpdatedAt: 1_700_000_100_000,
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "**Goal** — ship feature X"})
	messages := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{Role: session.RoleAssistant},
			Parts: []session.Part{{
				Type: session.PartText,
				Data: textData,
			}},
		},
	}
	out := RenderDocument(p, messages, nil)
	for _, want := range []string{"**Goal** — ship feature X"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
	for _, absent := range []string{"**Status**:", "## Plan", "# Demo"} {
		if strings.Contains(out, absent) {
			t.Fatalf("unexpected %q in output:\n%s", absent, out)
		}
	}
}

func TestRenderDocument_IncludesTasksWhenPresent(t *testing.T) {
	p := &Plan{ID: "pln_2", Title: "Demo", Status: StatusLocked, CreatedAt: 1, UpdatedAt: 2}
	tasks := []*task.Task{{
		Title:       "Task one",
		Description: "Do the thing",
		Effort:      "S",
		Complexity:  "low",
		Status:      task.StatusPending,
	}}
	out := RenderDocument(p, nil, tasks)
	for _, want := range []string{"## Tasks", "Task one", "Do the thing"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in output:\n%s", want, out)
		}
	}
}
