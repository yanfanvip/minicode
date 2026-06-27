package tool

import (
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/plan"
)

func loadEditablePlan(store *plan.Store, sessionID string) (*plan.Plan, error) {
	if store == nil {
		return nil, fmt.Errorf("plan store unavailable")
	}
	p, err := store.GetBySessionID(sessionID)
	if err != nil {
		return nil, fmt.Errorf("lookup plan: %w", err)
	}
	if p == nil {
		return nil, fmt.Errorf("no plan found for this session")
	}
	if p.Status == plan.StatusLocked {
		return nil, fmt.Errorf("plan is locked")
	}
	return p, nil
}

func planDraftLines(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func formatNumberedPlanLines(content string, offset, limit int) (output string, totalLines int) {
	lines := planDraftLines(content)
	totalLines = len(lines)
	start := offset
	if start > len(lines) {
		start = len(lines)
	}
	end := len(lines)
	if limit > 0 && start+limit < end {
		end = start + limit
	}
	var numbered []string
	for i := start; i < end; i++ {
		numbered = append(numbered, fmt.Sprintf("%6d\t%s", i+1, lines[i]))
	}
	return strings.Join(numbered, "\n"), totalLines
}

func savePlanDraft(store *plan.Store, p *plan.Plan, content string) error {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		p.DraftContent = ""
		p.HasDraft = false
	} else {
		p.DraftContent = trimmed + "\n"
		p.HasDraft = true
	}
	p.UpdatedAt = plan.Now()
	return store.Update(p)
}

func planDisplayTitle(p *plan.Plan) string {
	if p.Title != "" {
		return p.Title
	}
	return "plan"
}
