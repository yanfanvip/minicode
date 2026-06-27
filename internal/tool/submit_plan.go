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
	return `Save or update the plan document for this planning session.

Call this when the implementation plan is ready (or after revising it). Pass ONLY the plan markdown body:
section headings, goals, approach, affected files, decisions, and constraints.

Do NOT include conversational preamble ("I understand the codebase now...") or closing remarks
("this plan is ready to lock..."). Those belong in your chat reply, not in this tool.

When the user asks to change the plan, call this again with the full updated document.`
}

func (SubmitPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"content": {
				"type": "string",
				"description": "Complete plan document in markdown (body only, no chat wrapper text)"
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
		return Result{}, fmt.Errorf("plan store unavailable")
	}
	var input SubmitPlanInput
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse submit_plan input: %w", err)
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return Result{}, fmt.Errorf("content is required")
	}

	p, err := t.PlanStore.GetBySessionID(string(tctx.SessionID))
	if err != nil {
		return Result{}, fmt.Errorf("lookup plan: %w", err)
	}
	if p == nil {
		return Result{}, fmt.Errorf("no plan found for this session")
	}
	if p.Status == plan.StatusLocked {
		return Result{}, fmt.Errorf("plan is locked")
	}

	p.DraftContent = content + "\n"
	p.HasDraft = true
	p.UpdatedAt = plan.Now()
	if err := t.PlanStore.Update(p); err != nil {
		return Result{}, fmt.Errorf("save plan draft: %w", err)
	}

	title := p.Title
	if title == "" {
		title = "plan"
	}
	return Result{
		Title:  "Plan saved: " + title,
		Output: "Plan document saved. Tell the user the plan is ready to review; they can lock it when satisfied.",
	}, nil
}
