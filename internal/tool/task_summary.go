package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// TaskSummaryTool is a lightweight tool that writes session progress or a final
// summary into the session table. Agents call action=progress during the session
// to track task progress (overwrites previous progress), and action=create at
// the end to write the final summary. Future sessions read the summary as L1
// context without an extra LLM call.
type TaskSummaryTool struct {
	SessionStore *session.Store
}

func NewTaskSummaryTool(store *session.Store) TaskSummaryTool {
	return TaskSummaryTool{SessionStore: store}
}

func (TaskSummaryTool) ID() string { return "task_summary" }

func (TaskSummaryTool) Description() string {
	return `任务进度/TODO 清单/会话总结工具。
progress 写当前任务进度或执行计划（topic+content，覆盖上一次），写完后每一步都能在上下文中看到；
record 记一条遗留事项（kind=issue|todo|info，content 自包含，返回 id）——只记重要信息：
可执行的未完成任务、确认的问题、跨会话必需的关键事实；调查过程、临时分析、过时信息不要记，
record 前先 list 查重，同一问题已有条目时勿重复记录；
done 勾销事项（id）；list 查询事项（可选 kind/status 过滤，默认 open，范围=本目录全部会话）；
create 会话结束写最终总结（有可复用结果时），写前先 list 自查、勾销已完成/过时/已无关的事项。
多步/复杂任务开始前用 record 建 TODO 清单、每完成一项 done 勾销，失败或换会话后清单仍可见。
参数: action(progress|create|record|done|list), topic, content, kind, id(done), status(list)`
}

func (TaskSummaryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["progress", "create", "record", "done", "list"],
				"description": "progress=更新当前任务进度(默认), create=写入最终会话总结, record=记录遗留事项, done=标记事项完成, list=查询遗留事项"
			},
			"topic": {
				"type": "string",
				"description": "进度标题，如「实现 todolist 功能」(progress时建议填写)"
			},
			"content": {
				"type": "string",
				"description": "进度内容(progress)、总结内容(create)或事项内容(record，需自包含)，≤500字"
			},
			"kind": {
				"type": "string",
				"enum": ["issue", "todo", "info"],
				"description": "事项类型：issue=发现的问题, todo=未完成任务(默认), info=关键信息；list 时可选过滤"
			},
			"id": {
				"type": "string",
				"description": "事项 id（record 返回；done 时必填）"
			},
			"status": {
				"type": "string",
				"enum": ["open", "done"],
				"description": "list 时可选的状态过滤，默认 open"
			}
		},
		"required": ["action"]
	}`)
}

func (t TaskSummaryTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.SessionStore == nil {
		return Result{Title: "会话总结", Output: "session store 不可用。"}, nil
	}

	var params struct {
		Action  string     `json:"action"`
		Topic   string     `json:"topic"`
		Content string     `json:"content"`
		Kind    string     `json:"kind"`
		ID      flexString `json:"id"`
		Status  string     `json:"status"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("参数解析失败: %v", err)}, nil
	}

	action := strings.TrimSpace(strings.ToLower(params.Action))
	if action == "" {
		action = "progress"
	}

	content := strings.TrimSpace(params.Content)

	switch action {
	case "progress", "create", "record":
		if content == "" {
			return Result{Title: "会话总结", Output: "content 不能为空。"}, nil
		}
	}

	switch action {
	case "progress":
		return t.executeProgress(params.Topic, content, tctx)
	case "create":
		return t.executeCreate(content, tctx)
	case "record":
		return t.executeRecord(params.Kind, content, tctx)
	case "done":
		return t.executeDone(string(params.ID))
	case "list":
		return t.executeList(params.Kind, params.Status, tctx)
	default:
		return Result{Title: "会话总结", Output: "action 须为 progress/create/record/done/list。"}, nil
	}
}

func (t TaskSummaryTool) executeRecord(kind, content string, tctx Context) (Result, error) {
	kind = strings.TrimSpace(strings.ToLower(kind))
	if kind == "" {
		kind = session.ItemKindTodo
	}
	if !session.ValidItemKind(kind) {
		return Result{Title: "遗留事项", Output: "kind 须为 issue、todo 或 info。"}, nil
	}
	content = truncateItemContent(content)

	item, err := t.SessionStore.AddSessionItem(tctx.SessionID, kind, content)
	if errors.Is(err, session.ErrItemAlreadyOpen) && item != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("ℹ️ 该事项已在未完成清单中：[%s] %s（id=%s，完成后用 action=done 勾销）", item.Kind, item.ID, item.ID)}, nil
	}
	if err != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}
	return Result{Title: "遗留事项", Output: fmt.Sprintf("✅ 已记录 [%s] %s（后续会自动注入未完成清单，完成后用 action=done、id=%s 勾销）", item.Kind, item.ID, item.ID)}, nil
}

func (t TaskSummaryTool) executeDone(itemID string) (Result, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return Result{Title: "遗留事项", Output: "id 不能为空（record 返回的事项 id）。"}, nil
	}
	if err := t.SessionStore.SetSessionItemStatus(itemID, session.ItemStatusDone); err != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("标记失败: %v", err)}, nil
	}
	return Result{Title: "遗留事项", Output: fmt.Sprintf("✅ 已标记完成：%s", itemID)}, nil
}

