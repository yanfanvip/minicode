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
	return `Apply a single search-and-replace edit to the saved plan document for this planning session.

Use for small revisions after read_plan. old_string must match exactly once in the draft.
For large rewrites or a first draft, use submit_plan instead.

This tool only modifies the plan document — it cannot edit project source files.`
}

func (EditPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"old_string": {
				"type": "string",
				"description": "Exact text to find in the plan draft (must be unique)"
			},
			"new_string": {
				"type": "string",
				"description": "Replacement text"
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
