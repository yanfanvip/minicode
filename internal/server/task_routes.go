package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

const taskExecutionTimeout = 30 * time.Minute

func parseTaskReasoningMode(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	var input struct {
		ReasoningMode string `json:"reasoningMode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		return ""
	}
	return input.ReasoningMode
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planID")
	tasks, err := ws.TaskStore.ListByPlan(planID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if tasks == nil {
		tasks = []*task.Task{}
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleCreateTasks(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planID")

	p, err := ws.PlanStore.Get(planID)
	if err != nil || p == nil {
		http.Error(w, "plan not found", http.StatusNotFound)
		return
	}

	var input struct {
		Tasks []struct {
			Title        string   `json:"title"`
			Description  string   `json:"description"`
			Effort       string   `json:"effort"`
			Complexity   string   `json:"complexity"`
			Dependencies []string `json:"dependencies"`
			OrderIndex   int      `json:"orderIndex"`
		} `json:"tasks"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	var created []*task.Task
	now := task.Now()
	for _, t := range input.Tasks {
		effort := t.Effort
		if effort == "" {
			effort = task.EffortM
		}
		complexity := t.Complexity
		if complexity == "" {
			complexity = task.ComplexityMedium
		}

		newTask := &task.Task{
			ID:           string(id.NewTaskID()),
			PlanID:       planID,
			Title:        t.Title,
			Description:  t.Description,
			Effort:       effort,
			Complexity:   complexity,
			Status:       task.StatusPending,
			Dependencies: t.Dependencies,
			OrderIndex:   t.OrderIndex,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := ws.TaskStore.Create(newTask); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	created = append(created, newTask)
	}

	if allTasks, listErr := ws.TaskStore.ListByPlan(planID); listErr == nil && len(allTasks) > 0 {
		assignChainBranches(allTasks, p)
		for _, t := range allTasks {
			if err := ws.TaskStore.Update(t); err != nil {
				slog.Warn("save chain branch after create", "task", t.ID, "err", err)
			}
		}
	}

	s.bus.Publish("task.created", map[string]any{"planId": planID, "count": len(created)})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}

	var update struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		Effort      *string `json:"effort"`
		Complexity  *string `json:"complexity"`
		Status      *string `json:"status"`
		BranchName  *string `json:"branchName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if update.Title != nil {
		t.Title = *update.Title
	}
	if update.Description != nil {
		t.Description = *update.Description
	}
	if update.Effort != nil {
		switch *update.Effort {
		case task.EffortS, task.EffortM, task.EffortL, task.EffortXL:
			t.Effort = *update.Effort
		default:
			http.Error(w, "invalid effort: "+*update.Effort, http.StatusBadRequest)
			return
		}
	}
	if update.Complexity != nil {
		switch *update.Complexity {
		case task.ComplexityLow, task.ComplexityMedium, task.ComplexityHigh:
			t.Complexity = *update.Complexity
		default:
			http.Error(w, "invalid complexity: "+*update.Complexity, http.StatusBadRequest)
			return
		}
	}
	if update.Status != nil {
		newStatus := *update.Status
		validTransitions := map[string][]string{
			task.StatusPending:    {task.StatusInProgress},
			task.StatusInProgress: {task.StatusCompleted, task.StatusFailed},
			task.StatusCompleted:  {},
			task.StatusFailed:     {task.StatusPending},
		}
		allowed, ok := validTransitions[t.Status]
		if !ok {
			http.Error(w, "invalid current status: "+t.Status, http.StatusBadRequest)
			return
		}
		valid := false
		for _, s := range allowed {
			if s == newStatus {
				valid = true
				break
			}
		}
		if !valid {
			http.Error(w, fmt.Sprintf("cannot transition from %s to %s", t.Status, newStatus), http.StatusBadRequest)
			return
		}
		t.Status = newStatus
	}
	if update.BranchName != nil {
		t.BranchName = *update.BranchName
	}
	t.UpdatedAt = task.Now()

	if err := ws.TaskStore.Update(t); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.bus.Publish("task.updated", t)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleStartTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}

	if t.SessionID != nil {
		http.Error(w, "task already started", http.StatusBadRequest)
		return
	}

	p, _ := ws.PlanStore.Get(t.PlanID)
	if p == nil {
		http.Error(w, "plan not found", http.StatusNotFound)
		return
	}
	if p.Status != plan.StatusLocked {
		http.Error(w, "plan is not locked", http.StatusBadRequest)
		return
	}

	for _, depID := range t.Dependencies {
		dep, err := ws.TaskStore.Get(depID)
		if err != nil {
			http.Error(w, "dependency not found", http.StatusBadRequest)
			return
		}
		if dep != nil && dep.Status != task.StatusCompleted {
			http.Error(w, fmt.Sprintf("dependency %s not completed (status: %s)", depID, dep.Status), http.StatusBadRequest)
			return
		}
	}

	if err := s.executeTask(t, p, parseTaskReasoningMode(r)); err != nil {
		s.failTaskOnStartError(ws, t, err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// executeTask creates a worktree, session, and starts an agent loop for the task.
// It uses an atomic DB claim to prevent double-starts under concurrent auto-start.
func (s *Server) executeTask(t *task.Task, p *plan.Plan, reasoningMode string) error {
	reasoningMode = strings.TrimSpace(reasoningMode)
	if reasoningMode == "" {
		reasoningMode = "medium"
	}
	ws, err := s.workspace(p.Directory)
	if err != nil {
		return fmt.Errorf("open workspace: %w", err)
	}
	repoDir := ws.Dir

	// In-memory fast guard (reduces DB load in the common case)
	if t.SessionID != nil {
		return fmt.Errorf("task already has a session")
	}
	if t.Status != task.StatusPending {
		return fmt.Errorf("task is not pending (status: %s)", t.Status)
	}

	// Resolve the base branch. Chain tasks branch from the shared chain branch
	// so each task in a sequence sees all prior work. Standalone tasks branch
	// from HEAD.
	baseBranch := t.ChainBranch

	// Serialize repo-level git operations. git worktree add/prune/branch are
	// not safe under concurrent access — they write to .git/worktrees/ and
	// .git/config without holding git's own lock for the full sequence.
	s.gitMu.Lock()
	if baseBranch != "" {
		if err := git.EnsureChainBranch(repoDir, baseBranch); err != nil {
			s.gitMu.Unlock()
			return fmt.Errorf("ensure chain branch %s: %w", baseBranch, err)
		}
	}
	slug := git.Slugify(t.Title)
	wt, wtErr := git.CreateTaskWorktree(repoDir, t.ID, slug, baseBranch)
	s.gitMu.Unlock()

	if wtErr != nil {
		return fmt.Errorf("create worktree: %w", wtErr)
	}

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   repoDir,
		Directory:   wt.Path,
		Title:       "任务：" + t.Title,
		Model:       "",
		SessionType: "build",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	if p.Model != "" {
		sess.Model = p.Model
	}
	if err := ws.Store.Create(sess); err != nil {
		s.gitMu.Lock()
		_ = git.RemoveTaskWorktreeKeepBranch(repoDir, wt.BranchName)
		s.gitMu.Unlock()
		return fmt.Errorf("create session: %w", err)
	}

	promptContent := buildTaskPrompt(t.Title, wt.BranchName, t.Description)

	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sess.ID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
	}
	if err := ws.Store.CreateMessage(userMsg); err != nil {
		s.rollbackTaskStart(ws, repoDir, wt.BranchName, sess.ID)
		return fmt.Errorf("create message: %w", err)
	}

	textData, _ := json.Marshal(session.TextPartData{Text: promptContent})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sess.ID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := ws.Store.CreatePart(userPart); err != nil {
		s.rollbackTaskStart(ws, repoDir, wt.BranchName, sess.ID)
		return fmt.Errorf("create part: %w", err)
	}

	s.bus.Publish("message.updated", userMsg)

	// Atomic DB claim — only one goroutine wins when auto-start races with itself.
	claimed, err := ws.TaskStore.Claim(t.ID, string(sess.ID), wt.BranchName, wt.Path)
	if err != nil {
		s.rollbackTaskStart(ws, repoDir, wt.BranchName, sess.ID)
		return fmt.Errorf("claim task: %w", err)
	}
	if !claimed {
		s.rollbackTaskStart(ws, repoDir, wt.BranchName, sess.ID)
		slog.Info("task already claimed by another goroutine, skipping", "task", t.ID)
		return fmt.Errorf("task already started")
	}

	// Update in-memory struct to reflect DB state
	sessionIDStr := string(sess.ID)
	t.SessionID = &sessionIDStr
	t.BranchName = wt.BranchName
	t.WorktreePath = wt.Path
	t.Status = task.StatusInProgress
	t.UpdatedAt = task.Now()

	ctx, cancel := context.WithTimeout(context.Background(), taskExecutionTimeout)

	s.mu.Lock()
	if old, ok := s.running[sess.ID]; ok {
		old()
	}
	s.nextToken++
	token := s.nextToken
	s.running[sess.ID] = cancel
	s.runningToken[sess.ID] = token
	s.runningDir[sess.ID] = ws.Dir
	s.mu.Unlock()

	s.bus.Publish("loop.started", map[string]string{
		"sessionId": string(sess.ID),
		"directory": ws.Dir,
	})

	taskSnapshot := *t
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("task agent loop panicked", "task", taskSnapshot.ID, "panic", r)
				func() {
					defer func() { _ = recover() }()
					s.autoFailTask(&taskSnapshot, repoDir)
				}()
			}
		}()
		defer func() {
			s.mu.Lock()
			if s.runningToken[sess.ID] == token {
				delete(s.running, sess.ID)
				delete(s.runningToken, sess.ID)
				delete(s.runningDir, sess.ID)
			}
			s.mu.Unlock()
			cancel()
		}()

		s.pool.RetainDir(ws.Dir)
		defer s.pool.ReleaseDir(ws.Dir)

		loopErr := s.loopRunner.RunLoop(s.loopRunner.WithWorkspace(ctx, ws.Dir), sess.ID, "task", 0, 0, reasoningMode)

		switch ctx.Err() {
		case context.Canceled:
			slog.Info("task agent loop cancelled by user", "task", taskSnapshot.ID)
			return
		case context.DeadlineExceeded:
			slog.Warn("task agent loop timed out", "task", taskSnapshot.ID, "timeout", taskExecutionTimeout)
			s.autoFailTask(&taskSnapshot, repoDir)
			return
		}

		if loopErr != nil {
			slog.Error("task agent loop error", "task", taskSnapshot.ID, "err", loopErr)
			s.autoFailTask(&taskSnapshot, repoDir)
		} else {
			s.autoCompleteTask(&taskSnapshot, repoDir)
		}
	}()

	s.bus.Publish("task.started", t)
	return nil
}

// rollbackTaskStart cleans up a failed task start before the agent loop runs.
func (s *Server) rollbackTaskStart(ws *WorkspaceHandle, repoDir, branchName string, sessID session.SessionID) {
	s.gitMu.Lock()
	_ = git.RemoveTaskWorktreeKeepBranch(repoDir, branchName)
	s.gitMu.Unlock()
	if sessID != "" {
		_ = ws.Store.Delete(sessID)
	}
}

// completeTaskWithPR handles the post-completion steps shared by autoCompleteTask
// and handleCompleteTask: auto-commit any leftover changes, push the branch,
// open a PR via gh, and clean up the worktree.
// Any reason a PR was not created is stored in t.PRError so the UI can surface it.
func (s *Server) completeTaskWithPR(t *task.Task, repoDir string) {
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("complete task with PR: workspace unavailable", "task", t.ID, "err", err)
		return
	}
	// Auto-commit any changes the agent left uncommitted.
	if t.WorktreePath != "" {
		msg := fmt.Sprintf("chore: 完成 %s", t.Title)
		if err := git.CommitAllChanges(t.WorktreePath, msg); err != nil {
			slog.Warn("auto-commit before push", "task", t.ID, "err", err)
		}
	}

	// Bound all network operations (push + PR creation) to 3 minutes total.
	// Without a deadline, a slow or unresponsive GitHub can stall this goroutine
	// indefinitely and block dependent task auto-start.
	const prNetworkTimeout = 3 * time.Minute
	prCtx, prCancel := context.WithTimeout(context.Background(), prNetworkTimeout)
	defer prCancel()

	prErr := ""
	pushed := false
	if t.BranchName == "" {
		prErr = "no branch name assigned to task"
	} else {
		var pushErr error
		pushed, pushErr = git.PushBranch(prCtx, repoDir, t.BranchName)
		switch {
		case pushErr != nil:
			prErr = fmt.Sprintf("push failed: %s", pushErr.Error())
			slog.Error("push branch", "task", t.ID, "branch", t.BranchName, "err", pushErr)
		case !pushed:
			prErr = "no remote configured — add a GitHub remote (git remote add origin <url>) to enable automatic PR creation"
			slog.Warn("push skipped: no remote configured", "task", t.ID, "branch", t.BranchName)
		}
	}

	if pushed {
		prTitle := t.Title
		prBody := standalonePRBody(t)
		pr, err := git.CreatePR(prCtx, repoDir, t.BranchName, prTitle, prBody, "")
		if err != nil {
			prErr = fmt.Sprintf("PR creation failed: %s", err.Error())
			slog.Warn("create PR failed", "task", t.ID, "err", err)
		} else if pr != nil {
			t.PRURL = pr.URL
			t.PRNumber = &pr.Number
		}
	}

	// Persist PR outcome (URL on success, error reason on failure).
	t.PRError = prErr
	t.UpdatedAt = task.Now()
	if err := ws.TaskStore.Update(t); err != nil {
		slog.Error("save PR info", "task", t.ID, "err", err)
	}

	// Remove worktree. Keep the branch if not pushed (work stays accessible locally).
	// Run in a goroutine to avoid blocking the completion path, but serialize
	// through gitMu so it doesn't race with concurrent worktree-add calls.
	if t.WorktreePath != "" {
		branchName := t.BranchName
		dir := repoDir
		go func() {
			s.gitMu.Lock()
			defer s.gitMu.Unlock()
			var err error
			if pushed {
				err = git.RemoveTaskWorktree(dir, branchName)
			} else {
				err = git.RemoveTaskWorktreeKeepBranch(dir, branchName)
			}
			if err != nil {
				slog.Warn("remove worktree", "task", t.ID, "err", err)
			}
		}()
	}
}

// autoStartDependentTasks finds all pending tasks whose dependencies are all
// completed and starts them automatically. Called after a task completes.
func (s *Server) autoStartDependentTasks(planID, repoDir string) {
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("auto-start dependent tasks: workspace unavailable", "plan", planID, "err", err)
		return
	}
	ready, err := ws.TaskStore.GetReadyTasks(planID)
	if err != nil {
		slog.Error("get ready tasks for auto-start", "plan", planID, "err", err)
		return
	}
	if len(ready) == 0 {
		return
	}

	p, err := ws.PlanStore.Get(planID)
	if err != nil || p == nil || p.Status != plan.StatusLocked {
		return
	}

	slog.Info("auto-starting dependent tasks", "plan", planID, "count", len(ready))
	reasoningMode := strings.TrimSpace(p.ReasoningMode)
	for _, t := range ready {
		taskCopy := t
		if err := s.executeTask(taskCopy, p, reasoningMode); err != nil {
			s.failTaskOnStartError(ws, taskCopy, err)
		}
	}
}

func (s *Server) autoCompleteTask(t *task.Task, repoDir string) {
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("auto-complete: workspace unavailable", "task", t.ID, "err", err)
		return
	}
	if err := ws.TaskStore.UpdateStatus(t.ID, task.StatusCompleted); err != nil {
		slog.Error("auto-complete: update task status", "task", t.ID, "err", err)
		return
	}
	t.Status = task.StatusCompleted
	t.UpdatedAt = task.Now()

	s.cleanupTaskProgressNotes(ws, t)

	p, _ := ws.PlanStore.Get(t.PlanID)
	s.completeTask(t, p)

	fresh, err := ws.TaskStore.Get(t.ID)
	if err == nil && fresh != nil {
		t = fresh
	}

	// Merge into the chain branch first; only start dependents when that succeeded.
	if !chainMergeFailed(t) {
		s.autoStartDependentTasks(t.PlanID, repoDir)
	}

	s.bus.Publish("task.completed", t)

	if err := s.tryArchivePlan(repoDir, t.PlanID); err != nil {
		slog.Error("archive plan failed", "plan", t.PlanID, "err", err)
		s.bus.Publish("plan.archive.failed", map[string]any{"planId": t.PlanID, "error": err.Error()})
	}
}

// completeTask routes post-completion work based on whether the task belongs to
// a dependency chain. Chain tasks merge into the shared chain branch and open
// one PR only when the whole chain is done. Standalone tasks open a PR immediately,
// preserving the original behaviour.
func (s *Server) completeTask(t *task.Task, p *plan.Plan) {
	if p == nil {
		return
	}
	repoDir := p.Directory
	if t.WorktreePath != "" {
		msg := fmt.Sprintf("chore: 完成 %s", t.Title)
		if err := git.CommitAllChanges(t.WorktreePath, msg); err != nil {
			slog.Warn("auto-commit before merge/push", "task", t.ID, "err", err)
		}
	}

	if t.ChainBranch == "" {
		// Standalone task — raise a PR immediately, same as before.
		s.completeTaskWithPR(t, repoDir)
		return
	}

	if err := s.mergeChainTask(t, p, repoDir); err != nil {
		return
	}
}

// mergeChainTask merges a completed task branch into its chain branch, clears
// PRError on success, and removes the task worktree. On failure PRError is set
// and the task branch/worktree are kept for manual fixes.
func (s *Server) mergeChainTask(t *task.Task, p *plan.Plan, repoDir string) error {
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("merge chain task: workspace unavailable", "task", t.ID, "err", err)
		return err
	}
	if t.BranchName == "" {
		err := fmt.Errorf("task has no branch name")
		t.PRError = fmt.Sprintf("chain merge failed: %s", err.Error())
		t.UpdatedAt = task.Now()
		_ = ws.TaskStore.Update(t)
		return err
	}
	if !git.BranchExists(repoDir, t.BranchName) {
		err := fmt.Errorf("task branch %q no longer exists locally", t.BranchName)
		t.PRError = fmt.Sprintf("chain merge failed: %s", err.Error())
		t.UpdatedAt = task.Now()
		_ = ws.TaskStore.Update(t)
		return err
	}

	if t.WorktreePath != "" {
		msg := fmt.Sprintf("chore: 完成 %s", t.Title)
		if err := git.CommitAllChanges(t.WorktreePath, msg); err != nil {
			slog.Warn("auto-commit before chain merge", "task", t.ID, "err", err)
		}
	}

	s.gitMu.Lock()
	mergeErr := git.MergeTaskBranch(repoDir, t.ChainBranch, t.BranchName, t.Title)
	s.gitMu.Unlock()

	if mergeErr != nil {
		slog.Error("merge task into chain branch", "task", t.ID, "chain", t.ChainBranch, "err", mergeErr)
		
		// Attempt automatic merge conflict resolution
		resolver := NewMergeResolver(s)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		
		if resolveErr := resolver.ResolveMergeConflict(ctx, t, p, repoDir, mergeErr); resolveErr != nil {
			slog.Error("automatic merge conflict resolution failed", "task", t.ID, "err", resolveErr)
			t.PRError = fmt.Sprintf("chain merge failed: %s", mergeErr.Error())
			t.UpdatedAt = task.Now()
			_ = ws.TaskStore.Update(t)
			return mergeErr
		}
		
		// Merge succeeded after resolution, continue with success path
		slog.Info("merge conflict resolved automatically", "task", t.ID)
	}

	t.PRError = ""
	t.UpdatedAt = task.Now()
	if err := ws.TaskStore.Update(t); err != nil {
		slog.Error("clear chain merge error", "task", t.ID, "err", err)
	}

	// Perform code review after successful merge
	if t.WorktreePath != "" {
		resolver := NewMergeResolver(s)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		
		if reviewErr := resolver.ReviewTask(ctx, t, p, repoDir); reviewErr != nil {
			slog.Warn("code review failed", "task", t.ID, "err", reviewErr)
			// Don't fail the task for review failures
		}
	}

	if t.WorktreePath != "" {
		branchName := t.BranchName
		dir := repoDir
		s.gitMu.Lock()
		if err := git.RemoveTaskWorktree(dir, branchName); err != nil {
			slog.Warn("remove task worktree after chain merge", "task", t.ID, "branch", branchName, "err", err)
		}
		s.gitMu.Unlock()
	}

	if s.isChainTail(t, p) {
		chainBranch := t.ChainBranch
		planCopy := p
		go func() {
			s.applyPlanIntegrationMerge(planCopy, chainBranch, repoDir)
			s.openChainPR(chainBranch, planCopy)
		}()
	}
	return nil
}

// chainBranchForPlan returns the shared chain branch for a plan, if any.
func chainBranchForPlan(tasks []*task.Task) string {
	for _, t := range tasks {
		if t.ChainBranch != "" {
			return t.ChainBranch
		}
	}
	return ""
}

// applyPlanIntegrationMerge merges the chain branch into the default branch and
// persists the outcome on the plan record for UI retry.
func (s *Server) applyPlanIntegrationMerge(p *plan.Plan, chainBranch, repoDir string) {
	if p == nil || chainBranch == "" {
		return
	}
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("plan integration merge: workspace unavailable", "plan", p.ID, "err", err)
		return
	}

	s.gitMu.Lock()
	mergeErr := git.MergeChainIntoDefaultBranch(context.Background(), repoDir, chainBranch, p.Title)
	s.gitMu.Unlock()

	fresh, getErr := ws.PlanStore.Get(p.ID)
	if getErr != nil || fresh == nil {
		slog.Error("plan integration merge: reload plan", "plan", p.ID, "err", getErr)
		return
	}
	p = fresh
	tasks, _ := ws.TaskStore.ListByPlan(p.ID)

	if mergeErr != nil {
		slog.Warn("apply chain branch to project directory", "plan", p.ID, "chain", chainBranch, "err", mergeErr)
		s.persistIntegrationMergeError(ws, p, mergeErr)
		return
	}

	target, targetErr := git.ResolveIntegrationTargetBranch(context.Background(), repoDir)
	if targetErr == nil {
		s.cleanupPlanIntegrationBranches(repoDir, target, chainBranch, tasks)
	}

	if p.IntegrationMergeError != "" {
		p.IntegrationMergeError = ""
		p.UpdatedAt = plan.Now()
		if err := ws.PlanStore.Update(p); err != nil {
			slog.Error("clear plan integration merge error", "plan", p.ID, "err", err)
		}
	}
	s.enrichPlanIntegration(p, tasks, repoDir)
	s.bus.Publish("plan.integration_merge.completed", map[string]any{
		"planId":                  p.ID,
		"integrationMergePending": p.IntegrationMergePending,
	})
}

// ensurePlanIntegrationMerge runs when all tasks finish, catching missed chain-tail merges.
func (s *Server) ensurePlanIntegrationMerge(repoDir string, p *plan.Plan, tasks []*task.Task) {
	if p == nil || len(tasks) == 0 || !allTasksCompleted(tasks) {
		return
	}
	if chainMergeFailedOnPlan(tasks) {
		return
	}

	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("plan integration merge: workspace unavailable", "plan", p.ID, "err", err)
		return
	}

	chainBranch, err := s.ensurePlanChainBranch(ws, p, tasks)
	if err != nil {
		s.persistIntegrationMergeError(ws, p, err)
		return
	}
	if chainBranch == "" {
		return
	}

	if err := s.syncCompletedTasksIntoChain(repoDir, tasks, chainBranch); err != nil {
		s.persistIntegrationMergeError(ws, p, err)
		return
	}

	target, err := git.ResolveIntegrationTargetBranch(context.Background(), repoDir)
	if err == nil && git.BranchTipsEqual(repoDir, target, chainBranch) {
		s.cleanupPlanIntegrationBranches(repoDir, target, chainBranch, tasks)
		if p.IntegrationMergeError != "" {
			p.IntegrationMergeError = ""
			p.UpdatedAt = plan.Now()
			_ = ws.PlanStore.Update(p)
		}
		s.enrichPlanIntegration(p, tasks, repoDir)
		return
	}
	s.applyPlanIntegrationMerge(p, chainBranch, repoDir)
}

func chainMergeFailed(t *task.Task) bool {
	return t != nil && t.ChainBranch != "" && strings.HasPrefix(t.PRError, "chain merge failed:")
}

// isChainTail returns true when t is the last incomplete task in its chain,
// i.e. all other tasks sharing the same ChainBranch are already completed.
func (s *Server) isChainTail(t *task.Task, p *plan.Plan) bool {
	ws, err := s.workspace(p.Directory)
	if err != nil {
		return false
	}
	allTasks, err := ws.TaskStore.ListByPlan(p.ID)
	if err != nil {
		return false
	}
	for _, other := range allTasks {
		if other.ChainBranch != t.ChainBranch || other.ID == t.ID {
			continue
		}
		if other.Status != task.StatusCompleted {
			return false
		}
	}
	return true
}

// openChainPR pushes the shared chain branch and opens a single PR for the
// entire dependency chain. Called once after the last task in the chain completes.
func (s *Server) openChainPR(chainBranch string, p *plan.Plan) {
	repoDir := p.Directory
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("open chain PR: workspace unavailable", "plan", p.ID, "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	pushed, err := git.PushBranch(ctx, repoDir, chainBranch)
	if err != nil {
		slog.Warn("chain PR: push failed", "branch", chainBranch, "plan", p.ID, "err", err)
		return
	}
	if !pushed {
		slog.Warn("chain PR: no remote configured", "branch", chainBranch, "plan", p.ID)
		return
	}

	// Re-fetch the plan so we get the latest title — autoNamePlan may have
	// updated it asynchronously after the snapshot passed to this function
	// was taken in autoCompleteTask.
	if fresh, err := ws.PlanStore.Get(p.ID); err == nil && fresh != nil {
		p = fresh
	}

	// Collect tasks in this chain in order so the PR body lists them correctly.
	allTasks, _ := ws.TaskStore.ListByPlan(p.ID)
	var chainTasks []*task.Task
	for _, t := range allTasks {
		if t.ChainBranch == chainBranch {
			chainTasks = append(chainTasks, t)
		}
	}

	title := chainPRTitle(p.Title, chainBranch)
	body := chainPRBody(title, chainTasks)

	pr, err := git.CreatePR(ctx, repoDir, chainBranch, title, body, "")
	if err != nil {
		slog.Warn("chain PR: create failed", "branch", chainBranch, "plan", p.ID, "err", err)
		return
	}
	slog.Debug("chain PR opened", "plan", p.ID, "branch", chainBranch, "pr", pr.URL)
}

// standalonePRBody builds a professional PR description for a single standalone task.
func standalonePRBody(t *task.Task) string {
	var b strings.Builder
	b.WriteString("## Summary\n\n")
	if desc := strings.TrimSpace(t.Description); desc != "" {
		b.WriteString(desc)
	} else {
		b.WriteString(t.Title)
	}
	b.WriteString("\n\n---\n\n")
	b.WriteString("*Generated by MiniCode — agentic coding assistant*")
	return b.String()
}

// chainPRTitle returns a non-empty PR title. It uses the plan title when set;
// otherwise it derives a human-readable title from the chain branch slug.
// e.g. "chain/pln_01KR-create-christmas-route-module" → "Create Christmas Route Module"
func chainPRTitle(planTitle, chainBranch string) string {
	if t := strings.TrimSpace(planTitle); t != "" {
		return t
	}
	// Strip "chain/" prefix, then strip the "<planID8>-" prefix to get the slug.
	slug := chainBranch
	if idx := strings.LastIndex(slug, "/"); idx >= 0 {
		slug = slug[idx+1:]
	}
	if idx := strings.Index(slug, "-"); idx >= 0 {
		slug = slug[idx+1:]
	}
	words := strings.Split(slug, "-")
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	if title := strings.Join(words, " "); title != "" {
		return title
	}
	return "Chained tasks"
}

// chainPRBody builds a professional PR description listing each task in the chain.
func chainPRBody(title string, chainTasks []*task.Task) string {
	var b strings.Builder
	b.WriteString("## Summary\n\n")
	if len(chainTasks) == 0 {
		b.WriteString(title)
	} else {
		for _, t := range chainTasks {
			b.WriteString(fmt.Sprintf("- **%s**", t.Title))
			if desc := strings.TrimSpace(t.Description); desc != "" {
				// Use only the first sentence for brevity in the bullet.
				sentence := desc
				if idx := strings.IndexAny(desc, ".\n"); idx > 0 {
					sentence = desc[:idx+1]
				}
				b.WriteString(fmt.Sprintf(" — %s", sentence))
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n## Changes\n\n")
	for _, t := range chainTasks {
		b.WriteString(fmt.Sprintf("### %s\n\n", t.Title))
		if desc := strings.TrimSpace(t.Description); desc != "" {
			b.WriteString(desc)
			b.WriteString("\n\n")
		}
	}
	b.WriteString("---\n\n")
	b.WriteString("*Generated by MiniCode — agentic coding assistant*")
	return b.String()
}

// failTaskOnStartError marks a task failed when worktree/session setup fails before the agent loop runs.
func (s *Server) failTaskOnStartError(ws *WorkspaceHandle, t *task.Task, startErr error) {
	slog.Error("task start failed", "task", t.ID, "err", startErr)
	if err := ws.TaskStore.UpdateStatus(t.ID, task.StatusFailed); err != nil {
		slog.Error("fail task after start error", "task", t.ID, "err", err)
		return
	}
	fresh, err := ws.TaskStore.Get(t.ID)
	if err == nil && fresh != nil {
		s.bus.Publish("task.failed", fresh)
	}
}

// cleanupTaskProgressNotes removes temporary progress notes that the agent
// created during task execution (source="insight", category="flow", topic="任务进度").
func (s *Server) cleanupTaskProgressNotes(ws *WorkspaceHandle, t *task.Task) {
	if t.SessionID == nil || ws.NoteStore == nil {
		return
	}
	if err := ws.NoteStore.DeleteBySessionSource(*t.SessionID, note.SourceInsight); err != nil {
		slog.Warn("cleanup task progress notes", "task", t.ID, "err", err)
	}
}

func (s *Server) autoFailTask(t *task.Task, repoDir string) {
	ws, err := s.workspace(repoDir)
	if err != nil {
		slog.Error("auto-fail: workspace unavailable", "task", t.ID, "err", err)
		return
	}
	if err := ws.TaskStore.UpdateStatus(t.ID, task.StatusFailed); err != nil {
		slog.Error("auto-fail: update task status", "task", t.ID, "err", err)
		return
	}
	t.Status = task.StatusFailed
	t.UpdatedAt = task.Now()

	s.cleanupTaskProgressNotes(ws, t)

	if t.WorktreePath != "" {
		dir := repoDir
		branchName := t.BranchName
		go func() {
			if err := git.RemoveTaskWorktreeKeepBranch(dir, branchName); err != nil {
				slog.Warn("auto-fail: remove worktree", "task", t.ID, "err", err)
			}
		}()
	}

	fresh, err := ws.TaskStore.Get(t.ID)
	if err == nil && fresh != nil {
		t = fresh
	}
	s.bus.Publish("task.failed", t)
}

func (s *Server) handleCompleteTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if t.Status != task.StatusInProgress {
		http.Error(w, fmt.Sprintf("task is %s, not in_progress", t.Status), http.StatusBadRequest)
		return
	}

	if err := ws.TaskStore.UpdateStatus(taskID, task.StatusCompleted); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	t.Status = task.StatusCompleted
	t.UpdatedAt = task.Now()

	s.cleanupTaskProgressNotes(ws, t)

	p, _ := ws.PlanStore.Get(t.PlanID)
	s.completeTask(t, p)

	fresh, dbErr := ws.TaskStore.Get(t.ID)
	if dbErr == nil && fresh != nil {
		t = fresh
	}
	s.bus.Publish("task.completed", t)
	writeJSON(w, http.StatusOK, t)

	repoDir := ws.Dir
	if p != nil {
		repoDir = p.Directory
	}
	if !chainMergeFailed(t) {
		go s.autoStartDependentTasks(t.PlanID, repoDir)
	}
	if err := s.tryArchivePlan(repoDir, t.PlanID); err != nil {
		slog.Error("archive plan failed", "plan", t.PlanID, "err", err)
		s.bus.Publish("plan.archive.failed", map[string]any{"planId": t.PlanID, "error": err.Error()})
	}
}

func (s *Server) handleRetryChainMerge(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if t.Status != task.StatusCompleted {
		http.Error(w, fmt.Sprintf("task is %s, expected completed", t.Status), http.StatusBadRequest)
		return
	}
	if !chainMergeFailed(t) {
		http.Error(w, "task does not have a failed chain merge to retry", http.StatusBadRequest)
		return
	}

	p, err := ws.PlanStore.Get(t.PlanID)
	if err != nil || p == nil {
		http.Error(w, "plan not found", http.StatusNotFound)
		return
	}

	repoDir := p.Directory
	mergeErr := s.mergeChainTask(t, p, repoDir)

	fresh, dbErr := ws.TaskStore.Get(taskID)
	if dbErr == nil && fresh != nil {
		t = fresh
	}
	s.bus.Publish("task.updated", t)
	writeJSON(w, http.StatusOK, t)

	if mergeErr == nil {
		go s.autoStartDependentTasks(t.PlanID, repoDir)
		if err := s.tryArchivePlan(repoDir, t.PlanID); err != nil {
			slog.Error("archive plan failed", "plan", t.PlanID, "err", err)
			s.bus.Publish("plan.archive.failed", map[string]any{"planId": t.PlanID, "error": err.Error()})
		}
	}
}

func (s *Server) handleFailTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if t.Status != task.StatusInProgress {
		http.Error(w, fmt.Sprintf("task is %s, not in_progress", t.Status), http.StatusBadRequest)
		return
	}

	if err := ws.TaskStore.UpdateStatus(taskID, task.StatusFailed); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	t.Status = task.StatusFailed
	t.UpdatedAt = task.Now()

	if t.WorktreePath != "" {
		repoDir := ws.Dir
		if p, _ := ws.PlanStore.Get(t.PlanID); p != nil {
			repoDir = p.Directory
		}
		branchName := t.BranchName
		dir := repoDir
		go func() {
			if err := git.RemoveTaskWorktreeKeepBranch(dir, branchName); err != nil {
				slog.Warn("fail: remove worktree", "task", t.ID, "err", err)
			}
		}()
	}

	fresh, dbErr := ws.TaskStore.Get(t.ID)
	if dbErr == nil && fresh != nil {
		t = fresh
	}
	s.bus.Publish("task.failed", t)
	writeJSON(w, http.StatusOK, t)
}

// handleRetryTask performs a clean retry of a failed task: deletes the stale
// branch, resets all runtime fields in the DB, then re-executes immediately if
// the plan is locked and all dependencies are still completed.
func (s *Server) handleRetryTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if t.Status != task.StatusFailed {
		http.Error(w, fmt.Sprintf("task is %s, not failed", t.Status), http.StatusBadRequest)
		return
	}
	s.finishTaskRerun(w, ws, t, ws.TaskStore.ResetFailed, parseTaskReasoningMode(r))
}

// handleRerunTask resets a completed task and runs the build agent again.
func (s *Server) handleRerunTask(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	taskID := chi.URLParam(r, "taskID")
	t, err := ws.TaskStore.Get(taskID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if t == nil {
		http.Error(w, "task not found", http.StatusNotFound)
		return
	}
	if t.Status != task.StatusCompleted {
		http.Error(w, fmt.Sprintf("task is %s, not completed", t.Status), http.StatusBadRequest)
		return
	}
	s.finishTaskRerun(w, ws, t, ws.TaskStore.ResetCompleted, parseTaskReasoningMode(r))
}

type taskResetFunc func(id string) (bool, error)

func (s *Server) cleanupTaskGitState(t *task.Task, repoDir string) {
	if t.BranchName != "" {
		s.gitMu.Lock()
		if err := git.RemoveTaskWorktree(repoDir, t.BranchName); err != nil {
			slog.Warn("task rerun: remove stale worktree/branch", "task", t.ID, "branch", t.BranchName, "err", err)
		}
		s.gitMu.Unlock()
		return
	}
	if t.WorktreePath != "" {
		s.gitMu.Lock()
		git.RemoveWorktreePath(repoDir, t.WorktreePath)
		s.gitMu.Unlock()
	}
}

func (s *Server) finishTaskRerun(w http.ResponseWriter, ws *WorkspaceHandle, t *task.Task, reset taskResetFunc, reasoningMode string) {
	repoDir := ws.Dir
	p, _ := ws.PlanStore.Get(t.PlanID)
	if p != nil {
		repoDir = p.Directory
	}

	s.cleanupTaskGitState(t, repoDir)

	ok, err := reset(t.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "task status changed, could not reset for rerun", http.StatusConflict)
		return
	}

	t.Status = task.StatusPending
	t.SessionID = nil
	t.BranchName = ""
	t.WorktreePath = ""
	t.PRURL = ""
	t.PRNumber = nil
	t.PRError = ""

	if p != nil && p.Status == plan.StatusLocked {
		depsOK := true
		for _, depID := range t.Dependencies {
			dep, _ := ws.TaskStore.Get(depID)
			if dep == nil || dep.Status != task.StatusCompleted {
				depsOK = false
				break
			}
		}
		if depsOK {
			if err := s.executeTask(t, p, reasoningMode); err != nil {
				s.failTaskOnStartError(ws, t, err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}

	fresh, _ := ws.TaskStore.Get(t.ID)
	if fresh != nil {
		t = fresh
	}
	s.bus.Publish("task.retried", t)
	writeJSON(w, http.StatusOK, t)
}
