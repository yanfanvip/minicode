package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	agentMDFilename = "AGENT.md"
	maxAgentMDSize  = 32 * 1024 // 32KB max total across all files
)

// agentMD cache to avoid repeated file reads
var (
	agentMDCache sync.Map // map[dir]string
	agentMDMu    sync.RWMutex
)

// LoadAgentMD discovers and loads AGENT.md files by walking from dir up to
// the filesystem root. Files are returned in root-to-leaf order (outermost
// first), so that closer/leaf files appear later in the concatenated result
// and naturally take precedence for the LLM.
//
// Missing files are silently skipped. Permission or read errors are logged
// as warnings and the file is skipped.
//
// ✅ 优化: 使用缓存避免重复读取文件
func LoadAgentMD(dir string) string {
	// Check cache first
	if cached, ok := agentMDCache.Load(dir); ok {
		return cached.(string)
	}

	paths := discoverAgentMDPaths(dir)
	if len(paths) == 0 {
		agentMDCache.Store(dir, "")
		return ""
	}

	var b strings.Builder
	var totalSize int

	for _, p := range paths {
		content, err := os.ReadFile(p)
		if err != nil {
			if !os.IsNotExist(err) {
				slog.Warn("failed to read AGENT.md", "path", p, "err", err)
			}
			continue
		}

		trimmed := strings.TrimSpace(string(content))
		if trimmed == "" {
			continue
		}

		remaining := maxAgentMDSize - totalSize
		if remaining <= 0 {
			slog.Warn("AGENT.md total size exceeds limit, skipping remaining files", "limit", maxAgentMDSize)
			break
		}

		if len(trimmed) > remaining {
			trimmed = trimmed[:remaining]
			slog.Warn("AGENT.md truncated due to size limit", "path", p, "limit", maxAgentMDSize)
		}

		relPath, err := filepath.Rel(dir, p)
		if err != nil {
			relPath = p
		}

		fmt.Fprintf(&b, "\n\n<agent-md path=\"%s\">\n%s\n</agent-md>", relPath, trimmed)
		totalSize += len(trimmed)
	}

	result := b.String()
	// Store in cache
	agentMDCache.Store(dir, result)
	return result
}

// discoverAgentMDPaths walks from dir up to the filesystem root,
// collecting AGENT.md file paths. Returns paths in root-to-leaf order
// (outermost first, innermost last).
func discoverAgentMDPaths(dir string) []string {
	var paths []string

	current := dir
	for {
		candidate := filepath.Join(current, agentMDFilename)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			paths = append(paths, candidate)
		}

		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}

	// Reverse to get root-to-leaf order
	for i, j := 0, len(paths)-1; i < j; i, j = i+1, j-1 {
		paths[i], paths[j] = paths[j], paths[i]
	}

	return paths
}