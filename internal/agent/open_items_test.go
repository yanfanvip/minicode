package agent

import (
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func openItem(kind, id, content, title string) *session.OpenItem {
	return &session.OpenItem{
		SessionItem:  session.SessionItem{ID: id, Kind: kind, Content: content, Status: session.ItemStatusOpen},
		SessionTitle: title,
	}
}

func TestOpenItemsBlock_Empty(t *testing.T) {
	if got := openItemsBlock(nil); got != "" {
		t.Fatalf("expected empty block, got %q", got)
	}
}

func TestOpenItemsBlock_Format(t *testing.T) {
	got := openItemsBlock([]*session.OpenItem{
		openItem(session.ItemKindIssue, "itm_a", "SSE 解析偶发断流", "修复流式输出"),
		openItem(session.ItemKindTodo, "itm_b", "补回归测试", ""),
	})
	for _, want := range []string{
		"- [issue][itm_a] SSE 解析偶发断流（会话「修复流式输出」）",
		"- [todo][itm_b] 补回归测试",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing line %q in:\n%s", want, got)
		}
	}
}

func TestOpenItemsBlock_TruncatesContentAndTitle(t *testing.T) {
	long := strings.Repeat("长", 500)
	got := openItemsBlock([]*session.OpenItem{
		openItem(session.ItemKindInfo, "itm_a", long, strings.Repeat("题", 60)),
	})
	line := strings.SplitN(got, "\n", 2)[0]
	if len([]rune(line)) > openItemChars+openItemTitleChars+32 {
		t.Fatalf("line not truncated: %d runes", len([]rune(line)))
	}
}

func TestOpenItemsBlock_TruncatesTotal(t *testing.T) {
	var items []*session.OpenItem
	for i := 0; i < 20; i++ {
		items = append(items, openItem(session.ItemKindTodo, "itm_a", strings.Repeat("x", openItemChars), "t"))
	}
	got := openItemsBlock(items)
	if len([]rune(got)) > openItemsChars {
		t.Fatalf("block exceeds budget: %d runes", len([]rune(got)))
	}
}
