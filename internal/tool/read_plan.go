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
	return `Read the saved plan document for this planning session with optional line offset and limit.

Use this before revising a plan to inspect the current draft section by section.
Line numbers are 1-based in the output. offset is 0-based (offset 0 = first line).

If no draft exists yet, returns a short message — use submit_plan to create the initial document.`
}

func (ReadPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"offset": {
				"type": "integer",
				"description": "0-based line number to start reading from (default 0)"
			},
			"limit": {
				"type": "integer",
				"description": "Maximum number of lines to return (default: all remaining lines)"
			}
		}
	}`)
}

func (t ReadPlanTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Offset int `json:"offset"`
		Limit  int `json:"limit"`
	}
	if args != nil {
		_ = json.Unmarshal(args, &input)
	}
	if input.Offset < 0 {
		input.Offset = 0
	}

	p, err := loadEditablePlan(t.PlanStore, string(tctx.SessionID))
	if err != nil {
		return Result{}, err
	}

	content := strings.TrimSpace(p.DraftContent)
	if content == "" {
		return Result{
			Title:  planDisplayTitle(p),
			Output: "No plan draft yet — call submit_plan with the initial document.",
		}, nil
	}

	output, totalLines := formatNumberedPlanLines(p.DraftContent, input.Offset, input.Limit)
	title := fmt.Sprintf("%s (%d lines)", planDisplayTitle(p), totalLines)
	if input.Limit > 0 || input.Offset > 0 {
		shown := strings.Count(output, "\n") + 1
		if output == "" {
			shown = 0
		}
		title = fmt.Sprintf("%s (lines %d–%d of %d)", planDisplayTitle(p), input.Offset+1, input.Offset+shown, totalLines)
	}

	return Result{
		Title:  title,
		Output: output,
	}, nil
}
