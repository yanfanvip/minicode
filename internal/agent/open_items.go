package agent

import (
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

const (
	// openItemsLimit caps how many open items are fetched for L1 injection.
	openItemsLimit = 20
	// openItemsChars caps the rendered open-items block.
	openItemsChars = 1200
	// openItemChars caps one rendered item's content.
	openItemChars = 160
	// openItemTitleChars caps the session-title suffix of one item.
	openItemTitleChars = 20
	// openItemStaleDays after which an untouched item gets a staleness marker.
	openItemStaleDays = 7
	// openItemFoldDays after which items collapse into a single summary line
	// so the block cannot grow forever with forgotten entries.
	openItemFoldDays = 30
	// currentProgressBlockTitle heads the L1 block carrying the session's own
	// running plan/progress written by task_summary(progress).
	currentProgressBlockTitle = "## 当前任务进度（TODO）"
	// maxProgressBlockChars bounds that block: progress is re-injected on every
	// step, so its length directly multiplies request cost and cache churn.
	maxProgressBlockChars = 1200
)

// currentProgressBlock renders the session's own progress/plan (written by
// task_summary(progress)) as an L1 block. It heads L1 so the model sees its own
// TODO checklist on every step of a long turn and, if the turn dies, the block
// states where the work stopped.
func currentProgressBlock(progress string) string {
	body := strings.TrimSpace(progress)
	if body == "" {
		return ""
	}
	return currentProgressBlockTitle + "\n\n" + truncateText(body, maxProgressBlockChars)
}

// openItemsBlock renders open session items (issues/todos/info recorded via
// the task_summary tool) as a compact checklist for L1 injection, so unfinished
// work and known problems survive turn boundaries, compaction and session
// restarts. Each line keeps the item id so the model can mark it done later.
// Aging: untouched items past openItemStaleDays carry a staleness marker;
// items past openItemFoldDays collapse into one folded line — forgotten
// entries must not accumulate in L1 forever.
func openItemsBlock(items []*session.OpenItem) string {
	if len(items) == 0 {
		return ""
	}
	now := session.Now()
	foldCutoff := now - int64(openItemFoldDays)*24*60*60*1000
	staleCutoff := now - int64(openItemStaleDays)*24*60*60*1000
	var sb strings.Builder
	folded := 0
	for _, it := range items {
		// UpdatedAt<=0 (legacy/unknown) counts as fresh — never fold it away.
		if it.UpdatedAt > 0 && it.UpdatedAt <= foldCutoff {
			folded++
			continue
		}
		line := fmt.Sprintf("- [%s][%s] %s", it.Kind, it.ID, truncateText(it.Content, openItemChars))
		if title := strings.TrimSpace(it.SessionTitle); title != "" {
			title = truncateText(title, openItemTitleChars)
			line += fmt.Sprintf("（会话「%s」）", title)
		}
		if it.UpdatedAt > 0 && it.UpdatedAt <= staleCutoff {
			days := (now - it.UpdatedAt) / (24 * 60 * 60 * 1000)
			line += fmt.Sprintf("[%d天未动]", days)
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	if folded > 0 {
		sb.WriteString(fmt.Sprintf("- 另有 %d 条超过 %d 天未动的旧事项（用 task_summary list 查询，或确认处理完后 done 勾销）\n",
			folded, openItemFoldDays))
	}
	return truncateText(strings.TrimSpace(sb.String()), openItemsChars)
}
