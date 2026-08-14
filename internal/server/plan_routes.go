package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	directory := ws.Dir

	plans, err := ws.PlanStore.List(directory)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if plans == nil {
		plans = []*plan.Plan{}
	}

	for _, p := range plans {
		if p.Status == plan.StatusLocked {
			tasks, err := ws.TaskStore.ListByPlan(p.ID)
			if err == nil {
				s.enrichPlanIntegration(p, tasks, directory)
			}
		}
		p.Archived = p.ArchivedAt > 0
	}

	writeJSON(w, http.StatusOK, plans)
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	var input struct {
		Directory string `json:"directory"`
		Title     string `json:"title,omitempty"`
		Model     string `json:"model,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	dir := input.Directory
	if dir == "" {
		dir = s.resolveDir(r)
	} else {
		dir = NormalizePath(dir)
	}

	// Create a plan-type session for message reuse
	sessTitle := "新计划"
	if t := strings.TrimSpace(input.Title); t != "" {
		sessTitle = "Plan: " + t
	}
	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   dir,
		Directory:   dir,
		Title:       sessTitle,
		Model:       input.Model,
		SessionType: "plan",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	if err := ws.Store.Create(sess); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	planID := string(id.NewPlanID())
	now := plan.Now()
	p := &plan.Plan{
		ID:        planID,
		SessionID: string(sess.ID),
		ProjectID: dir,
		Directory: dir,
		Title:     input.Title,
		Status:    plan.StatusOpen,
		Model:     input.Model,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := ws.PlanStore.Create(p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.bus.Publish("plan.created", p)
	s.syncPlanFile(p)
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planID")
	p, err := ws.PlanStore.Get(planID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if p == nil {
		http.Error(w, "plan not found", http.StatusNotFound)
		return
	}
	if p.Status == plan.StatusLocked {
		if tasks, err := ws.TaskStore.ListByPlan(planID); err == nil {
			s.enrichPlanIntegration(p, tasks, ws.Dir)
		}
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planID")
	p, err := ws.PlanStore.Get(planID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if p == nil {
		http.Error(w, "plan not found", http.StatusNotFound)
		return
	}

	var update struct {
		Title *string `json:"title"`
		Model *string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if update.Title != nil {
		p.Title = *update.Title
	}
	if update.Model != nil {
		p.Model = *update.Model
	}
	p.UpdatedAt = plan.Now()

	if err := ws.PlanStore.Update(p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.bus.Publish("plan.updated", p)
	s.syncPlanFile(p)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planID")
	repoDir := ws.Dir

	// Clean up any task worktrees before deleting the plan.
	// The DB cascade delete handles task/session rows, but worktree directories
	// and git branches must be cleaned up explicitly.
	tasks, _ := ws.TaskStore.ListByPlan(planID)
	for _, t := range tasks {
		if t.WorktreePath != "" {
			go func(branch, dir string) {
				if err := git.RemoveTaskWorktree(dir, branch); err != nil {
					slog.Warn("delete plan: remove worktree", "plan", planID, "branch", branch, "err", err)
				}
			}(t.BranchName, repoDir)
		}
	}

	if err := ws.PlanStore.Delete(planID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.removePlanFiles(repoDir, planID)
	s.bus.Publish("plan.deleted", map[string]string{"id": planID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLockPlan(w http.ResponseWriter, r *http.Request) {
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
	if p.Status == plan.StatusLocked {
		http.Error(w, "plan is already locked", http.StatusBadRequest)
		return
	}

	// Cancel any in-flight interactive loop before taking over the session.
	s.cancelPlanLoop(p)

	// Ask the LLM to produce a final comprehensive plan document.
	// This must succeed — the breakdown agent relies on it as its sole input.
	// Return an error so the UI can surface it and let the user retry locking.
	if err := s.generateFinalPlanSummary(p); err != nil {
		slog.Error("final plan summary failed, aborting lock", "plan", p.ID, "err", err)
		http.Error(w, "failed to generate final plan summary — please try locking again", http.StatusInternalServerError)
		return
	}

	if err := ws.PlanStore.Lock(planID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p, _ = ws.PlanStore.Get(planID)

	if p != nil {
		go s.runBreakdown(p)
	}

	s.syncPlanFile(p)
	s.bus.Publish("plan.locked", p)
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleRetryBreakdown(w http.ResponseWriter, r *http.Request) {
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
	if p.Status != plan.StatusLocked {
		http.Error(w, "plan must be locked before retrying breakdown", http.StatusBadRequest)
		return
	}
	if p.BreakdownStatus == plan.BreakdownInProgress {
		http.Error(w, "breakdown already in progress", http.StatusBadRequest)
		return
	}
	if p.BreakdownStatus != plan.BreakdownFailed {
		http.Error(w, "breakdown has not failed", http.StatusBadRequest)
		return
	}

	// Drop stale pending tasks from any prior partial attempt.
	if tasks, listErr := ws.TaskStore.ListByPlan(planID); listErr == nil {
		for _, t := range tasks {
			if t.Status == task.StatusPending {
				if delErr := ws.TaskStore.Delete(t.ID); delErr != nil {
					slog.Warn("retry breakdown: delete pending task", "plan", planID, "task", t.ID, "err", delErr)
				}
			}
		}
	}

	p.BreakdownStatus = plan.BreakdownInProgress
	p.BreakdownWarnings = ""
	p.UpdatedAt = plan.Now()
	if err := ws.PlanStore.Update(p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.bus.Publish("plan.breakdown.started", map[string]string{"planId": p.ID})

	pCopy := *p
	go s.runBreakdown(&pCopy)

	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleRetryPlanIntegrationMerge(w http.ResponseWriter, r *http.Request) {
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
	if p.Status != plan.StatusLocked {
		http.Error(w, "plan must be locked", http.StatusBadRequest)
		return
	}

	tasks, err := ws.TaskStore.ListByPlan(planID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for _, t := range tasks {
		if t.Status != task.StatusCompleted {
			http.Error(w, "all tasks must be completed before merging to default branch", http.StatusBadRequest)
			return
		}
	}
	if len(tasks) == 0 {
		http.Error(w, "plan has no tasks to merge", http.StatusBadRequest)
		return
	}
	if chainMergeFailedOnPlan(tasks) {
		http.Error(w, "fix failed chain merges before integrating to default branch", http.StatusBadRequest)
		return
	}

	repoDir := p.Directory
	chainBranch, err := s.ensurePlanChainBranch(ws, p, tasks)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := s.syncCompletedTasksIntoChain(repoDir, tasks, chainBranch); err != nil {
		s.persistIntegrationMergeError(ws, p, err)
		fresh, getErr := ws.PlanStore.Get(planID)
		if getErr != nil || fresh == nil {
			http.Error(w, "plan not found after merge", http.StatusInternalServerError)
			return
		}
		s.enrichPlanIntegration(fresh, tasks, repoDir)
		writeJSON(w, http.StatusOK, fresh)
		return
	}

	if p.IntegrationMergeError == "" {
		target, resolveErr := git.ResolveIntegrationTargetBranch(r.Context(), repoDir)
		if resolveErr == nil && git.BranchTipsEqual(repoDir, target, chainBranch) {
			s.enrichPlanIntegration(p, tasks, repoDir)
			writeJSON(w, http.StatusOK, p)
			return
		}
	}

	s.applyPlanIntegrationMerge(p, chainBranch, repoDir)

	fresh, err := ws.PlanStore.Get(planID)
	if err != nil || fresh == nil {
		http.Error(w, "plan not found after merge", http.StatusInternalServerError)
		return
	}
	s.enrichPlanIntegration(fresh, tasks, repoDir)
	writeJSON(w, http.StatusOK, fresh)
}

func chainMergeFailedOnPlan(tasks []*task.Task) bool {
	for _, t := range tasks {
		if chainMergeFailed(t) {
			return true
		}
	}
	return false
}

const finalPlanPrompt = "规划阶段现已完成。" +
	"请调用 **submit_plan**，提交完整的最终计划文档（仅 markdown 正文，不要对话式包装）。" +
	"需包含目标、需求、技术方案、关键决策、约束与实现细节。" +
	"该文档是后续实现的唯一依据——请写得详尽且自洽。"

// generateFinalPlanSummary ensures the plan has a persisted DraftContent before
// locking. If DraftContent is already set (from a submit_plan tool call), it
// returns immediately. Otherwise it first tries to salvage content from the
// last assistant message — this avoids injecting a finalization prompt that
// would re-trigger the agent and confuse the user. Only when no assistant
// content is found does it fall back to running the agent loop.
func (s *Server) generateFinalPlanSummary(p *plan.Plan) error {
	if strings.TrimSpace(p.DraftContent) != "" {
		s.syncPlanFile(p)
		return nil
	}

	ws, err := s.workspace(p.Directory)
	if err != nil {
		return err
	}
	sessionID := session.SessionID(p.SessionID)

	// Fast path: salvage existing assistant content as the draft so the
	// breakdown agent can proceed without re-running the planning agent.
	messages, loadErr := ws.Store.GetMessages(sessionID, "", 1000)
	if loadErr == nil {
		if text := strings.TrimSpace(plan.LastAssistantText(messages)); text != "" {
			p.DraftContent = text + "\n"
			p.HasDraft = true
			p.UpdatedAt = plan.Now()
			if updateErr := ws.PlanStore.Update(p); updateErr != nil {
				slog.Warn("generateFinalPlanSummary: salvage draft from assistant", "plan", p.ID, "err", updateErr)
			}
			s.syncPlanFile(p)
			return nil
		}
	}

	// Slow path: no assistant content available — run the agent to produce one.

	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessionID,
		Role:      session.RoleUser,
		Agent:     "plan",
		CreatedAt: session.Now(),
	}
	if err := ws.Store.CreateMessage(userMsg); err != nil {
		return fmt.Errorf("create finalization message: %w", err)
	}

	textData, _ := json.Marshal(session.TextPartData{Text: finalPlanPrompt})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessionID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := ws.Store.CreatePart(userPart); err != nil {
		return fmt.Errorf("create finalization message part: %w", err)
	}

	s.bus.Publish("message.updated", userMsg)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	if err := s.loopRunner.RunLoop(s.loopRunner.WithWorkspace(ctx, ws.Dir), sessionID, "plan", 0, 0, p.ReasoningMode); err != nil {
		return err
	}
	if fresh, err := ws.PlanStore.Get(p.ID); err == nil && fresh != nil {
		s.syncPlanFile(fresh)
	} else {
		s.syncPlanFile(p)
	}
	return nil
}

func (s *Server) handleAbortPlan(w http.ResponseWriter, r *http.Request) {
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

	s.cancelPlanLoop(p)
	w.WriteHeader(http.StatusNoContent)
}

// cancelPlanLoop cancels any running agent loop for the plan's session
// and marks unfinished assistant messages and in-progress tool calls as aborted.
func (s *Server) cancelPlanLoop(p *plan.Plan) {
	ws, err := s.workspace(p.Directory)
	if err != nil {
		slog.Error("cancel plan loop: workspace unavailable", "plan", p.ID, "err", err)
		return
	}
	sessionID := session.SessionID(p.SessionID)

	// Cancel the running loop
	s.mu.Lock()
	cancel, ok := s.running[sessionID]
	if ok {
		delete(s.running, sessionID)
		delete(s.runningToken, sessionID)
		delete(s.runningDir, sessionID)
	}
	s.mu.Unlock()

	if ok {
		cancel()
		slog.Info("aborted plan loop", "plan", p.ID, "session", sessionID)
	}

	// Mark unfinished assistant messages as aborted and cancel in-progress tool calls
	messages, err := ws.Store.GetMessages(sessionID, "", 100)
	if err != nil {
		return
	}
	abortedReason := "aborted"

	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]

		// Mark first unfinished assistant message as aborted
		if m.Info.Role == session.RoleAssistant && m.Info.Finish == nil && m.Info.Error == nil {
			m.Info.Finish = &abortedReason
			if err := ws.Store.UpdateMessage(&m.Info); err != nil {
				slog.Error("update aborted message", "err", err)
			}
			slog.Info("marked plan message as aborted", "session", sessionID, "message", m.Info.ID)
			s.bus.Publish("message.updated", &m.Info)
		}

		// Cancel all in-progress tool calls
		if len(m.Parts) > 0 {
			for _, part := range m.Parts {
				if part.Type == session.PartTool {
					var toolData session.ToolPartData
					if err := json.Unmarshal(part.Data, &toolData); err == nil {
						if toolData.State.Status == session.ToolPending || toolData.State.Status == session.ToolRunning {
							cancelledErr := "Request cancelled by user"
							toolData.State.Status = session.ToolError
							toolData.State.Error = &cancelledErr
							toolData.State.Time.End = session.Now()

							updatedData, _ := json.Marshal(toolData)
							part.Data = updatedData
							part.UpdatedAt = session.Now()

							if err := ws.Store.UpdatePart(&part); err != nil {
								slog.Error("update cancelled tool part", "err", err)
							}
							slog.Info("cancelled tool call", "session", sessionID, "tool", toolData.Tool, "callId", toolData.CallID)
							s.bus.Publish("message.part.updated", map[string]string{
								"sessionId": string(sessionID),
								"messageId": string(m.Info.ID),
								"partId":    string(part.ID),
							})
						}
					}
				}
			}
		}
	}
}

// runBreakdown executes the task breakdown flow for a locked plan.
// It loads the plan conversation, sends it to the breakdown agent, parses the result,
// creates task records, and creates git branches.
func (s *Server) runBreakdown(p *plan.Plan) {
	ws, err := s.workspace(p.Directory)
	if err != nil {
		slog.Error("run breakdown: workspace unavailable", "plan", p.ID, "err", err)
		s.failBreakdown(p, "workspace unavailable")
		return
	}
	// Update plan breakdown status to in_progress
	p.BreakdownStatus = plan.BreakdownInProgress
	p.UpdatedAt = plan.Now()
	if err := ws.PlanStore.Update(p); err != nil {
		slog.Error("update plan breakdown status", "plan", p.ID, "err", err)
	}
	s.bus.Publish("plan.breakdown.started", map[string]string{"planId": p.ID})

	// Load the plan conversation
	messages, err := ws.Store.GetMessages(session.SessionID(p.SessionID), "", 1000)
	if err != nil {
		slog.Error("load plan messages for breakdown", "plan", p.ID, "err", err)
		s.failBreakdown(p, "failed to load plan messages")
		return
	}

	// Pass paths of previous plan archives so the breakdown agent can read them if needed.
	archivePaths := s.planArchivePaths(p.Directory, p.ID)

	// Construct the breakdown prompt
	promptText := agent.BreakdownPrompt(p.DraftContent, messages, archivePaths)

	// Create a breakdown session
	breakdownSession := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   p.ProjectID,
		Directory:   p.Directory,
		Title:       "Breakdown: " + p.Title,
		Model:       p.Model,
		SessionType: "breakdown",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	if err := ws.Store.Create(breakdownSession); err != nil {
		slog.Error("create breakdown session", "plan", p.ID, "err", err)
		s.failBreakdown(p, "failed to create breakdown session")
		return
	}

	// Create user message with the breakdown prompt
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: breakdownSession.ID,
		Role:      session.RoleUser,
		Agent:     "breakdown",
		CreatedAt: session.Now(),
	}
	if err := ws.Store.CreateMessage(userMsg); err != nil {
		slog.Error("create breakdown message", "plan", p.ID, "err", err)
		s.failBreakdown(p, "failed to create breakdown message")
		return
	}

	textData, _ := json.Marshal(session.TextPartData{Text: promptText})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: breakdownSession.ID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := ws.Store.CreatePart(userPart); err != nil {
		slog.Error("create breakdown part", "plan", p.ID, "err", err)
		s.failBreakdown(p, "failed to create breakdown part")
		return
	}

	s.bus.Publish("message.updated", userMsg)

	// Run the breakdown agent loop with a hard timeout so a stuck agent cannot
	// leave the plan permanently in "in_progress" state.
	const breakdownTimeout = 10 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), breakdownTimeout)
	defer cancel()

	slog.Debug("starting breakdown agent loop", "plan", p.ID, "session", breakdownSession.ID)
	if err := s.loopRunner.RunLoop(s.loopRunner.WithWorkspace(ctx, ws.Dir), breakdownSession.ID, "breakdown", 0, 0, p.ReasoningMode); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			slog.Error("breakdown agent loop timed out", "plan", p.ID, "timeout", breakdownTimeout)
			s.failBreakdown(p, fmt.Sprintf("任务分解超时（%s）——请在 Kanban 中重试 Breakdown", breakdownTimeout))
		} else {
			slog.Error("breakdown agent loop error", "plan", p.ID, "err", err)
			s.failBreakdown(p, "breakdown agent loop failed")
		}
		return
	}

	// Load the breakdown session messages and find the assistant's response
	breakdownMessages, err := ws.Store.GetMessages(breakdownSession.ID, "", 100)
	if err != nil {
		slog.Error("load breakdown messages", "plan", p.ID, "err", err)
		s.failBreakdown(p, "failed to load breakdown result")
		return
	}

	// Try to parse tasks from the submit_task_breakdown tool call first.
	// Tool-calling guarantees structurally valid JSON from the provider.
	var taskDefs []agent.TaskDefinition
	var toolInput struct {
		Tasks []agent.TaskDefinition `json:"tasks"`
	}
	for i := len(breakdownMessages) - 1; i >= 0 && len(taskDefs) == 0; i-- {
		for _, part := range breakdownMessages[i].Parts {
			if part.Type != session.PartTool {
				continue
			}
			var td session.ToolPartData
			if err := json.Unmarshal(part.Data, &td); err != nil || td.Tool != "submit_task_breakdown" {
				continue
			}
			if err := json.Unmarshal(td.State.Input, &toolInput); err == nil && len(toolInput.Tasks) > 0 {
				taskDefs = toolInput.Tasks
				break
			}
		}
	}

	if len(taskDefs) == 0 {
		// Fallback: parse free-text JSON from the assistant's response
		var responseText string
		for i := len(breakdownMessages) - 1; i >= 0; i-- {
			if breakdownMessages[i].Info.Role == session.RoleAssistant {
				for _, part := range breakdownMessages[i].Parts {
					if part.Type == session.PartText {
						var data session.TextPartData
						if err := json.Unmarshal(part.Data, &data); err == nil {
							responseText = data.Text
							break
						}
					}
				}
				if responseText != "" {
					break
				}
			}
		}
		if responseText == "" {
			slog.Error("no breakdown response found", "plan", p.ID)
			s.failBreakdown(p, "breakdown agent produced no response")
			return
		}
		var parseErr error
		taskDefs, parseErr = agent.ParseTasks(responseText)
		if parseErr != nil {
			slog.Error("parse breakdown tasks", "plan", p.ID, "err", parseErr)
			s.failBreakdown(p, "failed to parse task breakdown")
			return
		}
	}

	slog.Debug("parsed breakdown tasks", "plan", p.ID, "count", len(taskDefs))

	if err := validateTaskDefs(taskDefs); err != nil {
		slog.Error("breakdown validation failed", "plan", p.ID, "err", err)
		s.failBreakdown(p, err.Error())
		return
	}

	// Create task records.
	// Pre-allocate all task IDs so dependency index resolution uses stable IDs
	// even when a task creation fails (which would shift slice indices).
	taskIDs := make([]string, len(taskDefs))
	for i := range taskDefs {
		taskIDs[i] = string(id.NewTaskID())
	}

	var createdTasks []*task.Task
	var failures int
	now := task.Now()
	for i, td := range taskDefs {
		// Resolve dependency indices to pre-allocated task IDs
		var deps []string
		for _, depIdx := range td.Dependencies {
			if depIdx >= 0 && depIdx < len(taskIDs) {
				deps = append(deps, taskIDs[depIdx])
			} else {
				slog.Warn("breakdown: dependency index out of range, skipping",
					"plan", p.ID, "task", td.Title, "depIdx", depIdx, "totalTasks", len(taskIDs))
			}
		}
		if deps == nil {
			deps = []string{}
		}

		effort := td.Effort
		if effort == "" {
			effort = task.EffortM
		}
		complexity := td.Complexity
		if complexity == "" {
			complexity = task.ComplexityMedium
		}

		newTask := &task.Task{
			ID:           taskIDs[i],
			PlanID:       p.ID,
			Title:        td.Title,
			Description:  td.Description,
			Effort:       effort,
			Complexity:   complexity,
			Status:       task.StatusPending,
			Dependencies: deps,
			OrderIndex:   td.OrderIndex,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := ws.TaskStore.Create(newTask); err != nil {
			slog.Error("create task", "plan", p.ID, "task", td.Title, "err", err)
			failures++
			continue
		}

		createdTasks = append(createdTasks, newTask)
	}

	assignChainBranches(createdTasks, p)
	for _, t := range createdTasks {
		if err := ws.TaskStore.Update(t); err != nil {
			slog.Warn("save chain branch", "task", t.ID, "err", err)
		}
	}

	// Update plan breakdown status
	if failures > 0 && len(createdTasks) == 0 {
		// All tasks failed to create — treat as full failure
		s.failBreakdown(p, fmt.Sprintf("%d task(s) failed to create", failures))
		return
	}

	warningMsg := ""
	if failures > 0 {
		warningMsg = fmt.Sprintf("%d of %d task(s) failed to create and were skipped", failures, len(taskDefs))
		slog.Warn("breakdown completed with partial failures", "plan", p.ID, "created", len(createdTasks), "failures", failures)
	}

	p.BreakdownStatus = plan.BreakdownCompleted
	p.BreakdownWarnings = warningMsg
	p.UpdatedAt = plan.Now()
	if err := ws.PlanStore.Update(p); err != nil {
		slog.Error("update plan breakdown completed", "plan", p.ID, "err", err)
	}

	eventProps := map[string]any{
		"planId":   p.ID,
		"count":    len(createdTasks),
		"warnings": warningMsg,
	}
	s.bus.Publish("plan.breakdown.completed", eventProps)
	slog.Debug("breakdown completed", "plan", p.ID, "tasks", len(createdTasks), "failures", failures)
	s.syncPlanFile(p)
	if len(createdTasks) > 0 {
		s.autoStartDependentTasks(p.ID, p.Directory)
	}
}

// breakdownHasCycle returns true if the dependency graph described by taskDefs contains a cycle.
// Dependencies are expressed as 0-based indices into the taskDefs slice.
func breakdownHasCycle(taskDefs []agent.TaskDefinition) bool {
	n := len(taskDefs)
	// 0 = unvisited, 1 = in current DFS stack, 2 = fully processed
	state := make([]int, n)
	var dfs func(i int) bool
	dfs = func(i int) bool {
		state[i] = 1
		for _, dep := range taskDefs[i].Dependencies {
			if dep < 0 || dep >= n {
				continue
			}
			if state[dep] == 1 {
				return true // back-edge → cycle
			}
			if state[dep] == 0 && dfs(dep) {
				return true
			}
		}
		state[i] = 2
		return false
	}
	for i := range taskDefs {
		if state[i] == 0 && dfs(i) {
			return true
		}
	}
	return false
}

// failBreakdown sets the plan's breakdown status to failed and publishes an event.
func (s *Server) failBreakdown(p *plan.Plan, reason string) {
	ws, err := s.workspace(p.Directory)
	if err != nil {
		slog.Error("fail breakdown: workspace unavailable", "plan", p.ID, "err", err)
		return
	}
	p.BreakdownStatus = plan.BreakdownFailed
	p.BreakdownWarnings = ""
	p.UpdatedAt = plan.Now()
	if err := ws.PlanStore.Update(p); err != nil {
		slog.Error("update plan breakdown failed status", "plan", p.ID, "err", err)
	}
	s.bus.Publish("plan.breakdown.failed", map[string]string{"planId": p.ID, "reason": reason})
	slog.Error("breakdown failed", "plan", p.ID, "reason", reason)
}

func (s *Server) handlePlanPrompt(w http.ResponseWriter, r *http.Request) {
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
	if p.Status == plan.StatusLocked {
		http.Error(w, "plan is locked", http.StatusBadRequest)
		return
	}

	var input struct {
		Content        string `json:"content"`
		Model          string `json:"model,omitempty"`
		ViewportWidth  int    `json:"viewportWidth,omitempty"`
		ViewportHeight int    `json:"viewportHeight,omitempty"`
		ReasoningMode  string `json:"reasoningMode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	sessionID, err := s.ensurePlanSession(ws, p, input.Model)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.cancelPlanLoop(p)

	// Update session and plan model if provided and different
	if input.Model != "" {
		slog.Debug("updating plan model", "plan", p.ID, "newModel", input.Model)
		sess, err := ws.Store.Get(sessionID)
		if err == nil && sess != nil && sess.Model != input.Model {
			slog.Debug("updating session model", "session", sessionID, "oldModel", sess.Model, "newModel", input.Model)
			sess.Model = input.Model
			sess.UpdatedAt = session.Now()
			if err := ws.Store.Update(sess); err != nil {
				slog.Error("update plan session model", "err", err)
			}
		}
		// Also update the plan's model to keep them in sync
		if p.Model != input.Model {
			slog.Debug("updating plan object model", "plan", p.ID, "oldModel", p.Model, "newModel", input.Model)
			p.Model = input.Model
			p.UpdatedAt = plan.Now()
			if err := ws.PlanStore.Update(p); err != nil {
				slog.Error("update plan model", "err", err)
			}
		}
	}

	if input.ReasoningMode != "" && p.ReasoningMode != input.ReasoningMode {
		p.ReasoningMode = input.ReasoningMode
		p.UpdatedAt = plan.Now()
		if err := ws.PlanStore.Update(p); err != nil {
			slog.Error("update plan reasoning mode", "err", err)
		}
	}

	// Create user message on the plan's session
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessionID,
		Role:      session.RoleUser,
		Agent:     "plan",
		CreatedAt: session.Now(),
	}
	if err := ws.Store.CreateMessage(userMsg); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	textData, _ := json.Marshal(session.TextPartData{Text: input.Content})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessionID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := ws.Store.CreatePart(userPart); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.bus.Publish("message.updated", userMsg)

	// Auto-generate a plan title from the first user message
	slog.Debug("plan prompt: title check", "plan", p.ID, "title", p.Title)
	if p.Title == "" || p.Title == "Untitled" {
		go s.autoNamePlan(p, input.Content)
	} else {
		slog.Debug("plan prompt: skipping auto-name, title already set", "plan", p.ID, "title", p.Title)
	}

	// Mark any unfinished assistant messages as aborted
	if orphans, err := ws.Store.GetMessages(sessionID, "", 100); err == nil {
		abortedReason := "aborted"
		for _, m := range orphans {
			if m.Info.Role == session.RoleAssistant && m.Info.Finish == nil && m.Info.Error == nil {
				m.Info.Finish = &abortedReason
				if updateErr := ws.Store.UpdateMessage(&m.Info); updateErr == nil {
					s.bus.Publish("message.updated", &m.Info)
				}
			}
		}
	}

	// Start agent loop with PlanAgent
	s.startSessionLoop(ws, sessionID, "plan", input.ViewportWidth, input.ViewportHeight, input.ReasoningMode, func() {
		if fresh, err := ws.PlanStore.Get(planID); err == nil && fresh != nil {
			s.syncPlanFile(fresh)
		}
	})

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePlanRetry(w http.ResponseWriter, r *http.Request) {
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
	if p.Status == plan.StatusLocked {
		http.Error(w, "plan is locked", http.StatusBadRequest)
		return
	}

	var input struct {
		MessageID      string `json:"messageId"`
		Model          string `json:"model,omitempty"`
		ViewportWidth  int    `json:"viewportWidth,omitempty"`
		ViewportHeight int    `json:"viewportHeight,omitempty"`
		ReasoningMode  string `json:"reasoningMode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	messageID := session.MessageID(strings.TrimSpace(input.MessageID))
	if messageID == "" {
		http.Error(w, "messageId is required", http.StatusBadRequest)
		return
	}

	sessionID := session.SessionID(p.SessionID)
	msg, err := ws.Store.GetMessage(messageID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if msg == nil || msg.Info.SessionID != sessionID {
		http.Error(w, "message not found", http.StatusNotFound)
		return
	}
	if msg.Info.Role != session.RoleUser {
		http.Error(w, "only user messages can be retried", http.StatusBadRequest)
		return
	}

	if err := ws.Store.DeleteMessagesAfter(sessionID, messageID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.cancelPlanLoop(p)

	if input.Model != "" {
		sess, err := ws.Store.Get(sessionID)
		if err == nil && sess != nil && sess.Model != input.Model {
			sess.Model = input.Model
			sess.UpdatedAt = session.Now()
			_ = ws.Store.Update(sess)
		}
		if p.Model != input.Model {
			p.Model = input.Model
			p.UpdatedAt = plan.Now()
			_ = ws.PlanStore.Update(p)
		}
	}
	if input.ReasoningMode != "" && p.ReasoningMode != input.ReasoningMode {
		p.ReasoningMode = input.ReasoningMode
		p.UpdatedAt = plan.Now()
		_ = ws.PlanStore.Update(p)
	}

	pid := planID
	s.startSessionLoop(ws, sessionID, "plan", input.ViewportWidth, input.ViewportHeight, input.ReasoningMode, func() {
		if fresh, err := ws.PlanStore.Get(pid); err == nil && fresh != nil {
			s.syncPlanFile(fresh)
		}
	})

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetPlanMessages(w http.ResponseWriter, r *http.Request) {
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

	sessionID := session.SessionID(p.SessionID)
	before := session.MessageID(r.URL.Query().Get("before"))
	after := session.MessageID(r.URL.Query().Get("after"))
	around := session.MessageID(r.URL.Query().Get("around"))
	cursorCount := 0
	if before != "" {
		cursorCount++
	}
	if after != "" {
		cursorCount++
	}
	if around != "" {
		cursorCount++
	}
	if cursorCount > 1 {
		http.Error(w, "before, after, and around are mutually exclusive", http.StatusBadRequest)
		return
	}

	var page *session.MessagePage
	if around != "" {
		page, err = ws.Store.GetMessagesAround(sessionID, around, 50)
	} else {
		page, err = ws.Store.GetMessagePage(sessionID, before, after, 50)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if page == nil {
		http.Error(w, "message not found", http.StatusNotFound)
		return
	}
	if page.Items == nil {
		page.Items = []*session.MessageWithParts{}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleGetPlanMessage(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	planID := chi.URLParam(r, "planID")
	messageID := session.MessageID(chi.URLParam(r, "messageID"))
	p, err := ws.PlanStore.Get(planID)
	if err != nil || p == nil {
		http.Error(w, "plan not found", http.StatusNotFound)
		return
	}

	msg, err := ws.Store.GetMessage(messageID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if msg == nil {
		http.Error(w, "message not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

// generatePlanMarkdown renders a plan document for export and archives.
func (s *Server) generatePlanMarkdown(p *plan.Plan) (string, error) {
	ws, err := s.workspace(p.Directory)
	if err != nil {
		return "", err
	}
	messages, err := ws.Store.GetMessages(session.SessionID(p.SessionID), "", 1000)
	if err != nil {
		return "", fmt.Errorf("get messages: %w", err)
	}
	tasks, err := ws.TaskStore.ListByPlan(p.ID)
	if err != nil {
		return "", fmt.Errorf("list tasks: %w", err)
	}
	return plan.RenderDocument(p, messages, tasks), nil
}

func (s *Server) handleGetPlanDocument(w http.ResponseWriter, r *http.Request) {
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

	content, err := s.generatePlanMarkdown(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	docPath := filepath.Join(paths.PlansDir(p.Directory), plan.FileName(p))
	writeJSON(w, http.StatusOK, map[string]any{
		"content":   content,
		"path":      docPath,
		"updatedAt": p.UpdatedAt,
	})
}

func (s *Server) handleExportPlan(w http.ResponseWriter, r *http.Request) {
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

	content, err := s.generatePlanMarkdown(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	filename := strings.ToLower(strings.ReplaceAll(p.Title, " ", "-"))
	filename = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return -1
	}, filename)
	if filename == "" {
		filename = "plan"
	}
	if len(filename) > 50 {
		filename = filename[:50]
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.md"`, filename))
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(content))
}

