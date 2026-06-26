// Package paths resolves minicode state, config, and data file locations.
//
// By default workspace data lives under <workspace>/.minicode/ and global config
// under ~/.minicode/. When SetDataDir is called (via --data-dir or MINICODE_DATA_DIR),
// everything is consolidated under a single root:
//
//	<data-dir>/
//	  config.db      — global settings (providers, memory, search, …)
//	  minicode.db      — workspace DB (sessions, call graph, doc index, notes, plans)
//	  memory.db      — agentic memory graph
//	  notes/         — note markdown files
//	  archives/      — archived plans
//	  worktrees/     — git worktrees for plan tasks
//	  chain-merges/  — temporary merge worktrees
//	  embed-model/   — local embedding model cache
package paths

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	mu      sync.RWMutex
	dataDir string // absolute; empty → legacy split layout
)

// SetDataDir configures a unified data root. Pass an absolute path; callers
// should resolve and create the directory before calling this.
func SetDataDir(dir string) {
	mu.Lock()
	defer mu.Unlock()
	dataDir = dir
}

// DataDir returns the configured unified data root, or "" for legacy layout.
func DataDir() string {
	mu.RLock()
	defer mu.RUnlock()
	return dataDir
}

// UsingCustomDataDir reports whether a unified data directory is active.
func UsingCustomDataDir() bool {
	return DataDir() != ""
}

// StateRoot returns the directory holding workspace-scoped state files.
func StateRoot(workspace string) string {
	if d := DataDir(); d != "" {
		return d
	}
	return filepath.Join(workspace, ".minicode")
}

// GlobalConfigDB returns the path to the global configuration database.
func GlobalConfigDB() string {
	if d := DataDir(); d != "" {
		return filepath.Join(d, "config.db")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.TempDir()
	}
	return filepath.Join(home, ".minicode", "config.db")
}

// WorkspaceDB returns the path to the workspace SQLite database.
func WorkspaceDB(workspace string) string {
	return filepath.Join(StateRoot(workspace), "minicode.db")
}

// MemoryDB returns the path to the agentic memory database.
func MemoryDB() string {
	if p := strings.TrimSpace(os.Getenv("MINICODE_MEMORY_DB_PATH")); p != "" {
		return p
	}
	if d := DataDir(); d != "" {
		return filepath.Join(d, "memory.db")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.TempDir()
	}
	return filepath.Join(home, ".minicode", "memory.db")
}

// NotesDir returns the directory for note markdown files.
func NotesDir(workspace string) string {
	return filepath.Join(StateRoot(workspace), "notes")
}

// ArchivesDir returns the directory for archived plan markdown files.
func ArchivesDir(workspace string) string {
	return filepath.Join(StateRoot(workspace), "archives")
}

// WorktreesDir returns the parent directory for git task worktrees.
func WorktreesDir(workspace string) string {
	return filepath.Join(StateRoot(workspace), "worktrees")
}

// ChainMergesDir returns the parent directory for chain-merge worktrees.
func ChainMergesDir(workspace string) string {
	return filepath.Join(StateRoot(workspace), "chain-merges")
}

// EmbedModelDir returns the cache directory for the local embedding model.
func EmbedModelDir() string {
	if env := strings.TrimSpace(os.Getenv("MINICODE_EMBED_MODEL_DIR")); env != "" {
		return env
	}
	if d := DataDir(); d != "" {
		return filepath.Join(d, "embed-model")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return filepath.Join(os.TempDir(), "minicode-embed-model")
	}
	return filepath.Join(home, ".minicode", "embed-model")
}

// LightpandaDir returns the cache directory for the Lightpanda browser binary.
func LightpandaDir() string {
	if env := strings.TrimSpace(os.Getenv("MINICODE_LIGHTPANDA_DIR")); env != "" {
		return env
	}
	if d := DataDir(); d != "" {
		return filepath.Join(d, "lightpanda")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return filepath.Join(os.TempDir(), "minicode-lightpanda")
	}
	return filepath.Join(home, ".minicode", "lightpanda")
}

// NotesGlobPattern returns a glob pattern (for the glob tool) covering note files.
func NotesGlobPattern(workspace string) string {
	return relOrAbsGlob(workspace, NotesDir(workspace))
}

// ArchivesRelDir returns a path suitable for agent prompts (relative to workspace when possible).
func ArchivesRelDir(workspace string) string {
	dir := ArchivesDir(workspace)
	if rel, ok := relToWorkspace(workspace, dir); ok {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(dir)
}

func relOrAbsGlob(workspace, dir string) string {
	if rel, ok := relToWorkspace(workspace, dir); ok {
		return filepath.ToSlash(filepath.Join(rel, "*.md"))
	}
	return filepath.ToSlash(filepath.Join(dir, "*.md"))
}

func relToWorkspace(workspace, target string) (string, bool) {
	rel, err := filepath.Rel(workspace, target)
	if err != nil {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return rel, true
}

// EnsureStateDirs creates standard subdirectories under the state root.
func EnsureStateDirs(workspace string) error {
	root := StateRoot(workspace)
	for _, sub := range []string{"notes", "archives", "worktrees", "chain-merges"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// MCPConfigPath returns the project-level MCP config file (Cursor-style mcp.json).
func MCPConfigPath(workspace string) string {
	return filepath.Join(StateRoot(workspace), "mcp.json")
}

// GlobalMCPConfigPath returns the user-level MCP config file.
func GlobalMCPConfigPath() string {
	if d := DataDir(); d != "" {
		return filepath.Join(d, "global-mcp.json")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.TempDir()
	}
	return filepath.Join(home, ".minicode", "mcp.json")
}

// SocketPath returns the Unix domain socket file path.
// When a unified data directory is configured, the socket lives under it;
// otherwise it falls back to the workspace state root (.minicode/minicode.sock).
func SocketPath(workspace string) string {
	if d := DataDir(); d != "" {
		return filepath.Join(d, "minicode.sock")
	}
	return filepath.Join(StateRoot(workspace), "minicode.sock")
}
