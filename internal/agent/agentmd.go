package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/prompt"
)

const maxAgentMDSize = 32 * 1024 // 32KB

type agentMDCacheEntry struct {
	fingerprint int64
	content     string
}

var agentMDCache sync.Map

func agentMDFingerprint(filePath string) int64 {
	info, err := os.Stat(filePath)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

// LoadAgentMD loads <workspace>/.minicode/AGENT.md, falling back to the built-in default.
func LoadAgentMD(workspace string) string {
	workspace = filepath.Clean(workspace)
	if workspace == "" {
		return loadBuiltinAgentMD()
	}
	if err := paths.MigrateLegacyPromptFiles(workspace); err != nil {
		slog.Warn("migrate legacy AGENT.md", "workspace", workspace, "err", err)
	}

	filePath := paths.AgentMDPath(workspace)
	fp := agentMDFingerprint(filePath)
	if cached, ok := agentMDCache.Load(workspace); ok {
		entry := cached.(agentMDCacheEntry)
		if entry.fingerprint == fp {
			return entry.content
		}
	}

	result := loadAgentMDFile(workspace, filePath)
	if result == "" {
		result = loadBuiltinAgentMD()
	}
	agentMDCache.Store(workspace, agentMDCacheEntry{fingerprint: fp, content: result})
	return result
}

func loadBuiltinAgentMD() string {
	trimmed := strings.TrimSpace(prompt.DefaultAgentMD)
	if trimmed == "" {
		return ""
	}
	return fmt.Sprintf("\n\n<agent-md path=\"%s\">\n%s\n</agent-md>", paths.AgentMDRelPath()+" (builtin)", trimmed)
}

func loadAgentMDFile(workspace, filePath string) string {
	content, err := os.ReadFile(filePath)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("failed to read AGENT.md", "path", filePath, "err", err)
		}
		return ""
	}
	trimmed := strings.TrimSpace(string(content))
	if trimmed == "" {
		return ""
	}
	if len(trimmed) > maxAgentMDSize {
		trimmed = trimmed[:maxAgentMDSize]
		slog.Warn("AGENT.md truncated due to size limit", "path", filePath, "limit", maxAgentMDSize)
	}
	return fmt.Sprintf("\n\n<agent-md path=\"%s\">\n%s\n</agent-md>", paths.AgentMDRelPath(), trimmed)
}