// tryArchivePlan checks whether all tasks in the plan are completed and, if so,
// writes the plan as a markdown file to <projectDir>/.minicode/archives/<planID>.md.
// The file is written only once — subsequent calls are no-ops when the file exists.
func (s *Server) tryArchivePlan(repoDir, planID string) error {
	ws, err := s.workspace(repoDir)
	if err != nil {
		return err
	}
	p, err := ws.PlanStore.Get(planID)
	if err != nil || p == nil || p.Status != plan.StatusLocked {
		return err
	}

	tasks, err := ws.TaskStore.ListByPlan(planID)
	if err != nil || len(tasks) == 0 {
		return err
	}
	for _, t := range tasks {
		if t.Status != task.StatusCompleted {
			return nil
		}
	}

	s.ensurePlanIntegrationMerge(repoDir, p, tasks)

	archiveDir := paths.ArchivesDir(p.Directory)
	// Use "<title-slug>-<planID>.md" so files are human-readable but still unique.
	slug := git.Slugify(p.Title)
	archivePath := filepath.Join(archiveDir, slug+"-"+planID+".md")

	// Skip if already archived (use DB gate, not filesystem).
	if p.ArchivedAt > 0 {
		return nil
	}

	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		slog.Error("create archive dir", "plan", planID, "err", err)
		return err
	}

	content, err := s.generatePlanMarkdown(p)
	if err != nil {
		slog.Error("generate plan markdown for archive", "plan", planID, "err", err)
		return err
	}
	if err := os.WriteFile(archivePath, []byte(content), 0o644); err != nil {
		slog.Error("write plan archive", "plan", planID, "path", archivePath, "err", err)
		return err
	}
	// Mark as archived in DB only after file write succeeds.
	if err := ws.PlanStore.Archive(planID); err != nil {
		slog.Error("set archived flag", "plan", planID, "err", err)
	}
	slog.Info("plan archived", "plan", planID, "path", archivePath)
	s.bus.Publish("plan.archived", map[string]string{"planId": planID, "path": archivePath})
	return nil
}

