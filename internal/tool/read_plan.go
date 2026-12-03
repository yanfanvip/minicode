package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/plan"
)

// ReadPlanTool reads the current plan draft for the planning session with optional line offset/limit.
type ReadPlanTool struct {
	PlanStore *plan.Store
}

// NewReadPlanTool creates a ReadPlanTool backed by the plan store.
func NewReadPlanTool(store *plan.Store) ReadPlanTool {
	return ReadPlanTool{PlanStore: store}
}

func (ReadPlanTool) ID() string { return "read_plan" }

func (ReadPlanTool) Description() string {
	return `读取本次规划会话中保存的计划文档，支持可选的行偏移量和行数限制。

在修订计划前使用此工具逐节检查当前草稿。
输出中的行号从 1 开始。offset 从 0 开始（offset 0 = 第一行）。

如果尚无草稿，返回一条简短消息——使用 submit_plan 创建初始文档。`
}

func (ReadPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"offset": {
				"type": "integer",
				"description": "开始读取的行号（基于 0，默认 0）"
			},
			"limit": {
				"type": "integer",
				"description": "返回的最大行数（默认：所有剩余行）"
			}
		}
	}`)
}

func (t ReadPlanTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Offset flexInt `json:"offset"`
		Limit  flexInt `json:"limit"`
	}
	if len(strings.TrimSpace(string(args))) > 0 {
		if err := json.Unmarshal(args, &input); err != nil {
			return Result{}, fmt.Errorf("parse args: %w", err)
		}
	}
	offset := int(input.Offset)
	limit := int(input.Limit)
	if offset < 0 {
		offset = 0
	}

	p, err := loadEditablePlan(t.PlanStore, string(tctx.SessionID))
	if err != nil {
		return Result{}, err
	}

	content := strings.TrimSpace(p.DraftContent)
	if content == "" {
		return Result{
			Title:  planDisplayTitle(p),
			Output: "尚无计划草稿——请使用 submit_plan 创建初始文档。",
		}, nil
	}

	output, totalLines := formatNumberedPlanLines(p.DraftContent, offset, limit)
	title := fmt.Sprintf("%s（%d 行）", planDisplayTitle(p), totalLines)
	if limit > 0 || offset > 0 {
		shown := strings.Count(output, "\n") + 1
		if output == "" {
			shown = 0
		}
		title = fmt.Sprintf("%s（第 %d–%d 行，共 %d 行）", planDisplayTitle(p), offset+1, offset+shown, totalLines)
	}

	return Result{
		Title:  title,
		Output: LimitToolOutputForTool("read_plan", output),
	}, nil
}
