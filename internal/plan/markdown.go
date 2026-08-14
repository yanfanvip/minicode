package plan

import (
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

// FileName returns the markdown filename for a plan under .minicode/plan/.
func FileName(p *Plan) string {
	slug := git.Slugify(p.Title)
	if slug == "" || slug == "task" {
		slug = "plan"
	}
	return slug + "-" + p.ID + ".md"
}

// Decorate sets derived fields such as HasDraft after loading from storage.
func Decorate(p *Plan) {
	if p == nil {
		return
	}
	p.HasDraft = strings.TrimSpace(p.DraftContent) != ""
}

// RenderDocument renders the plan markdown for .minicode/plan/ and export.
// DraftContent, persisted by submit_plan/edit_plan, is the only document body.
// Conversation replies must never be promoted to an executable plan.
func RenderDocument(p *Plan, _ []*session.MessageWithParts, tasks []*task.Task) string {
	var md strings.Builder

	body := strings.TrimSpace(p.DraftContent)
	if body != "" {
		md.WriteString(body)
		if !strings.HasSuffix(body, "\n") {
			md.WriteString("\n")
		}
	} else {
		md.WriteString("_Planning in progress — no draft yet._\n")
	}

	if len(tasks) > 0 {
		md.WriteString("\n")
		md.WriteString(renderTasksSection(tasks))
	}

	return md.String()
}

func renderTasksSection(tasks []*task.Task) string {
	var md strings.Builder
	md.WriteString("## Tasks\n\n")
	statusIcons := map[string]string{
		task.StatusPending:    "⬜",
		task.StatusInProgress: "🔵",
		task.StatusCompleted:  "✅",
		task.StatusFailed:     "❌",
	}
	for _, t := range tasks {
		icon := statusIcons[t.Status]
		if icon == "" {
			icon = "⬜"
		}
		md.WriteString(fmt.Sprintf("### %s %s\n\n", icon, t.Title))
		md.WriteString(fmt.Sprintf("**Effort**: %s · **Complexity**: %s", t.Effort, t.Complexity))
		if t.BranchName != "" {
			md.WriteString(fmt.Sprintf("  \n**Branch**: `%s`", t.BranchName))
		}
		if t.PRURL != "" {
			prLabel := t.PRURL
			if t.PRNumber != nil && *t.PRNumber > 0 {
				prLabel = fmt.Sprintf("#%d", *t.PRNumber)
			}
			md.WriteString(fmt.Sprintf("  \n**PR**: [%s](%s)", prLabel, t.PRURL))
		} else if t.PRError != "" {
			md.WriteString(fmt.Sprintf("  \n**PR**: _%s_", t.PRError))
		}
		md.WriteString("\n\n")
		if t.Description != "" {
			md.WriteString(t.Description)
			md.WriteString("\n\n")
		}
		md.WriteString("---\n\n")
	}
	return md.String()
}
