package paths

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const (
	AgentMDFilename  = "AGENT.md"
	MemoryMDFilename = "MEMORY.md"
)

// AgentMDRelPath is the workspace-relative path to AGENT.md.
func AgentMDRelPath() string {
	return filepath.ToSlash(filepath.Join(".minicode", AgentMDFilename))
}

// MemoryMDRelPath is the workspace-relative path to MEMORY.md.
func MemoryMDRelPath() string {
	return filepath.ToSlash(filepath.Join(".minicode", MemoryMDFilename))
}

// AgentMDPath returns <workspace>/.minicode/AGENT.md.
func AgentMDPath(workspace string) string {
	return filepath.Join(StateRoot(workspace), AgentMDFilename)
}

// MemoryMDPath returns <workspace>/.minicode/MEMORY.md.
func MemoryMDPath(workspace string) string {
	return filepath.Join(StateRoot(workspace), MemoryMDFilename)
}

// IsWorkspacePromptRelPath reports agent/memory markdown under .minicode/.
func IsWorkspacePromptRelPath(path string) bool {
	switch filepath.ToSlash(filepath.Clean(path)) {
	case AgentMDRelPath(), MemoryMDRelPath():
		return true
	default:
		return false
	}
}

// IsAgentWritableStateFile reports whether agents may edit AGENT.md or MEMORY.md under state root.
func IsAgentWritableStateFile(stateRoot, absPath string) bool {
	if !underStateRoot(stateRoot, absPath) {
		return false
	}
	rel, err := filepath.Rel(stateRoot, absPath)
	if err != nil {
		return false
	}
	switch filepath.ToSlash(rel) {
	case AgentMDFilename, MemoryMDFilename:
		return true
	default:
		return false
	}
}

func underStateRoot(stateRoot, absPath string) bool {
	stateRoot = filepath.Clean(stateRoot)
	absPath = filepath.Clean(absPath)
	if absPath == stateRoot {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(absPath, stateRoot+sep)
}

// MigrateLegacyPromptFiles moves AGENT.md/MEMORY.md from the workspace root into .minicode/.
func MigrateLegacyPromptFiles(workspace string) error {
	workspace = filepath.Clean(workspace)
	if workspace == "" {
		return nil
	}
	if err := EnsureStateDirs(workspace); err != nil {
		return err
	}
	for _, name := range []string{AgentMDFilename, MemoryMDFilename} {
		if err := migrateLegacyPromptFile(workspace, name); err != nil {
			return err
		}
	}
	return nil
}

func migrateLegacyPromptFile(workspace, filename string) error {
	legacy := filepath.Join(workspace, filename)
	target := filepath.Join(StateRoot(workspace), filename)
	if _, err := os.Stat(legacy); err != nil {
		return nil
	}
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	data, err := os.ReadFile(legacy)
	if err != nil {
		return fmt.Errorf("read legacy %s: %w", filename, err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return fmt.Errorf("migrate %s to .minicode: %w", filename, err)
	}
	if err := os.Remove(legacy); err != nil {
		slog.Warn("migrated prompt file but failed to remove legacy copy", "file", legacy, "err", err)
	} else {
		slog.Info("migrated workspace prompt file to .minicode", "from", legacy, "to", target)
	}
	return nil
}
