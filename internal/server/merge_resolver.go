package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

// MergeResolver coordinates merge conflict resolution using LLM agents.
type MergeResolver struct {
	server *Server
}

// NewMergeResolver creates a new MergeResolver instance.
func NewMergeResolver(server *Server) *MergeResolver {
	return &MergeResolver{server: server}
}

// ResolveMergeConflict attempts to resolve a merge conflict automatically.
func (mr *MergeResolver) ResolveMergeConflict(ctx context.Context, t *task.Task, p *plan.Plan, repoDir string, mergeErr error) error {
	slog.Info("attempting automatic merge conflict resolution", "task", t.ID, "error", mergeErr)

	// Check if this is a merge conflict (not other types of errors)
	if !isMergeConflictError(mergeErr) {
		slog.Info("error is not a merge conflict, skipping auto-resolution", "task", t.ID)
		return mergeErr
	}

	// Create a session for the MergeFixAgent
	sess, err := mr.createMergeFixSession(t, p, repoDir)
	if err != nil {
		slog.Error("failed to create merge fix session", "task", t.ID, "error", err)
		return mergeErr
	}

	// Run the MergeFixAgent
	fixErr := mr.runMergeFixAgent(ctx, sess, t, repoDir)
	if fixErr != nil {
		slog.Error("merge fix agent failed", "task", t.ID, "error", fixErr)
		return mergeErr
	}

	// Retry the merge
	retryErr := mr.retryMerge(t, p, repoDir)
	if retryErr != nil {
		slog.Error("merge retry failed after fix", "task", t.ID, "error", retryErr)
		return retryErr
	}

	slog.Info("merge conflict resolved successfully", "task", t.ID)
	return nil
}

// isMergeConflictError checks if the error is related to merge conflicts.
func isMergeConflictError(err error) bool {
	if err == nil {
		return false
	}
	errMsg := err.Error()
	return strings.Contains(errMsg, "conflict") ||
		strings.Contains(errMsg, "CONFLICT") ||
		strings.Contains(errMsg, "merge") ||
		strings.Contains(errMsg, "cannot be merged")
}

// createMergeFixSession creates a session for the MergeFixAgent.
func (mr *MergeResolver) createMergeFixSession(t *task.Task, p *plan.Plan, repoDir string) (*session.Session, error) {
	ws, err := mr.server.workspace(repoDir)
	if err != nil {
		return nil, fmt.Errorf("workspace unavailable: %w", err)
	}

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   repoDir,
		Directory:   t.WorktreePath,
		Title:       "合并冲突修复：" + t.Title,
		Model:       "",
		SessionType: "build",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}

	if p.Model != "" {
		sess.Model = p.Model
	}

	if err := ws.Store.Create(sess); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	return sess, nil
}

// runMergeFixAgent runs the MergeFixAgent to resolve conflicts.
func (mr *MergeResolver) runMergeFixAgent(ctx context.Context, sess *session.Session, t *task.Task, repoDir string) error {
	ws, err := mr.server.workspace(repoDir)
	if err != nil {
		return fmt.Errorf("workspace unavailable: %w", err)
	}

	// Create user message with conflict details
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sess.ID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
	}

	if err := ws.Store.CreateMessage(userMsg); err != nil {
		return fmt.Errorf("create message: %w", err)
	}

	// Build conflict analysis prompt
	prompt := mr.buildConflictAnalysisPrompt(t, repoDir)
	textData, _ := json.Marshal(session.TextPartData{Text: prompt})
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
		return fmt.Errorf("create part: %w", err)
	}

	// Run the agent loop with timeout
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	mr.server.pool.RetainDir(ws.Dir)
	defer mr.server.pool.ReleaseDir(ws.Dir)

	loopErr := mr.server.loopRunner.RunLoop(
		mr.server.loopRunner.WithWorkspace(ctx, ws.Dir),
		sess.ID,
		"merge-fix",
		0,
		0,
		"none",
	)

	if loopErr != nil {
		return fmt.Errorf("agent loop failed: %w", loopErr)
	}

	return nil
}

// buildConflictAnalysisPrompt creates a prompt for conflict analysis.
func (mr *MergeResolver) buildConflictAnalysisPrompt(t *task.Task, repoDir string) string {
	// Get conflict details
	conflictFiles := mr.getConflictFiles(repoDir)
	
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("任务 '%s' 的合并冲突分析：\n\n", t.Title))
	sb.WriteString("冲突文件：\n")
	for _, file := range conflictFiles {
		sb.WriteString(fmt.Sprintf("- %s\n", file))
	}
	sb.WriteString("\n请分析这些冲突并尝试自动解决。\n")
	sb.WriteString("工作流程：\n")
	sb.WriteString("1. 使用 git status 查看冲突状态\n")
	sb.WriteString("2. 使用 read 查看冲突文件内容\n")
	sb.WriteString("3. 分析冲突原因和双方意图\n")
	sb.WriteString("4. 使用 edit 解决冲突\n")
	sb.WriteString("5. 使用 git add 标记冲突已解决\n")
	sb.WriteString("6. 验证解决结果\n")

	return sb.String()
}

// getConflictFiles returns a list of files with merge conflicts.
func (mr *MergeResolver) getConflictFiles(repoDir string) []string {
	cmd := exec.Command("git", "diff", "--name-only", "--diff-filter=U")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var files []string
	for _, line := range lines {
		if line != "" {
			files = append(files, line)
		}
	}
	return files
}