func (t TaskSummaryTool) executeList(kind, status string, tctx Context) (Result, error) {
	kind = strings.TrimSpace(strings.ToLower(kind))
	status = strings.TrimSpace(strings.ToLower(status))
	if status == "" {
		status = session.ItemStatusOpen
	}
	if kind != "" && !session.ValidItemKind(kind) {
		return Result{Title: "遗留事项", Output: "kind 须为 issue、todo 或 info。"}, nil
	}
	if !session.ValidItemStatus(status) {
		return Result{Title: "遗留事项", Output: "status 须为 open 或 done。"}, nil
	}

	// Same scope as the block injected into L1 (whole project directory, all
	// sessions): listing only this session would hide the items the model can
	// see in its own checklist and cannot find again.
	dir := itemScopeDir(tctx)
	if dir == "" {
		items, err := t.SessionStore.ListSessionItems(tctx.SessionID, kind, status)
		if err != nil {
			return Result{Title: "遗留事项", Output: fmt.Sprintf("查询失败: %v", err)}, nil
		}
		if len(items) == 0 {
			return Result{Title: "遗留事项", Output: fmt.Sprintf("（本会话没有 %s 状态的事项）", status)}, nil
		}
		var sb strings.Builder
		for _, it := range items {
			sb.WriteString(fmt.Sprintf("- [%s][%s] %s\n", it.Kind, it.ID, truncateItemContent(it.Content)))
		}
		return Result{Title: "遗留事项", Output: strings.TrimSpace(sb.String())}, nil
	}
	var items []*session.OpenItem
	var err error
	if status == session.ItemStatusOpen {
		// open: same scope as the injected checklist, including this session's own
		// items even when it runs in a subdirectory of the project. The kind
		// filter runs in SQL so it applies before LIMIT (filtering afterwards
		// would under-report when the newest N items are of another kind).
		items, err = t.SessionStore.ListOpenItemsForKind(dir, tctx.SessionID, kind, listItemsLimit)
	} else {
		items, err = t.SessionStore.ListDirItems(dir, kind, status, listItemsLimit)
	}
	if err != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("查询失败: %v", err)}, nil
	}
	if len(items) == 0 {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("（本目录没有 %s 状态的事项）", status)}, nil
	}
	var sb strings.Builder
	for _, it := range items {
		line := fmt.Sprintf("- [%s][%s] %s", it.Kind, it.ID, truncateItemContent(it.Content))
		if title := strings.TrimSpace(it.SessionTitle); title != "" {
			line += fmt.Sprintf("（会话「%s」）", truncateRunes(title, itemTitleChars))
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return Result{Title: "遗留事项", Output: strings.TrimSpace(sb.String())}, nil
}

// Item content/title caps: the same numbers the L1 checklist uses, so what the
// model reads in list matches the injected block and one huge item cannot flood
// the context.
const (
	itemContentChars = 400
	itemTitleChars   = 20
	listItemsLimit   = 50
)

// truncateItemContent caps a recorded item's content.
func truncateItemContent(content string) string {
	return truncateRunes(strings.TrimSpace(content), itemContentChars)
}

// truncateRunes cuts s to at most n runes (never mid-rune, unlike byte slicing).
func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// itemScopeDir picks the directory scope used for cross-session item queries:
// the project root (same value the loop injects items for), falling back to the
// session directory when the project root is unknown.
func itemScopeDir(tctx Context) string {
	if dir := strings.TrimSpace(tctx.ProjectDir); dir != "" {
		return dir
	}
	return strings.TrimSpace(tctx.SessionDir)
}

func (t TaskSummaryTool) executeProgress(topic, content string, tctx Context) (Result, error) {
	topic = truncateRunes(strings.TrimSpace(topic), itemTitleChars*3)
	content = truncateRunes(content, progressContentChars)
	var text string
	if topic != "" {
		text = fmt.Sprintf("%s[%s] %s", session.ProgressSummaryPrefix, topic, content)
	} else {
		text = session.ProgressSummaryPrefix + content
	}

	if err := t.SessionStore.UpdateTaskSummary(tctx.SessionID, text); err != nil {
		return Result{Title: "任务进度", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}

	display := topic
	if display == "" {
		display = truncateRunes(content, 40)
	}
	return Result{Title: "任务进度", Output: fmt.Sprintf("✅ 进度已更新：%s（当前进度会自动出现在后续每一步的上下文中）", display)}, nil
}

func (t TaskSummaryTool) executeCreate(content string, tctx Context) (Result, error) {
	content = truncateRunes(content, createContentChars)
	if err := t.SessionStore.UpdateTaskSummary(tctx.SessionID, content); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}
	return Result{Title: "会话总结", Output: "✅ 会话总结已保存。"}, nil
}

// progressContentChars and createContentChars bound what one call can store:
// progress is re-injected into L1 on every step, so an unbounded blob would
// burn the context window on every request.
const (
	progressContentChars = 1200
	createContentChars   = 3000
)
