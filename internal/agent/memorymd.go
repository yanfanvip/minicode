package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const maxMemoryMDSize = 64 * 1024 // 64KB

type memoryMDCacheEntry struct {
	fingerprint int64
	content     string
}

var memoryMDCache sync.Map

func memoryMDFingerprint(filePath string) int64 {
	info, err := os.Stat(filePath)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

// LoadMemoryMD loads <workspace>/.minicode/MEMORY.md.
func LoadMemoryMD(workspace string) string {
	workspace = filepath.Clean(workspace)
	if workspace == "" {
		return ""
	}
	if err := paths.MigrateLegacyPromptFiles(workspace); err != nil {
		slog.Warn("migrate legacy MEMORY.md", "workspace", workspace, "err", err)
	}

	filePath := paths.MemoryMDPath(workspace)
	fp := memoryMDFingerprint(filePath)
	if cached, ok := memoryMDCache.Load(workspace); ok {
		entry := cached.(memoryMDCacheEntry)
		if entry.fingerprint == fp {
			return entry.content
		}
	}

	result := loadMemoryMDFile(workspace, filePath)
	memoryMDCache.Store(workspace, memoryMDCacheEntry{fingerprint: fp, content: result})
	return result
}

func loadMemoryMDFile(workspace, filePath string) string {
	content, err := os.ReadFile(filePath)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("failed to read MEMORY.md", "path", filePath, "err", err)
		}
		return ""
	}
	trimmed := strings.TrimSpace(string(content))
	if trimmed == "" {
		return ""
	}
	if len(trimmed) > maxMemoryMDSize {
		trimmed = trimmed[:maxMemoryMDSize]
		slog.Warn("MEMORY.md truncated due to size limit", "path", filePath, "limit", maxMemoryMDSize)
	}
	return fmt.Sprintf("\n\n<memory-md path=\"%s\">\n%s\n</memory-md>", paths.MemoryMDRelPath(), trimmed)
}
