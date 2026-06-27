package server

import (
	"context"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

func planChainBranch(planID, title string) string {
	slug := git.Slugify(title)
	if slug == "" {
		slug = "plan"
	}
	if len(slug) > 40 {
		slug = slug[:40]
	}
	return fmt.Sprintf("chain/%s-%s", planID[:8], slug)
}

// assignChainBranches stamps the same shared chain branch on every task in the plan
// so completed output can be integrated into the default branch when the plan finishes.
func assignChainBranches(tasks []*task.Task, p *plan.Plan) {
	if len(tasks) == 0 || p == nil {
		return
	}
	branch := planChainBranch(p.ID, p.Title)
	for _, t := range tasks {
		t.ChainBranch = branch
	}
}

func allTasksCompleted(tasks []*task.Task) bool {
	if len(tasks) == 0 {
		return false
	}
	for _, t := range tasks {
		if t.Status != task.StatusCompleted {
			return false
		}
	}
	return true
}

func (s *Server) enrichPlanIntegration(p *plan.Plan, tasks []*task.Task, repoDir string) {
	if p == nil || p.Status != plan.StatusLocked || len(tasks) == 0 {
		return
	}
	p.AllTasksCompleted = allTasksCompleted(tasks)
	if !p.AllTasksCompleted || chainMergeFailedOnPlan(tasks) {
		p.IntegrationMergePending = false
		return
	}
	if p.IntegrationMergeError != "" {
		p.IntegrationMergePending = true
		return
	}
	chainBranch := chainBranchForPlan(tasks)
	if chainBranch == "" {
		p.IntegrationMergePending = true
		return
	}
	target, err := git.ResolveIntegrationTargetBranch(context.Background(), repoDir)
	if err != nil {
		p.IntegrationMergePending = true
		return
	}
	if !git.BranchExists(repoDir, chainBranch) {
		p.IntegrationMergePending = false
		return
	}
	p.IntegrationMergePending = !git.BranchTipsEqual(repoDir, target, chainBranch)
}

func taskBranchNames(tasks []*task.Task) []string {
	names := make([]string, 0, len(tasks))
	seen := make(map[string]struct{}, len(tasks))
	for _, t := range tasks {
		b := strings.TrimSpace(t.BranchName)
		if b == "" {
			continue
		}
		if _, ok := seen[b]; ok {
			continue
		}
		seen[b] = struct{}{}
		names = append(names, b)
	}
	return names
}

func (s *Server) cleanupPlanIntegrationBranches(repoDir, target, chainBranch string, tasks []*task.Task) {
	s.gitMu.Lock()
	git.CleanupPlanIntegrationBranches(repoDir, target, chainBranch, taskBranchNames(tasks))
	s.gitMu.Unlock()
}

func (s *Server) ensurePlanChainBranch(ws *WorkspaceHandle, p *plan.Plan, tasks []*task.Task) (string, error) {
	if chainBranch := chainBranchForPlan(tasks); chainBranch != "" {
		return chainBranch, nil
	}
	if len(tasks) == 0 || p == nil {
		return "", nil
	}
	chainBranch := planChainBranch(p.ID, p.Title)
	for _, t := range tasks {
		if t.ChainBranch == chainBranch {
			continue
		}
		t.ChainBranch = chainBranch
		if err := ws.TaskStore.Update(t); err != nil {
			return "", fmt.Errorf("save chain branch for task %s: %w", t.ID, err)
		}
	}
	if err := git.EnsureChainBranch(p.Directory, chainBranch); err != nil {
		return chainBranch, err
	}
	return chainBranch, nil
}

func (s *Server) syncCompletedTasksIntoChain(repoDir string, tasks []*task.Task, chainBranch string) error {
	for _, t := range tasks {
		if t.Status != task.StatusCompleted || t.BranchName == "" {
			continue
		}
		if !git.BranchExists(repoDir, t.BranchName) {
			continue
		}
		if git.BranchTipsEqual(repoDir, chainBranch, t.BranchName) {
			continue
		}
		s.gitMu.Lock()
		err := git.MergeTaskBranch(repoDir, chainBranch, t.BranchName, t.Title)
		s.gitMu.Unlock()
		if err != nil {
			return fmt.Errorf("merge task %q into %s: %w", t.Title, chainBranch, err)
		}
	}
	return nil
}

func (s *Server) persistIntegrationMergeError(ws *WorkspaceHandle, p *plan.Plan, mergeErr error) {
	if ws == nil || p == nil || mergeErr == nil {
		return
	}
	msg := mergeErr.Error()
	if p.IntegrationMergeError == msg {
		return
	}
	p.IntegrationMergeError = msg
	p.UpdatedAt = plan.Now()
	if err := ws.PlanStore.Update(p); err != nil {
		return
	}
	s.bus.Publish("plan.integration_merge.failed", map[string]any{
		"planId": p.ID,
		"error":  msg,
	})
}
