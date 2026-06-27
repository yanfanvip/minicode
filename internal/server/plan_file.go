package server

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// syncPlanFile writes or updates the plan markdown under <workspace>/.minicode/plan/.
func (s *Server) syncPlanFile(p *plan.Plan) {
	if p == nil || p.Directory == "" {
		return
	}
	ws, err := s.workspace(p.Directory)
	if err != nil {
		slog.Warn("sync plan file: workspace unavailable", "plan", p.ID, "err", err)
		return
	}

	messages, err := ws.Store.GetMessages(session.SessionID(p.SessionID), "", 1000)
	if err != nil {
		slog.Warn("sync plan file: load messages", "plan", p.ID, "err", err)
		return
	}
	tasks, err := ws.TaskStore.ListByPlan(p.ID)
	if err != nil {
		slog.Warn("sync plan file: list tasks", "plan", p.ID, "err", err)
		return
	}

	planDir := paths.PlansDir(p.Directory)
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		slog.Warn("sync plan file: mkdir", "plan", p.ID, "dir", planDir, "err", err)
		return
	}

	targetPath := filepath.Join(planDir, plan.FileName(p))
	content := plan.RenderDocument(p, messages, tasks)
	if err := os.WriteFile(targetPath, []byte(content), 0o644); err != nil {
		slog.Warn("sync plan file: write", "plan", p.ID, "path", targetPath, "err", err)
		return
	}
	s.removeStalePlanFiles(planDir, p.ID, targetPath)
	slog.Info("plan file synced", "plan", p.ID, "path", targetPath)
}

// removePlanFiles deletes all markdown files for planID under .minicode/plan/.
func (s *Server) removePlanFiles(directory, planID string) {
	planDir := paths.PlansDir(directory)
	matches, err := filepath.Glob(filepath.Join(planDir, "*-"+planID+".md"))
	if err != nil {
		return
	}
	for _, path := range matches {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Warn("remove plan file", "plan", planID, "path", path, "err", err)
		}
	}
}

func (s *Server) removeStalePlanFiles(planDir, planID, keepPath string) {
	matches, err := filepath.Glob(filepath.Join(planDir, "*-"+planID+".md"))
	if err != nil {
		return
	}
	for _, path := range matches {
		if path == keepPath {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Warn("remove stale plan file", "plan", planID, "path", path, "err", err)
		}
	}
}
