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

// filterAgentMDForRole keeps the shared exploration preface plus only the
// matching mode section. Injecting the full AGENT.md into Plan/Breakdown caused
// models to follow Build-mode "implement and commit" instructions in planning chat.
//
// For roles without a dedicated section (search/index/callgraph/…), only the
// shared preface is returned instead of the full document, saving ~1300 tokens.
func filterAgentMDForRole(agentMD string, role string) string {
	sectionTitle, ok := agentMDSectionTitle(role)

	inner, prefix, suffix, ok2 := unwrapAgentMD(agentMD)
	if !ok2 {
		inner = strings.TrimSpace(agentMD)
		prefix, suffix = "", ""
	}

	if ok {
		filtered := extractAgentMDSections(inner, sectionTitle)
		if filtered == "" {
			return agentMD
		}
		if prefix == "" && suffix == "" {
			return "\n\n" + filtered
		}
		return prefix + filtered + suffix
	}

	// Unknown role: return only the shared preface (everything before the first
	// mode section), not the full document.
	preface := extractSharedPreface(inner)
	if preface == "" {
		return agentMD
	}
	if prefix == "" && suffix == "" {
		return "\n\n" + preface
	}
	return prefix + preface + suffix
}

func agentMDSectionTitle(role string) (string, bool) {
	switch role {
	case "build", "task":
		return "Build 模式", true
	case "plan":
		return "Plan 模式", true
	case "chat":
		return "Chat 模式", true
	case "breakdown":
		return "Breakdown 模式", true
	case "note":
		return "Note 模式", true
	default:
		return "", false
	}
}

func unwrapAgentMD(content string) (inner, prefix, suffix string, ok bool) {
	start := strings.Index(content, "<agent-md")
	if start < 0 {
		return "", "", "", false
	}
	openEnd := strings.Index(content[start:], ">")
	if openEnd < 0 {
		return "", "", "", false
	}
	openEnd = start + openEnd + 1
	closeTag := "</agent-md>"
	closeStart := strings.LastIndex(content, closeTag)
	if closeStart < openEnd {
		return "", "", "", false
	}
	return strings.TrimSpace(content[openEnd:closeStart]), content[:openEnd] + "\n", "\n" + content[closeStart:], true
}

func extractAgentMDSections(inner, sectionTitle string) string {
	lines := strings.Split(inner, "\n")
	var shared []string
	var section []string
	inSection := false
	foundSection := false
	pastShared := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			title := strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			if title == sectionTitle {
				inSection = true
				foundSection = true
				pastShared = true
				section = append(section, line)
				continue
			}
			if isAgentModeSection(title) {
				inSection = false
				pastShared = true
				continue
			}
		}
		if inSection {
			section = append(section, line)
			continue
		}
		if !pastShared {
			shared = append(shared, line)
		}
	}
	if !foundSection {
		return ""
	}

	out := strings.TrimSpace(strings.Join(shared, "\n"))
	sec := strings.TrimSpace(strings.Join(section, "\n"))
	if out == "" {
		return sec
	}
	if sec == "" {
		return out
	}
	return out + "\n\n---\n\n" + sec
}

// extractSharedPreface returns the lines before the first ## mode section.
// This is the shared exploration/convention content relevant to all roles.
func extractSharedPreface(inner string) string {
	lines := strings.Split(inner, "\n")
	var shared []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") && isAgentModeSection(strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))) {
			break
		}
		shared = append(shared, line)
	}
	return strings.TrimSpace(strings.Join(shared, "\n"))
}

func isAgentModeSection(title string) bool {
	switch title {
	case "Build 模式", "Plan 模式", "Chat 模式", "Breakdown 模式", "Note 模式":
		return true
	default:
		return false
	}
}
