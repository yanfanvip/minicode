package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/plan"
)

// EditPlanTool applies a unique search-and-replace edit to the current plan draft only.
type EditPlanTool struct {
	PlanStore *plan.Store
}

// NewEditPlanTool creates an EditPlanTool backed by the plan store.
func NewEditPlanTool(store *plan.Store) EditPlanTool {
	return EditPlanTool{PlanStore: store}
}

func (EditPlanTool) ID() string { return "edit_plan" }

func (EditPlanTool) Description() string {
	return `对本次规划会话中保存的计划文档应用单个搜索并替换编辑。

在 read_plan 之后用于小幅修订。old_string 必须在草稿中精确匹配一次。
对于大幅重写或首次起草，请改用 submit_plan。

此工具仅修改计划文档——不能编辑项目源文件。`
}

func (EditPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"old_string": {
				"type": "string",
				"description": "在计划草稿中要查找的精确文本（必须唯一）"
			},
			"new_string": {
				"type": "string",
				"description": "替换后的文本"
			}
		},
		"required": ["old_string", "new_string"]
	}`)
}

func (t EditPlanTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse edit_plan input: %w", err)
	}
	if input.OldString == "" {
		return Result{}, fmt.Errorf("old_string is required")
	}

	p, err := loadEditablePlan(t.PlanStore, string(tctx.SessionID))
	if err != nil {
		return Result{}, err
	}

	content := p.DraftContent
	if strings.TrimSpace(content) == "" {
		return Result{}, fmt.Errorf("no plan draft yet — use submit_plan to create the initial document")
	}

	match, ok := fuzzyFind(content, input.OldString)
	if !ok {
		return Result{}, fmt.Errorf("old_string not found in plan draft")
	}

	matchedText := content[match.Start:match.End]
	count := strings.Count(content, matchedText)
	if count > 1 {
		return Result{}, fmt.Errorf("old_string appears %d times in plan draft — edit requires a unique match", count)
	}

	newContent := content[:match.Start] + input.NewString + content[match.End:]
	if err := savePlanDraft(t.PlanStore, p, newContent); err != nil {
		return Result{}, fmt.Errorf("save plan draft: %w", err)
	}

	return Result{
		Title:  "Plan updated: " + planDisplayTitle(p),
		Output: "Plan draft edited (replaced 1 occurrence). Use read_plan to verify if needed.",
	}, nil
}
