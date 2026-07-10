package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestShouldInjectSessionDate(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("first")}}},
		{Info: session.MessageInfo{Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("ok")}}},
		{Info: session.MessageInfo{Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("second")}}},
	}
	if !shouldInjectSessionDate(msgs, 0) {
		t.Fatal("first turn should inject date")
	}
	if shouldInjectSessionDate(msgs, 2) {
		t.Fatal("second turn should not inject date")
	}
}

func TestCompressStaleToolResults(t *testing.T) {
	full := strings.Repeat("x", 500)
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "grep", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
	}
	out := compressStaleToolResults(msgs, 2)
	if len(out) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(out))
	}
	var first string
	_ = json.Unmarshal(out[0].Content, &first)
	if !strings.Contains(first, "已省略") {
		t.Fatalf("expected truncated first tool result, got %q", first)
	}
	var last string
	_ = json.Unmarshal(out[3].Content, &last)
	if last != full {
		t.Fatalf("expected last tool result preserved")
	}
}

func TestCapCompactionSummaryText(t *testing.T) {
	long := strings.Repeat("a", MaxSessionSummaryChars+1000)
	capped := capCompactionSummaryText(long)
	if len(capped) > MaxSessionSummaryChars+200 {
		t.Fatalf("summary not capped enough: %d", len(capped))
	}
}

func TestLimitSummarySections(t *testing.T) {
	sections := make([]string, 0, 10)
	sections = append(sections, summarySectionHeader)
	for i := 1; i <= 8; i++ {
		sections = append(sections, fmt.Sprintf("section %d", i))
	}
	long := strings.Join(sections, "\n\n---\n\n")
	limited := limitSummarySections(long, MaxSummarySections)
	parts := strings.Split(limited, "\n\n---\n\n")
	if len(parts) > MaxSummarySections {
		t.Fatalf("expected at most %d sections, got %d", MaxSummarySections, len(parts))
	}
	if !strings.Contains(limited, "section 8") {
		t.Fatal("should keep most recent section")
	}
}

func TestComposeL1Summary_MemoryOnly(t *testing.T) {
	got := composeL1Summary("fact one", "")
	if !strings.Contains(got, memoryL1Header) || !strings.Contains(got, "fact one") {
		t.Fatalf("unexpected memory L1: %q", got)
	}
}

func TestStripMemoryFromL1(t *testing.T) {
	full := composeL1Summary("mem", "compaction text")
	mem, comp := stripMemoryFromL1(full)
	if mem == "" || comp != "compaction text" {
		t.Fatalf("split failed: mem=%q comp=%q", mem, comp)
	}
	_, compOnly := stripMemoryFromL1("plain summary")
	if compOnly != "plain summary" {
		t.Fatalf("expected plain summary, got %q", compOnly)
	}
}

func TestExcerptPlanDraft(t *testing.T) {
	short := "## 目标\n实现 X"
	if got := excerptPlanDraft(short); got != short {
		t.Fatalf("short draft should be unchanged")
	}
	long := strings.Repeat("正文", 20000)
	got := excerptPlanDraft(long)
	if len(got) > MaxBreakdownDraftChars+300 {
		t.Fatalf("excerpt too long: %d", len(got))
	}
}

func TestFilterProviderTools_BuildExcludesPlanTools(t *testing.T) {
	tools := []provider.ToolDefinition{
		{Name: "read"},
		{Name: "submit_plan"},
		{Name: "read_plan"},
	}
	out := filterProviderTools("build", tools)
	for _, td := range out {
		if td.Name == "submit_plan" || td.Name == "read_plan" {
			t.Fatalf("build agent should not include %s", td.Name)
		}
	}
}

func TestShouldSkipTurnSummary(t *testing.T) {
	short := []provider.ModelMessage{
		{Role: "user", Content: mustJSONStr("hi")},
		{Role: "assistant", Content: mustJSONStr("hello")},
	}
	if !shouldSkipTurnSummary(short) {
		t.Fatal("short turn should skip summary")
	}
}

func jsonTextPart(text string) []byte {
	b, _ := json.Marshal(session.TextPartData{Text: text})
	return b
}

func mustJSONStr(s string) []byte {
	b, _ := json.Marshal(s)
	return b
}
