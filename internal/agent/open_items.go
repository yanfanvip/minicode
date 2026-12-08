package agent

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

const (
	// openItemsLimit caps how many open items are fetched for L1 injection.
	openItemsLimit = 20
	// openItemsChars caps the rendered open-items section.
	openItemsChars = 600
	// openItemChars caps one rendered item's content.
	openItemChars = 160
	// openItemTitleChars caps the session-title suffix of one item.
	openItemTitleChars = 20
	// openItemStaleDays after which an untouched item gets a staleness marker.
	openItemStaleDays = 7
	// openItemFoldDays after which items collapse into a single summary line
	// so the block cannot grow forever with forgotten entries.
	openItemFoldDays = 30
	// taskBlockTitle heads the single L1 block that carries both the session's
	// running plan (task_summary(progress)) and its open items. They used to be
	// two blocks with separate 1200-char budgets; they describe the same work
	// and models duplicated content across them, so the budget is now shared.
	taskBlockTitle = "## 任务与待办"
	// progressSectionTitle heads the progress section inside taskBlockTitle.
	progressSectionTitle = "### 进度"
	// openItemsSectionTitle heads the open-items section inside taskBlockTitle.
	openItemsSectionTitle = "### 未完成事项"
	// maxProgressBlockChars bounds the progress section: it is re-injected on
	// every step, so its length directly multiplies request cost.
	maxProgressBlockChars = 600
	// supersededFingerprintChars is how much of an item's content is matched
	// against the progress text to decide the item is already covered by it.
	supersededFingerprintChars = 24
	// supersededFingerprintMinChars avoids collapsing short items ("部署",
	// "测试") merely because their few characters happen to appear somewhere
	// in the progress text: that would replace the only copy of the detail with
	// a stub and force an extra task_summary(list) call to recover it.
	supersededFingerprintMinChars = 8
)

// currentProgressBlock renders the session's own progress/plan (written by
// task_summary(progress)) as a section. Kept separate from the open-items
// section so the model can tell "where I am" from "what is left".
func currentProgressBlock(progress string) string {
	body := strings.TrimSpace(progress)
	if body == "" {
		return ""
	}
	return progressSectionTitle + "\n\n" + truncateText(body, maxProgressBlockChars)
}

// openItemsBlock renders open session items (issues/todos/info recorded via
// the task_summary tool) as a compact checklist, so unfinished work and known
// problems survive turn boundaries, compaction and session restarts. Each line
// keeps the item id so the model can mark it done later.
// Aging: untouched items past openItemStaleDays carry a staleness marker;
// items past openItemFoldDays collapse into one folded line — forgotten
// entries must not accumulate in L1 forever.
func openItemsBlock(open []*session.OpenItem) string {
	return renderOpenItems(open, "")
}

// taskBlocks renders the session's progress and its open items as ONE L1
// block. Both sources describe the same work: the model tends to restate its
// progress as a recorded todo (and vice versa), which used to cost twice and
// read as contradictory. Merging gives a single shared char budget and lets an
// item whose content already appears in the progress collapse to a one-line
// stub that still carries its id (so it can still be marked done).
func taskBlocks(progress string, open []*session.OpenItem) string {
	progressSec := currentProgressBlock(progress)
	itemsSec := renderOpenItems(open, progressFingerprint(progress))
	if progressSec == "" && itemsSec == "" {
		return ""
	}
	parts := make([]string, 0, 2)
	if progressSec != "" {
		parts = append(parts, progressSec)
	}
	if itemsSec != "" {
		parts = append(parts, openItemsSectionTitle+"\n\n"+itemsSec)
	}
	// Both sections are already capped (openItemsChars + maxProgressBlockChars,
	// half the two former budgets), so the joined block stays bounded and needs
	// no second truncation that could eat the closing notes.
	return taskBlockTitle + "\n\n" + strings.Join(parts, "\n\n")
}

// renderOpenItems formats the item list. fingerprint, when non-empty, is the
// normalized progress text used to detect items already covered by it.
func renderOpenItems(open []*session.OpenItem, fingerprint string) string {
	if len(open) == 0 {
		return ""
	}
	now := session.Now()
	foldCutoff := now - int64(openItemFoldDays)*24*60*60*1000
	staleCutoff := now - int64(openItemStaleDays)*24*60*60*1000
	var sb strings.Builder
	folded := 0
	for _, it := range open {
		// UpdatedAt<=0 (legacy/unknown) counts as fresh — never fold it away.
		if it.UpdatedAt > 0 && it.UpdatedAt <= foldCutoff {
			folded++
			continue
		}
		if fingerprint != "" && coveredByProgress(it.Content, fingerprint) {
			// Already stated in the progress section: keep only what is needed
			// to close it out, instead of paying for the same text twice. The
			// stub is cheap enough that a count line is not worth the tokens.
			sb.WriteString(fmt.Sprintf("- [%s][%s]（已在进度中；详情 task_summary list，完成后 done 勾销）\n", it.Kind, it.ID))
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

// progressFingerprint normalizes the progress text for duplicate detection:
// whitespace and punctuation are dropped so line wrapping and list markers do
// not defeat the match.
func progressFingerprint(progress string) string {
	body := strings.TrimSpace(progress)
	if body == "" {
		return ""
	}
	var sb strings.Builder
	for _, r := range body {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// coveredByProgress reports whether an item's content already appears in the
// normalized progress fingerprint.
func coveredByProgress(content, fingerprint string) bool {
	key := progressFingerprint(content)
	// Short items are cheap to repeat; collapsing them would hide more than it
	// saves, so only collapse when the shared prefix is specific enough.
	if len([]rune(key)) < supersededFingerprintMinChars {
		return false
	}
	if r := []rune(key); len(r) > supersededFingerprintChars {
		key = string(r[:supersededFingerprintChars])
	}
	return strings.Contains(fingerprint, key)
}
