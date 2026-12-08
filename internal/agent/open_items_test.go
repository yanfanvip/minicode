package agent

import (
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func openItem(kind, id, content, title string) *session.OpenItem {
	return &session.OpenItem{
		SessionItem:  session.SessionItem{ID: id, Kind: kind, Content: content, Status: session.ItemStatusOpen, UpdatedAt: session.Now()},
		SessionTitle: title,
	}
}

func openItemAged(kind, id, content, title string, ageDays int64) *session.OpenItem {
	it := openItem(kind, id, content, title)
	it.UpdatedAt = session.Now() - ageDays*24*60*60*1000
	return it
}

func TestOpenItemsBlock_Aging(t *testing.T) {
	got := openItemsBlock([]*session.OpenItem{
		openItemAged(session.ItemKindTodo, "itm_fresh", "新鲜事项", "", 1),
		openItemAged(session.ItemKindTodo, "itm_stale", "旧事项", "", 10),
		openItemAged(session.ItemKindTodo, "itm_fold1", "被折叠1", "", 45),
		openItemAged(session.ItemKindTodo, "itm_fold2", "被折叠2", "", 60),
	})
	if !strings.Contains(got, "- [todo][itm_fresh] 新鲜事项") {
		t.Fatalf("fresh item missing or mis-aged:\n%s", got)
	}
	if strings.Contains(got, "[10天未动]") == false {
		t.Fatalf("stale marker missing:\n%s", got)
	}
	if strings.Contains(got, "itm_fold1") || strings.Contains(got, "被折叠") {
		t.Fatalf("old items must be folded:\n%s", got)
	}
	if !strings.Contains(got, "另有 2 条超过 30 天未动的旧事项") {
		t.Fatalf("fold line missing:\n%s", got)
	}
}

func TestOpenItemsBlock_LegacyTimestampStaysFresh(t *testing.T) {
	it := openItem(session.ItemKindTodo, "itm_legacy", "无时间戳", "")
	it.UpdatedAt = 0
	got := openItemsBlock([]*session.OpenItem{it})
	if !strings.Contains(got, "itm_legacy") || strings.Contains(got, "天未动") {
		t.Fatalf("legacy item must stay fresh:\n%s", got)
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

func TestCurrentProgressBlock(t *testing.T) {
	if got := currentProgressBlock("   "); got != "" {
		t.Fatalf("empty progress must render nothing, got %q", got)
	}
	got := currentProgressBlock("[重构] 已完成 A，下一步 B")
	if !strings.HasPrefix(got, progressSectionTitle) {
		t.Fatalf("block should carry its title, got %q", got)
	}
	if !strings.Contains(got, "下一步 B") {
		t.Fatalf("block should keep the progress body, got %q", got)
	}

	long := currentProgressBlock(strings.Repeat("x", maxProgressBlockChars*2))
	if !strings.Contains(long, "…") || len([]rune(long)) > maxProgressBlockChars+len(progressSectionTitle)+40 {
		t.Fatalf("long progress must be truncated, got %d runes", len([]rune(long)))
	}
}

func TestTaskBlocks_MergesProgressAndItems(t *testing.T) {
	got := taskBlocks("[重构] 已完成 A，下一步 B", []*session.OpenItem{
		openItem(session.ItemKindTodo, "itm_b", "补回归测试", ""),
	})
	for _, want := range []string{taskBlockTitle, progressSectionTitle, openItemsSectionTitle, "下一步 B", "- [todo][itm_b] 补回归测试"} {
		if !strings.Contains(got, want) {
			t.Fatalf("merged block missing %q in:\n%s", want, got)
		}
	}
	// One block, one title: no inner separators between the sections.
	if strings.Contains(got, "---") {
		t.Fatalf("merged block must not carry its own separators:\n%s", got)
	}
}

func TestTaskBlocks_DuplicateItemCollapsesToID(t *testing.T) {
	progress := "## 现状\n- MiniCode TODO 机制修复尚未构建发布：需要重建 dist 二进制\n- 其他"
	items := []*session.OpenItem{
		openItem(session.ItemKindTodo, "itm_dup", "MiniCode TODO 机制修复尚未构建发布：需要重建 dist 二进制", "会话A"),
		openItem(session.ItemKindTodo, "itm_keep", "补发布说明文档", ""),
	}
	got := taskBlocks(progress, items)
	dupLine := ""
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "itm_dup") {
			dupLine = line
		}
	}
	if dupLine == "" {
		t.Fatalf("duplicate item must keep its id so it can be marked done:\n%s", got)
	}
	if !strings.Contains(dupLine, "已在进度中") || strings.Contains(dupLine, "需要重建 dist") {
		t.Fatalf("duplicate item body must collapse to a stub, got %q", dupLine)
	}
	if !strings.Contains(got, "- [todo][itm_keep] 补发布说明文档") {
		t.Fatalf("non-duplicate item must render in full:\n%s", got)
	}
}

func TestTaskBlocks_SharedBudget(t *testing.T) {
	var items []*session.OpenItem
	for i := 0; i < 20; i++ {
		items = append(items, openItem(session.ItemKindTodo, "itm_x", strings.Repeat("待", openItemChars), "题"))
	}
	got := taskBlocks(strings.Repeat("进", maxProgressBlockChars*2), items)
	if len([]rune(got)) > (openItemsChars+maxProgressBlockChars)+len(taskBlockTitle)+len(progressSectionTitle)+len(openItemsSectionTitle)+32 {
		t.Fatalf("merged block exceeds shared budget: %d runes", len([]rune(got)))
	}
}

func TestTaskBlocks_Empty(t *testing.T) {
	if got := taskBlocks("", nil); got != "" {
		t.Fatalf("expected empty block, got %q", got)
	}
}

func TestTaskBlocks_ShortItemNotCollapsed(t *testing.T) {
	// 短条目（去掉标点后不足 supersededFingerprintMinChars 个字符）不应因为
	// 几个字恰好出现在进度里就被折叠——折叠会藏掉唯一的一份细节。
	progress := "当前正在部署与测试整个发布链路，已完成打包，下一步是重启验证"
	items := []*session.OpenItem{
		openItem(session.ItemKindTodo, "itm_short", "部署", ""),
		openItem(session.ItemKindTodo, "itm_long", "当前正在部署与测试整个发布链路", ""),
	}
	got := taskBlocks(progress, items)
	if !strings.Contains(got, "- [todo][itm_short] 部署") {
		t.Fatalf("short item must keep its body:\n%s", got)
	}
	if !strings.Contains(got, "itm_long") || !strings.Contains(got, "已在进度中") {
		t.Fatalf("long duplicate item should collapse:\n%s", got)
	}
}
