package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// summaryItemRef identifies where extracted item updates are stored.
// Empty SessionID disables extraction (e.g. ad-hoc summaries without a store).
type summaryItemRef struct {
	SessionID session.SessionID
	WorkDir   string
}

// summaryNewItem is one structured finding extracted from a compaction summary.
type summaryNewItem struct {
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

// summaryItemUpdates is the side-band payload a summarizer may emit after the
// summary body so unfinished work survives compaction structurally instead of
// relying on the model calling task_summary(record) before context is dropped.
type summaryItemUpdates struct {
	NewItems    []summaryNewItem `json:"new_items"`
	ResolvedIDs []string         `json:"resolved_ids"`
}

const (
	itemUpdatesHeader    = "## Item Updates"
	itemExtractMaxItems  = 8
	itemExtractMaxChars  = 400
	itemExtractOpenChars = 240
)

// itemExtractionPromptSection teaches the summarizer to emit the Item Updates
// side band and lists currently open items so it can mark resolved ones done.
func itemExtractionPromptSection(open []*session.OpenItem) string {
	var sb strings.Builder
	sb.WriteString("\n\n最后，检查历史中是否有需要结构化传递的信息：新发现的问题或风险（issue）、" +
		"未完成的任务（todo）、值得跨任务传递的关键信息（info）。同时对照下面的未完成事项清单，" +
		"判断其中哪些在本次历史中已经完成。\n")
	if len(open) > 0 {
		sb.WriteString("\n当前未完成事项：\n")
		for _, it := range open {
			sb.WriteString(fmt.Sprintf("- [%s][%s] %s\n", it.Kind, it.ID, truncateText(it.Content, itemExtractOpenChars)))
		}
	}
	sb.WriteString("\n如有以上内容，在摘要正文之后单独输出一个段落（没有则不输出）：\n" +
		"## Item Updates\n" +
		"```json\n" +
		`{"new_items":[{"kind":"issue|todo|info","content":"自包含描述（脱离上下文也能看懂）"}],"resolved_ids":["itm_xxx"]}` +
		"\n```\n" +
		"resolved_ids 只填上面清单中确实已完成、已过时或已与当前代码无关的条目 id，不确定就不填。" +
		"new_items 只提取未完成任务、确认的问题或后续必需的关键信息：调查过程、临时分析、" +
		"过时信息不要提取，且不得与上面清单中已有条目重复。")
	return sb.String()
}

// parseItemUpdates extracts the Item Updates side band from a summary body.
// The side band is stripped from the returned summary so it never leaks into
// the L1 compaction text.
func parseItemUpdates(summary string) (string, summaryItemUpdates) {
	var updates summaryItemUpdates
	idx := strings.Index(summary, itemUpdatesHeader)
	if idx < 0 {
		return summary, updates
	}
	head := strings.TrimSpace(summary[:idx])
	rest := summary[idx+len(itemUpdatesHeader):]
	if jsonStart := strings.Index(rest, "```json"); jsonStart >= 0 {
		after := rest[jsonStart+7:]
		// 闭合围栏取「最后一个」三反引号：JSON 字符串 content 里可能内嵌 ```
		//（如代码示例），用 Index 找第一个会在内容处截断 JSON 导致条目丢失
		//（与 ParseTasks 的末尾剥离语义同类，见 breakdown.go）。
		if jsonEnd := strings.LastIndex(after, "```"); jsonEnd >= 0 {
			payload := strings.TrimSpace(after[:jsonEnd])
			if err := json.Unmarshal([]byte(payload), &updates); err != nil {
				slog.Warn("summary item updates parse failed", "err", err)
				updates = summaryItemUpdates{}
			}
		}
	}
	// Normalize: validate kinds first so invalid entries never crowd out
	// valid ones, then cap item count/length.
	normalized := updates.NewItems[:0]
	for _, it := range updates.NewItems {
		if !session.ValidItemKind(it.Kind) {
			continue
		}
		content := strings.TrimSpace(it.Content)
		if content == "" {
			continue
		}
		it.Content = truncateText(content, itemExtractMaxChars)
		normalized = append(normalized, it)
	}
	if len(normalized) > itemExtractMaxItems {
		normalized = normalized[:itemExtractMaxItems]
	}
	updates.NewItems = normalized
	if len(updates.ResolvedIDs) > itemExtractMaxItems {
		updates.ResolvedIDs = updates.ResolvedIDs[:itemExtractMaxItems]
	}
	return strings.TrimSpace(head), updates
}

// applyItemUpdates persists extracted findings to the session store. Only ids
// present in validResolved (the open-items snapshot shown to the summarizer)
// are marked done, so a hallucinated id can never close an unrelated item.
// Failures are logged, never fatal — extraction is best-effort enrichment.
func (lr *LoopRunner) applyItemUpdates(ctx context.Context, ref summaryItemRef, updates summaryItemUpdates, validResolved map[string]struct{}) {
	if ref.SessionID == "" || (len(updates.NewItems) == 0 && len(updates.ResolvedIDs) == 0) {
		return
	}
	st := lr.storeOf(ctx)
	if st == nil {
		return
	}
	for _, it := range updates.NewItems {
		if _, err := st.AddSessionItem(ref.SessionID, it.Kind, it.Content); err != nil &&
			!errors.Is(err, session.ErrItemAlreadyOpen) {
			slog.Warn("summary item save failed", "err", err)
		}
	}
	for _, id := range updates.ResolvedIDs {
		if _, ok := validResolved[id]; !ok {
			continue
		}
		if err := st.SetSessionItemStatus(id, session.ItemStatusDone); err != nil {
			slog.Warn("summary item resolve failed", "id", id, "err", err)
		}
	}
	if len(updates.NewItems) > 0 || len(updates.ResolvedIDs) > 0 {
		slog.Debug("summary item updates applied",
			"session", ref.SessionID, "new", len(updates.NewItems), "resolved", len(updates.ResolvedIDs))
	}
}