// planArchivePaths returns absolute paths to all completed plan archives in
// <directory>/.minicode/archives/, excluding the current plan's own file.
func (s *Server) planArchivePaths(directory, excludePlanID string) []string {
	ws, err := s.workspace(directory)
	if err != nil {
		return nil
	}
	// Use the DB to filter only plans that are locked and have been archived.
	plans, err := ws.PlanStore.ListArchived(directory)
	if err != nil || len(plans) == 0 {
		return nil
	}

	archiveDir := paths.ArchivesDir(directory)
	var paths []string
	for _, p := range plans {
		if p.ID == excludePlanID {
			continue
		}
		// Filename matches the archive format: "<slug>-<planID>.md"
		slug := git.Slugify(p.Title)
		archivePath := filepath.Join(archiveDir, slug+"-"+p.ID+".md")
		paths = append(paths, archivePath)
	}
	return paths
}

// autoNamePlan generates a short descriptive title for the plan from the user's
// first message, then updates the plan and publishes an event.
func (s *Server) autoNamePlan(p *plan.Plan, userMessage string) {
	ws, err := s.workspace(p.Directory)
	if err != nil {
		slog.Error("auto-name plan: workspace unavailable", "plan", p.ID, "err", err)
		return
	}

	content := strings.TrimSpace(userMessage)
	if len(content) > 500 {
		content = content[:500]
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	var pr provider.Provider
	modelID := p.Model
	if modelID != "" {
		pr = s.registry.ResolveProvider(modelID)
	}
	if pr == nil {
		pr = s.defaultProvider
	}
	if pr == nil {
		slog.Warn("auto-name plan: no provider available, skipping", "plan", p.ID)
		return
	}
	modelID = pickTitleModel(pr, modelID)
	if modelID == "" {
		slog.Warn("auto-name plan: no model available, skipping", "plan", p.ID)
		return
	}

	systemPrompt := "你是标题生成器。根据用户的第一条消息，生成一个简体中文的简短计划标题（最多 7 个词或 24 个汉字）。" +
		"只输出标题本身，不要引号、不要 markdown、不要解释、不要前缀（如「标题：」）。"
	prompt := "请为以下需求生成计划标题：\n\n" + content

	text, err := collectStreamText(ctx, pr, modelID, systemPrompt, prompt)
	if err != nil {
		slog.Warn("auto-name plan: stream failed", "plan", p.ID, "err", err)
	}

	title := sanitizePlanTitle(text)
	if title == "" || looksLikeReasoningDump(text) {
		title = sanitizePlanTitle(excerptTitle(content, 7))
	}
	if title == "" {
		slog.Warn("auto-name plan: could not derive title", "plan", p.ID, "raw", text)
		return
	}

	fresh, err := ws.PlanStore.Get(p.ID)
	if err != nil || fresh == nil {
		slog.Error("auto-name plan: reload plan failed", "plan", p.ID, "err", err)
		return
	}
	if fresh.Title != "" && fresh.Title != "Untitled" {
		slog.Debug("auto-name plan: title already set, skipping", "plan", p.ID, "title", fresh.Title)
		return
	}

	fresh.Title = title
	fresh.UpdatedAt = plan.Now()
	if err := ws.PlanStore.Update(fresh); err != nil {
		slog.Error("auto-name plan: update failed", "plan", p.ID, "err", err)
		return
	}

	sessionID := session.SessionID(fresh.SessionID)
	if sess, err := ws.Store.Get(sessionID); err == nil && sess != nil {
		sess.Title = "Plan: " + title
		sess.UpdatedAt = session.Now()
		if err := ws.Store.Update(sess); err != nil {
			slog.Error("auto-name plan: update session title", "plan", p.ID, "err", err)
		}
	}

	s.bus.Publish("plan.updated", fresh)
	slog.Debug("auto-named plan", "plan", p.ID, "title", title)
	s.syncPlanFile(fresh)
}

// collectStreamText sends a simple system+user prompt to the provider and
// collects visible text deltas into a single string (title naming, etc.).
func collectStreamText(ctx context.Context, pr provider.Provider, modelID, systemPrompt, userMessage string) (string, error) {
	userParts, _ := json.Marshal([]provider.ContentPart{{Type: "text", Text: userMessage}})

	req := provider.StreamRequest{
		Model:  modelID,
		System: []string{systemPrompt},
		Messages: []provider.ModelMessage{
			{Role: "user", Content: userParts},
		},
		Temperature: 0.3,
		MaxTokens:   500, // enough budget for thinking models to reason + answer
		Abort:       ctx,
	}

	ch, err := pr.StreamChat(ctx, req)
	if err != nil {
		return "", fmt.Errorf("stream chat: %w", err)
	}

	var text strings.Builder
	for ev := range ch {
		if ev.Type == provider.EventTextDelta {
			text.WriteString(ev.Text)
		}
		if ev.Type == provider.EventError {
			return text.String(), fmt.Errorf("stream error: %s", ev.Error)
		}
	}
	// Callers fall back to excerptTitle when content is empty (e.g. thinking models).
	return text.String(), nil
}
