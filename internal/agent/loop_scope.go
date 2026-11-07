package agent

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/debuglog"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

type loopScope struct {
	store       *session.Store
	noteStore   *note.Store
	memory      *memory.Memory
	tools       *tool.Registry
	syncWiring  *syncWiring
	debugLogger *debuglog.Logger
}

type loopScopeKey struct{}

func withLoopScope(ctx context.Context, scope loopScope) context.Context {
	return context.WithValue(ctx, loopScopeKey{}, scope)
}

// withSyncWiring returns a context whose loop scope carries the given call graph
// sync wiring, so executeTool and the loop's background sync layers share it.
func withSyncWiring(ctx context.Context, w *syncWiring) context.Context {
	scope := ctx.Value(loopScopeKey{}).(loopScope)
	scope.syncWiring = w
	return context.WithValue(ctx, loopScopeKey{}, scope)
}

// withDebugLogger returns a context whose loop scope carries the given debug logger.
func withDebugLogger(ctx context.Context, dl *debuglog.Logger) context.Context {
	scope := ctx.Value(loopScopeKey{}).(loopScope)
	scope.debugLogger = dl
	return context.WithValue(ctx, loopScopeKey{}, scope)
}

func (lr *LoopRunner) debugLoggerOf(ctx context.Context) *debuglog.Logger {
	if s, ok := ctx.Value(loopScopeKey{}).(loopScope); ok {
		return s.debugLogger
	}
	return nil
}

// syncWiring holds the call graph sync functions for one loop run, built once
// from the resolved semantic/legacy store. executeTool uses it to populate
// tool.Context sync fields, and the loop's fsnotify watcher / health check reuse
// the same batch and changed sync closures so all three layers stay consistent.
type syncWiring struct {
	dir         string
	hasSync     bool
	syncOne     func(relPath string) error
	syncBatch   func(relPaths []string) error
	syncChanged func() (int, error)
}

func (lr *LoopRunner) scopeFrom(ctx context.Context) loopScope {
	if s, ok := ctx.Value(loopScopeKey{}).(loopScope); ok {
		return s
	}
	return loopScope{
		store:     lr.Store,
		noteStore: lr.NoteStore,
		memory:    lr.Memory,
		tools:     lr.Tools,
	}
}

func (lr *LoopRunner) storeOf(ctx context.Context) *session.Store {
	if s := lr.scopeFrom(ctx).store; s != nil {
		return s
	}
	return lr.Store
}

func (lr *LoopRunner) recordCompactionEvent(
	ctx context.Context,
	sessionID session.SessionID,
	reason string,
	tokensBefore, tokensAfter, messagesBefore, messagesAfter int,
	tier, contextWindowTokens int,
	contextWindowSource string,
	cacheReset bool,
	stablePrefixTokens int,
	prefixHash string,
	compactionEpoch int,
) {
	ev := &session.CompactionEvent{
		SessionID:           sessionID,
		Reason:              reason,
		TokensBefore:        tokensBefore,
		TokensAfter:         tokensAfter,
		MessagesBefore:      messagesBefore,
		MessagesAfter:       messagesAfter,
		Tier:                tier,
		ContextWindowTokens: contextWindowTokens,
		ContextWindowSource: contextWindowSource,
		CacheReset:          cacheReset,
		StablePrefixTokens:  stablePrefixTokens,
		PrefixHash:          prefixHash,
		CompactionEpoch:     compactionEpoch,
	}
	if err := lr.storeOf(ctx).RecordCompactionEvent(ev); err != nil {
		slog.Error("record compaction event", "session", sessionID, "err", err)
	}
}

func (lr *LoopRunner) noteStoreOf(ctx context.Context) *note.Store {
	if s := lr.scopeFrom(ctx).noteStore; s != nil {
		return s
	}
	return lr.NoteStore
}

func (lr *LoopRunner) memoryOf(ctx context.Context) *memory.Memory {
	if s := lr.scopeFrom(ctx).memory; s != nil {
		return s
	}
	return lr.Memory
}

func (lr *LoopRunner) toolsOf(ctx context.Context) *tool.Registry {
	if s := lr.scopeFrom(ctx).tools; s != nil {
		return s
	}
	return lr.Tools
}

func (lr *LoopRunner) syncWiringFor(ctx context.Context, workDir string) *syncWiring {
	if s := lr.scopeFrom(ctx).syncWiring; s != nil {
		return s
	}
	return nil
}

func (lr *LoopRunner) callgraphStoreOf(_ context.Context, workDir string) *callgraph.Store {
	if lr.CallgraphStoreFor != nil && workDir != "" {
		return lr.CallgraphStoreFor(workDir)
	}
	return nil
}

func (lr *LoopRunner) semanticFor(_ context.Context, workDir string) *semantic.Service {
	if lr.SemanticFor != nil && workDir != "" {
		return lr.SemanticFor(workDir)
	}
	return nil
}

func (lr *LoopRunner) docindexStoreOf(_ context.Context, workDir string) *docindex.Store {
	if lr.DocindexStoreFor != nil && workDir != "" {
		return lr.DocindexStoreFor(workDir)
	}
	return nil
}

