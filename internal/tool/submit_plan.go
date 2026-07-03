package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/plan"
)

// SubmitPlanTool persists the canonical plan document for a planning session.
// The Plan agent must call this with markdown body only — no conversational preamble or closing remarks.
type SubmitPlanTool struct {
	PlanStore *plan.Store
}

func NewSubmitPlanTool(store *plan.Store) SubmitPlanTool {
	return SubmitPlanTool{PlanStore: store}
}

func (SubmitPlanTool) ID() string { return "submit_plan" }

func (SubmitPlanTool) Description() string {
	return `保存或更新本次规划会话的计划文档。

当实现计划准备就绪（或在修订后）调用此工具。仅传递计划的 markdown 正文：
章节标题、目标、方法、受影响的文件、决策和约束。

不要包含对话式前言（"我现在了解了代码库……"）或结束语
（"此计划已准备好锁定……"）。这些应放在你的聊天回复中，而非此工具中。

当用户要求更改计划时，使用完整的更新文档再次调用此工具。`
}

func (SubmitPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"content": {
				"type": "string",
				"description": "完整的 markdown 格式计划文档（仅正文，不包含聊天包装文本）"
			}
		},
		"required": ["content"]
	}`)
}

type SubmitPlanInput struct {
	Content string `json:"content"`
}

func (t SubmitPlanTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.PlanStore == nil {
		return Result{}, fmt.Errorf("计划存储不可用")
	}
	var input SubmitPlanInput
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse submit_plan input: %w", err)
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return Result{}, fmt.Errorf("content 参数是必需的")
	}

	p, err := t.PlanStore.GetBySessionID(string(tctx.SessionID))
	if err != nil {
		return Result{}, fmt.Errorf("查找计划：%w", err)
	}
	if p == nil {
		return Result{}, fmt.Errorf("未找到此会话的计划")
	}
	if p.Status == plan.StatusLocked {
		return Result{}, fmt.Errorf("计划已锁定")
	}

	p.DraftContent = content + "\n"
	p.HasDraft = true
	p.UpdatedAt = plan.Now()
	if err := t.PlanStore.Update(p); err != nil {
		return Result{}, fmt.Errorf("保存计划草稿：%w", err)
	}

	title := p.Title
	if title == "" {
		title = "计划"
	}
	return Result{
		Title:  "计划已保存：" + title,
		Output: "计划文档已保存。告知用户计划已准备好审阅；满意后可以锁定。",
	}, nil
}
