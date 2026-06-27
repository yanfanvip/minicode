package agent

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestRunLoop_TaskWorktreeSessionFound(t *testing.T) {
	repoDir := t.TempDir()
	worktreeDir := filepath.Join(repoDir, ".minicode", "worktrees", "task", "demo")

	repoDB, err := db.Open(filepath.Join(t.TempDir(), "repo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repoDB.Close()
	repoStore := session.NewStore(repoDB)

	workDB, err := db.Open(filepath.Join(t.TempDir(), "worktree.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer workDB.Close()
	workStore := session.NewStore(workDB)

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   repoDir,
		Directory:   worktreeDir,
		Title:       "Task demo",
		SessionType: "build",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	if err := repoStore.Create(sess); err != nil {
		t.Fatal(err)
	}

	lr := &LoopRunner{
		StoreFor: func(dir string) *session.Store {
			switch filepath.Clean(dir) {
			case filepath.Clean(repoDir):
				return repoStore
			case filepath.Clean(worktreeDir):
				return workStore
			default:
				return nil
			}
		},
	}

	ctx := lr.WithWorkspace(context.Background(), repoDir)
	got, err := lr.storeOf(ctx).Get(sess.ID)
	if err != nil || got == nil {
		t.Fatalf("repo store get: err=%v sess=%v", err, got)
	}

	dataDir := repoDir
	if got.ProjectID != "" {
		dataDir = got.ProjectID
	}
	ctx = lr.bindScope(ctx, dataDir)
	workDir := worktreeDir
	if got.Directory != "" {
		workDir = got.Directory
	}

	if s, err := lr.storeOf(ctx).Get(sess.ID); err != nil || s == nil {
		t.Fatalf("scoped store should still find session: err=%v", err)
	}
	if workDir != worktreeDir {
		t.Fatalf("workDir = %q", workDir)
	}
	if s, _ := workStore.Get(sess.ID); s != nil {
		t.Fatal("worktree store should not contain session")
	}
}
