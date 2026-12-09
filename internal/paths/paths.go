// Package paths resolves minicode state, config, and data file locations.
//
// Global settings (providers, models, MCP, caches) live under GlobalRoot()
// (default: <cwd>/.global, overridable via --data-dir).
//
// Workspace-scoped data (sessions, call graph, agent memory, plans)
// lives under <workspace>/.minicode/.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	mu         sync.RWMutex
	dataDir    string // absolute global root; empty before init → legacy ~/.minicode
	socketPath string // absolute unix socket path; empty → <GlobalRoot>/minicode.sock
)

// SetDataDir configures the global data root (API keys, MCP, model caches, …).
func SetDataDir(dir string) {
	mu.Lock()
	defer mu.Unlock()
	dataDir = dir
}

// DataDir returns the global data root, or "" before initialization.
func DataDir() string {
	mu.RLock()
	defer mu.RUnlock()
	return dataDir
}

// GlobalRoot returns the directory for global configuration and shared caches.
func GlobalRoot() string {
	if d := DataDir(); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.TempDir()
	}
	return filepath.Join(home, ".minicode")
}

// UsingCustomDataDir reports whether an explicit global root was configured.
func UsingCustomDataDir() bool {
	return DataDir() != ""
}

// StateRoot returns the per-workspace state directory (<workspace>/.minicode).
func StateRoot(workspace string) string {
	return filepath.Join(workspace, ".minicode")
}

// GlobalConfigDB returns the path to the global configuration database.
func GlobalConfigDB() string {
	return filepath.Join(GlobalRoot(), "config.db")
}

// WorkspaceDB returns the path to a workspace SQLite database.
func WorkspaceDB(workspace string) string {
	return filepath.Join(StateRoot(workspace), "minicode.db")
}

// MemoryDB returns the agentic memory database path for a workspace.
// Since memory tables are now merged into the workspace database, this returns
// the same path as WorkspaceDB.
func MemoryDB(workspace string) string {
	if p := strings.TrimSpace(os.Getenv("MINICODE_MEMORY_DB_PATH")); p != "" {
		return p
	}
	return WorkspaceDB(workspace)
}

// PlansDir returns the directory for in-progress and locked plan markdown files.
func PlansDir(workspace string) string {
	return filepath.Join(StateRoot(workspace), "plan")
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
	return filepath.Join(GlobalRoot(), "embed-model")
}

// PlansRelDir returns a path suitable for agent prompts (relative to workspace when possible).
func PlansRelDir(workspace string) string {
	dir := PlansDir(workspace)
	if rel, ok := relToWorkspace(workspace, dir); ok {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(dir)
}

// PlansGlobPattern returns a glob pattern (for the glob tool) covering plan files.
func PlansGlobPattern(workspace string) string {
	return relOrAbsGlob(workspace, PlansDir(workspace))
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

// IsTaskWorktreeCheckout reports whether dir is a task git worktree checkout
// (<workspace>/.minicode/worktrees/...).
func IsTaskWorktreeCheckout(dir string) bool {
	if dir == "" {
		return false
	}
	return strings.Contains(filepath.ToSlash(filepath.Clean(dir)), "/.minicode/worktrees/")
}

// EnsureStateDirs creates standard subdirectories under the workspace state root.
func EnsureStateDirs(workspace string) error {
	root := StateRoot(workspace)
	for _, sub := range []string{"plan", "archives", "worktrees", "chain-merges"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// EnsureGitignore appends ".minicode/" to the workspace .gitignore when missing.
// Works without git installed.
func EnsureGitignore(workspace string) error {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return fmt.Errorf("workspace path required")
	}
	gitignorePath := filepath.Join(workspace, ".gitignore")
	const entry = ".minicode/"
	data, err := os.ReadFile(gitignorePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(data)
	if gitignoreHasMinicodeEntry(content) {
		return nil
	}
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if len(strings.TrimSpace(content)) == 0 {
		content = "# minicode workspace state (managed by minicode — do not commit)\n"
	} else if !strings.Contains(content, "minicode") {
		content += "\n# minicode workspace state (managed by minicode — do not commit)\n"
	}
	content += entry + "\n"
	return os.WriteFile(gitignorePath, []byte(content), 0o644)
}

func gitignoreHasMinicodeEntry(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSuffix(line, "/")
		if line == ".minicode" || strings.HasPrefix(line, ".minicode/") {
			return true
		}
	}
	return strings.Contains(content, ".minicode/")
}

// GlobalMCPConfigPath returns the global MCP config file (Cursor-style mcp.json).
func GlobalMCPConfigPath() string {
	return filepath.Join(GlobalRoot(), "mcp.json")
}

// MCPConfigPath is an alias for GlobalMCPConfigPath (MCP is global-only).
func MCPConfigPath(_ string) string {
	return GlobalMCPConfigPath()
}

// SetSocketPath configures the Unix domain socket file path used in socket listen mode.
func SetSocketPath(path string) {
	mu.Lock()
	defer mu.Unlock()
	socketPath = path
}

// SocketPath returns the Unix domain socket file path.
// Default: <GlobalRoot>/minicode.sock. Override via SetSocketPath or MINICODE_SOCKET_PATH.
func SocketPath(_ string) string {
	mu.RLock()
	defer mu.RUnlock()
	if socketPath != "" {
		return socketPath
	}
	return filepath.Join(GlobalRoot(), "minicode.sock")
}

// TopLevelDirs lists interesting depth-1 subdirectory names (with trailing "/")
// below dir, skipping hidden dirs and heavy build/dependency dirs. Used to
// disclose workspace layout so relative paths carry the right subdirectory
// prefix. Returns nil when dir is empty or unreadable.
func TopLevelDirs(dir string, max int) []string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	if max <= 0 {
		max = 8
	}
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
			continue
		}
		names = append(names, name+"/")
		if len(names) >= max {
			break
		}
	}
	return names
}
