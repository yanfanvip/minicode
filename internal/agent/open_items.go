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
)

// openItemsBlock renders open session items (issues/todos/info recorded via
// the task_summary tool) as a compact checklist for L1 injection, so unfinished
// work and known problems survive turn boundaries, compaction and session
// restarts. Each line keeps the item id so the model can mark it done later.
func openItemsBlock(items []*session.OpenItem) string {
	if len(items) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, it := range items {
		line := fmt.Sprintf("- [%s][%s] %s", it.Kind, it.ID, truncateText(it.Content, openItemChars))
		if title := strings.TrimSpace(it.SessionTitle); title != "" {
			title = truncateText(title, openItemTitleChars)
			line += fmt.Sprintf("（会话「%s」）", title)
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return truncateText(strings.TrimSpace(sb.String()), openItemsChars)
}
