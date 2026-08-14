package plan

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestRenderDocumentUsesPersistedDraft(t *testing.T) {
	messages := assistantMessages(t, "这只是后续讨论，不是方案")
	p := &Plan{DraftContent: "# 已确认方案\n\n保留原方案"}

	got := RenderDocument(p, messages, nil)

	if !strings.Contains(got, "保留原方案") {
		t.Fatalf("document must contain persisted draft, got %q", got)
	}
	if strings.Contains(got, "后续讨论") {
		t.Fatalf("document must not contain assistant conversation, got %q", got)
	}
}

func TestRenderDocumentDoesNotPromoteAssistantReply(t *testing.T) {
	got := RenderDocument(&Plan{}, assistantMessages(t, "# 看似完整的聊天回答"), nil)

	if strings.Contains(got, "看似完整的聊天回答") {
		t.Fatalf("assistant reply must not become the plan document, got %q", got)
	}
	if !strings.Contains(got, "no draft yet") {
		t.Fatalf("missing draft should render the planning placeholder, got %q", got)
	}
}

func assistantMessages(t *testing.T, text string) []*session.MessageWithParts {
	t.Helper()
	data, err := json.Marshal(session.TextPartData{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return []*session.MessageWithParts{{
		Info:  session.MessageInfo{Role: session.RoleAssistant},
		Parts: []session.Part{{Type: session.PartText, Data: data}},
	}}
}
