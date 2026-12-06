package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// toolCallPart builds an assistant-side tool part (a declared tool call).
func toolCallPart(tool, callID, input string) []byte {
	b, _ := json.Marshal(session.ToolPartData{
		Tool:   tool,
		CallID: callID,
		State: session.ToolState{
			Status: session.ToolCompleted,
			Input:  json.RawMessage(input),
		},
	})
	return b
}

// toolResultPart builds a user-side tool part (the tool result).
func toolResultPart(tool, callID, output string) []byte {
	b, _ := json.Marshal(session.ToolPartData{
		Tool:   tool,
		CallID: callID,
		State: session.ToolState{
			Status: session.ToolCompleted,
			Input:  json.RawMessage(`{}`),
			Output: &output,
		},
	})
	return b
}

func parsedToolCallIDs(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var calls []oaiToolCall
	if err := json.Unmarshal(raw, &calls); err != nil {
		t.Fatalf("unmarshal tool_calls: %v", err)
	}
	ids := make([]string, 0, len(calls))
	for _, c := range calls {
		ids = append(ids, c.ID)
	}
	return ids
}

// TestConvertMessages_DanglingToolChainGetsPlaceholder reproduces the DeepSeek
// 400 "An assistant message with 'tool_calls' must be followed by tool messages
// responding to each 'tool_call_id'": an interrupted tool chain (results never
// written) must be answered with placeholder tool messages instead of dangling.
func TestConvertMessages_DanglingToolChainGetsPlaceholder(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("跑个任务")},
		}},
		// Tool calls whose results never arrived (run cancelled mid-chain),
		// abandoned by a new user input.
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartTool, Data: toolCallPart("bash", "call_1", `{"command":"ls"}`)},
			{Type: session.PartTool, Data: toolCallPart("read", "call_2", `{"path":"a.txt"}`)},
		}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("换个方向")},
		}},
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("好的")},
		}},
	}

	out := convertMessages(msgs, messageConvertOpts{})
	assertToolPairing(t, out)

	// Both declared ids must be answered by placeholder tool messages placed
	// after the assistant tool_calls message and before the next user message.
	var tcIdx, toolIdx []int
	for i, m := range out {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			tcIdx = append(tcIdx, i)
		}
		if m.Role == "tool" {
			toolIdx = append(toolIdx, i)
		}
	}
	if len(tcIdx) != 1 {
		t.Fatalf("want 1 tool_calls message, got %d: %+v", len(tcIdx), out)
	}
	if len(toolIdx) != 2 {
		t.Fatalf("want 2 placeholder tool messages, got %d: %+v", len(toolIdx), out)
	}
	if toolIdx[0] != tcIdx[0]+1 || toolIdx[1] != tcIdx[0]+2 {
		t.Fatalf("placeholders must directly follow the tool_calls message: %v", toolIdx)
	}
	for _, i := range toolIdx {
		var content string
		if err := json.Unmarshal(out[i].Content, &content); err != nil || content != missingToolResultText {
			t.Fatalf("placeholder #%d content = %q, want missingToolResultText", i, content)
		}
	}
}

// TestConvertMessages_PartialToolResultsOnlyFillMissing verifies only the
// unanswered call gets a placeholder and real results keep their bytes.
func TestConvertMessages_PartialToolResultsOnlyFillMissing(t *testing.T) {
	output := "real output"
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("hi")},
		}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartTool, Data: toolCallPart("bash", "call_ok", `{"command":"ls"}`)},
			{Type: session.PartTool, Data: toolCallPart("bash", "call_lost", `{"command":"pwd"}`)},
		}},
		// Only one result arrived (the other chain died on cancel).
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartTool, Data: toolResultPart("bash", "call_ok", output)},
		}},
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("done")},
		}},
	}

	out := convertMessages(msgs, messageConvertOpts{})
	assertToolPairing(t, out)

	var gotOutput, gotPlaceholder int
	for _, m := range out {
		if m.Role != "tool" {
			continue
		}
		var content string
		_ = json.Unmarshal(m.Content, &content)
		switch m.ToolCallID {
		case "call_ok":
			if content != output {
				t.Fatalf("real result rewritten: %q", content)
			}
			gotOutput++
		case "call_lost":
			if content != missingToolResultText {
				t.Fatalf("missing call not filled with placeholder: %q", content)
			}
			gotPlaceholder++
		}
	}
	if gotOutput != 1 || gotPlaceholder != 1 {
		t.Fatalf("want 1 real + 1 placeholder, got %d + %d", gotOutput, gotPlaceholder)
	}
}

// TestConvertMessages_OrphanToolResultDropped verifies a role=tool message whose
// id was never declared (empty CallID / dropped call) is not sent — strict
// endpoints 400 on tool messages without a matching tool_call_id too.
func TestConvertMessages_OrphanToolResultDropped(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("hi")},
		}},
		// Legacy corruption: tool call lost its CallID but the result kept a
		// different id — the result has no matching declaration.
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("thinking...")},
		}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartTool, Data: toolResultPart("bash", "ghost_call", "orphan")},
		}},
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("final")},
		}},
	}

	out := convertMessages(msgs, messageConvertOpts{})
	assertToolPairing(t, out)
	for _, m := range out {
		if m.Role == "tool" {
			t.Fatalf("orphan tool message survived: %+v", m)
		}
	}
}

// TestSanitizeToolPairing_WellPairedUnchanged is the KV-cache safety net: a
// healthy history must pass through byte-identical.
func TestSanitizeToolPairing_WellPairedUnchanged(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("hi")},
		}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartTool, Data: toolCallPart("bash", "call_1", `{"command":"ls"}`)},
		}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartTool, Data: toolResultPart("bash", "call_1", "ok")},
		}},
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("done")},
		}},
	}

	out := convertMessages(msgs, messageConvertOpts{})
	assertToolPairing(t, out)
	if len(out) != 4 {
		t.Fatalf("well-paired history must not change shape, got %d messages: %+v", len(out), out)
	}
	if out[1].Role != "assistant" || out[2].Role != "tool" || out[2].ToolCallID != "call_1" {
		t.Fatalf("pairing mangled: %+v", out)
	}
}

// assertToolPairing checks the invariants DeepSeek enforces: every declared
// tool_call_id is answered exactly once, and every role=tool message answers a
// declaration from a preceding assistant message.
func assertToolPairing(t *testing.T, msgs []provider.ModelMessage) {
	t.Helper()
	answered := make(map[string]bool)
	for i, m := range msgs {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			for _, id := range parsedToolCallIDs(t, m.ToolCalls) {
				found := false
				for j := i + 1; j < len(msgs); j++ {
					if msgs[j].Role == "tool" && msgs[j].ToolCallID == id {
						found = true
						break
					}
					if msgs[j].Role == "assistant" && len(msgs[j].ToolCalls) > 0 {
						break
					}
				}
				if !found {
					t.Errorf("assistant #%d tool_call %q has no following tool message", i, id)
				}
			}
		}
		if m.Role == "tool" {
			id := m.ToolCallID
			if strings.TrimSpace(id) == "" {
				t.Errorf("tool message #%d has empty tool_call_id", i)
			}
			if answered[id] {
				t.Errorf("tool_call_id %q answered twice", id)
			}
			answered[id] = true
		}
	}
}
