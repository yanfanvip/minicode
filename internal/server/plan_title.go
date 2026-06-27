package server

import (
	"strings"
	"unicode"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// sanitizePlanTitle normalizes LLM or fallback output into a short sidebar title.
func sanitizePlanTitle(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.IndexAny(raw, "\n\r"); idx >= 0 {
		raw = raw[:idx]
	}
	raw = strings.TrimSpace(raw)
	for strings.HasPrefix(raw, "#") {
		raw = strings.TrimSpace(strings.TrimLeft(raw, "#"))
	}
	raw = strings.Trim(raw, "\"'`#*- ")
	lower := strings.ToLower(raw)
	for _, prefix := range []string{
		"title:", "plan title:", "plan:",
		"标题：", "标题:", "计划标题：", "计划标题:", "计划：", "计划:",
	} {
		if strings.HasPrefix(lower, prefix) {
			raw = strings.TrimSpace(raw[len(prefix):])
			lower = strings.ToLower(raw)
		}
	}
	raw = strings.Trim(raw, "\"'`#*- ")
	if raw == "" {
		return ""
	}
	if looksLikeReasoningDump(raw) {
		return ""
	}
	if strings.Count(raw, "。") > 1 || strings.Count(raw, ".") > 2 {
		return ""
	}
	runes := []rune(raw)
	if len(runes) > 30 {
		raw = string(runes[:30])
	}
	return strings.TrimSpace(raw)
}

// excerptTitle builds a fallback title from the user's first message.
func excerptTitle(s string, maxWords int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\n", " ")
	words := strings.Fields(s)
	if len(words) >= 2 {
		if len(words) > maxWords {
			words = words[:maxWords]
		}
		title := strings.Join(words, " ")
		runes := []rune(title)
		if len(runes) > 40 {
			return string(runes[:40])
		}
		return title
	}
	runes := []rune(s)
	maxRunes := maxWords * 4
	if maxRunes > 24 {
		maxRunes = 24
	}
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return s
}

func pickTitleModel(pr provider.Provider, preferred string) string {
	models := pr.Models()
	for _, m := range models {
		id := strings.ToLower(m.ID)
		if strings.Contains(id, "haiku") ||
			strings.Contains(id, "mini") ||
			strings.Contains(id, "flash") ||
			strings.Contains(id, "lite") {
			return m.ID
		}
	}
	if preferred != "" {
		return preferred
	}
	for _, m := range models {
		if m.Default {
			return m.ID
		}
	}
	if len(models) > 0 {
		return models[0].ID
	}
	return ""
}

func looksLikeReasoningDump(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	if len([]rune(s)) > 80 {
		return true
	}
	lower := strings.ToLower(s)
	for _, marker := range []string{
		"let me", "i need to", "the user", "用户想要", "我需要", "首先", "接下来",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	spaces := strings.Count(s, " ")
	if spaces >= 8 && !hasCJK(s) {
		return true
	}
	return false
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