// retryMerge attempts to retry the merge operation.
func (mr *MergeResolver) retryMerge(t *task.Task, p *plan.Plan, repoDir string) error {
	ws, err := mr.server.workspace(repoDir)
	if err != nil {
		return fmt.Errorf("workspace unavailable: %w", err)
	}

	// Auto-commit any remaining changes
	if t.WorktreePath != "" {
		msg := fmt.Sprintf("chore: 解决合并冲突 %s", t.Title)
		if err := git.CommitAllChanges(t.WorktreePath, msg); err != nil {
			slog.Warn("auto-commit before merge retry", "task", t.ID, "error", err)
		}
	}

	// Retry the merge
	mr.server.gitMu.Lock()
	mergeErr := git.MergeTaskBranch(repoDir, t.ChainBranch, t.BranchName, t.Title)
	mr.server.gitMu.Unlock()

	if mergeErr != nil {
		return fmt.Errorf("merge retry failed: %w", mergeErr)
	}

	// Update task status
	t.PRError = ""
	t.UpdatedAt = task.Now()
	if err := ws.TaskStore.Update(t); err != nil {
		slog.Error("clear chain merge error after fix", "task", t.ID, "error", err)
	}

	return nil
}

// ReviewTask performs a code review on the completed task.
func (mr *MergeResolver) ReviewTask(ctx context.Context, t *task.Task, p *plan.Plan, repoDir string) error {
	slog.Info("starting code review", "task", t.ID)

	// Create a session for the ReviewAgent
	sess, err := mr.createReviewSession(t, p, repoDir)
	if err != nil {
		return fmt.Errorf("failed to create review session: %w", err)
	}

	// Run the ReviewAgent
	reviewErr := mr.runReviewAgent(ctx, sess, t, repoDir)
	if reviewErr != nil {
		return fmt.Errorf("review agent failed: %w", reviewErr)
	}

	slog.Info("code review completed", "task", t.ID)
	return nil
}

// createReviewSession creates a session for the ReviewAgent.
func (mr *MergeResolver) createReviewSession(t *task.Task, p *plan.Plan, repoDir string) (*session.Session, error) {
	ws, err := mr.server.workspace(repoDir)
	if err != nil {
		return nil, fmt.Errorf("workspace unavailable: %w", err)
	}

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   repoDir,
		Directory:   t.WorktreePath,
		Title:       "代码审查：" + t.Title,
		Model:       "",
		SessionType: "build",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}

	if p.Model != "" {
		sess.Model = p.Model
	}

	if err := ws.Store.Create(sess); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	return sess, nil
}

// runReviewAgent runs the ReviewAgent to review the code.
func (mr *MergeResolver) runReviewAgent(ctx context.Context, sess *session.Session, t *task.Task, repoDir string) error {
	ws, err := mr.server.workspace(repoDir)
	if err != nil {
		return fmt.Errorf("workspace unavailable: %w", err)
	}

	// Create user message with review request
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sess.ID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
	}

	if err := ws.Store.CreateMessage(userMsg); err != nil {
		return fmt.Errorf("create message: %w", err)
	}

	// Build review prompt
	prompt := mr.buildReviewPrompt(t, repoDir)
	textData, _ := json.Marshal(session.TextPartData{Text: prompt})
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
		return fmt.Errorf("create part: %w", err)
	}

	// Run the agent loop with timeout
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	mr.server.pool.RetainDir(ws.Dir)
	defer mr.server.pool.ReleaseDir(ws.Dir)

	loopErr := mr.server.loopRunner.RunLoop(
		mr.server.loopRunner.WithWorkspace(ctx, ws.Dir),
		sess.ID,
		"review",
		0,
		0,
		"none",
	)

	if loopErr != nil {
		return fmt.Errorf("agent loop failed: %w", loopErr)
	}

	return nil
}

// buildReviewPrompt creates a prompt for code review.
func (mr *MergeResolver) buildReviewPrompt(t *task.Task, repoDir string) string {
	// Get changed files
	changedFiles := mr.getChangedFiles(t.WorktreePath)
	
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("任务 '%s' 的代码审查：\n\n", t.Title))
	sb.WriteString("任务描述：\n")
	sb.WriteString(t.Description + "\n\n")
	sb.WriteString("修改的文件：\n")
	for _, file := range changedFiles {
		sb.WriteString(fmt.Sprintf("- %s\n", file))
	}
	sb.WriteString("\n请对这些代码进行审查，检查：\n")
	sb.WriteString("1. 代码风格是否符合项目规范\n")
	sb.WriteString("2. 功能是否正确实现了需求\n")
	sb.WriteString("3. 是否存在安全漏洞\n")
	sb.WriteString("4. 性能是否有问题\n")
	sb.WriteString("5. 代码是否易于维护\n")
	sb.WriteString("6. 是否有足够的测试\n\n")
	sb.WriteString("请生成详细的审查报告。")

	return sb.String()
}

// getChangedFiles returns a list of files changed in the worktree.
func (mr *MergeResolver) getChangedFiles(worktreePath string) []string {
	if worktreePath == "" {
		return nil
	}

	cmd := exec.Command("git", "diff", "--name-only", "HEAD~1")
	cmd.Dir = worktreePath
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var files []string
	for _, line := range lines {
		if line != "" {
			files = append(files, line)
		}
	}
	return files
}