// WithWorkspace binds per-workspace stores/tools onto ctx for RunLoop and tool execution.
// Callers that know the request workspace should pass it here so StoreFor resolves correctly
// when LoopRunner.Store is nil (multi-workspace server mode).
func (lr *LoopRunner) WithWorkspace(ctx context.Context, workDir string) context.Context {
	return lr.bindScope(ctx, workDir)
}

// StoreForDir returns the session store for workDir, falling back to Store.
func (lr *LoopRunner) StoreForDir(workDir string) *session.Store {
	if lr.StoreFor != nil && workDir != "" {
		if s := lr.StoreFor(workDir); s != nil {
			return s
		}
	}
	return lr.Store
}

func (lr *LoopRunner) bindScope(ctx context.Context, workDir string) context.Context {
	scope := loopScope{
		store:     lr.Store,
		noteStore: lr.NoteStore,
		memory:    lr.Memory,
		tools:     lr.Tools,
	}
	if lr.StoreFor != nil {
		if s := lr.StoreFor(workDir); s != nil {
			scope.store = s
		}
	}
	if lr.NoteStoreFor != nil {
		if s := lr.NoteStoreFor(workDir); s != nil {
			scope.noteStore = s
		}
	}
	if lr.MemoryFor != nil {
		if m := lr.MemoryFor(workDir); m != nil {
			scope.memory = m
		}
	}
	if lr.ToolsFor != nil {
		if t := lr.ToolsFor(workDir); t != nil {
			scope.tools = t
		}
	}
	return withLoopScope(ctx, scope)
}

// buildSyncWiring builds the call graph sync closures once, from the resolved
// semantic or legacy callgraph store. It is called before the agent loop
// starts so the same closures are shared by the fsnotify watcher, health check
// and per-tool-call SyncCallGraph fields.
func (lr *LoopRunner) buildSyncWiring(ctx context.Context, workDir, dataDir string) *syncWiring {
	w := &syncWiring{dir: workDir}
	if sem := lr.semanticFor(ctx, dataDir); sem != nil {
		dir := workDir
		publishCallGraphUpdated := func(props map[string]string) {
			if lr.Bus == nil {
				return
			}
			if props == nil {
				props = map[string]string{}
			}
			if props["directory"] == "" {
				props["directory"] = dir
			}
			lr.Bus.Publish("callgraph.updated", props)
		}
		syncOne := func(relPath string) error {
			return sem.SyncFile(ctx, dir, relPath)
		}
		w.hasSync = true
		w.syncOne = func(relPath string) error {
			if err := syncOne(relPath); err != nil {
				return err
			}
			publishCallGraphUpdated(map[string]string{"file": relPath})
			return nil
		}
		w.syncBatch = func(relPaths []string) error {
			report, err := sem.SyncFiles(ctx, dir, relPaths)
			if err != nil {
				return err
			}
			if report.FilesSynced > 0 {
				publishCallGraphUpdated(map[string]string{
					"count": fmt.Sprintf("%d", report.FilesSynced),
				})
			}
			return nil
		}
		w.syncChanged = func() (int, error) {
			report, ran, err := sem.SyncChangedIfIdle(ctx, dir)
			if err != nil {
				return 0, err
			}
			if !ran {
				// A full build is already rewriting the same rows.
				return -1, nil
			}
			touched := report.FilesSynced + report.FilesRemoved
			if touched > 0 {
				publishCallGraphUpdated(map[string]string{
					"count": fmt.Sprintf("%d", touched),
				})
			}
			return touched, nil
		}
	} else if cgStore := lr.callgraphStoreOf(ctx, dataDir); cgStore != nil {
		dir := workDir
		store := cgStore
		publishCallGraphUpdated := func(props map[string]string) {
			if lr.Bus == nil {
				return
			}
			if props == nil {
				props = map[string]string{}
			}
			if props["directory"] == "" {
				props["directory"] = dir
			}
			lr.Bus.Publish("callgraph.updated", props)
		}
		w.hasSync = true
		w.syncOne = func(relPath string) error {
			if err := callgraph.SyncFileIfSource(store, dir, relPath); err != nil {
				return err
			}
			publishCallGraphUpdated(map[string]string{"file": relPath})
			return nil
		}
		w.syncBatch = func(relPaths []string) error {
			synced := 0
			var firstErr error
			for _, rel := range relPaths {
				if err := callgraph.SyncFileIfSource(store, dir, rel); err != nil {
					if firstErr == nil {
						firstErr = err
					}
					slog.Warn("callgraph batch sync failed", "file", rel, "err", err)
					continue
				}
				synced++
			}
			if synced > 0 {
				publishCallGraphUpdated(map[string]string{
					"count": fmt.Sprintf("%d", synced),
				})
			}
			return firstErr
		}
		w.syncChanged = func() (int, error) {
			files, err := callgraph.ChangedSourceFiles(dir, time.Now().Add(-5*time.Minute))
			if err != nil {
				return 0, err
			}
			if len(files) == 0 {
				return 0, nil
			}
			// Leverage batch sync for the legacy store.
			synced := 0
			var firstErr error
			for _, rel := range files {
				if err := callgraph.SyncFileIfSource(store, dir, rel); err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				synced++
			}
			if synced > 0 {
				publishCallGraphUpdated(map[string]string{
					"count": fmt.Sprintf("%d", synced),
				})
			}
			return synced, firstErr
		}
	}
	return w
}
