package tool

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

const (
	defaultExcerptChars = 1200
	maxVerifySymbols    = 4
)

var (
	backtickPattern    = regexp.MustCompile("`([^`]+)`")
	identifierPattern  = regexp.MustCompile(`\b[A-Z][A-Za-z0-9_]{2,}\b`)
	goFilePathPattern  = regexp.MustCompile(`(?:[\w.-]+/)*[\w.-]+\.(?:go|rs|py|ts|tsx|java)\b`)
)

// notePathForDocHit resolves the section or document note path for an index hit.
func notePathForDocHit(noteStore *note.Store, workspaceDir, relPath string, pageNum int) string {
	if noteStore == nil || workspaceDir == "" || relPath == "" {
		return ""
	}
	queries := []string{
		docindex.SectionNoteQuery(relPath, pageNum),
		docindex.NoteQueryKey(relPath),
	}
	for _, q := range queries {
		nt, err := noteStore.GetByQuery(workspaceDir, q)
		if err != nil || nt == nil || nt.Status != note.StatusDone {
			continue
		}
		return ".minicode/notes/" + nt.ID + ".md"
	}
	return ""
}

// loadNoteExcerpt returns note markdown content truncated to maxChars.
func loadNoteExcerpt(noteStore *note.Store, noteRelPath string, maxChars int) string {
	if noteStore == nil || noteRelPath == "" || maxChars <= 0 {
		return ""
	}
	id := strings.TrimSuffix(filepath.Base(filepath.FromSlash(noteRelPath)), ".md")
	if id == "" {
		return ""
	}
	nt, err := noteStore.Get(id)
	if err != nil || nt == nil || strings.TrimSpace(nt.Content) == "" {
		return ""
	}
	content := strings.TrimSpace(nt.Content)
	runes := []rune(content)
	if len(runes) > maxChars {
		return string(runes[:maxChars]) + "\n...(摘录已截断)"
	}
	return content
}

// excerptForHit prefers note body, then summary text.
func excerptForHit(noteStore *note.Store, hit docindex.SearchResult, notePath string, maxChars int) string {
	if notePath != "" {
		if ex := loadNoteExcerpt(noteStore, notePath, maxChars); ex != "" {
			return ex
		}
	}
	text := strings.TrimSpace(hit.Summary)
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	var body []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		body = append(body, line)
	}
	text = strings.Join(body, "\n")
	if text == "" {
		text = strings.TrimSpace(hit.Summary)
	}
	runes := []rune(text)
	if len(runes) > maxChars {
		return string(runes[:maxChars]) + "\n...(摘录已截断)"
	}
	return text
}

// extractVerifyCandidates collects symbol/path hints from a search hit.
func extractVerifyCandidates(hit docindex.SearchResult) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(s) < 3 || seen[s] {
			return
		}
		if strings.Contains(s, " ") && !strings.Contains(s, "/") {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	for _, label := range hit.Labels {
		for _, part := range strings.FieldsFunc(label, func(r rune) bool {
			return r == ',' || r == '·' || r == ';' || r == '/'
		}) {
			add(part)
		}
	}
	combined := hit.SectionTitle + "\n" + hit.Summary
	for _, m := range backtickPattern.FindAllStringSubmatch(combined, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	for _, m := range goFilePathPattern.FindAllString(combined, -1) {
		add(m)
	}
	for _, m := range identifierPattern.FindAllString(combined, -1) {
		if isCommonWord(m) {
			continue
		}
		add(m)
		if len(out) >= maxVerifySymbols*2 {
			break
		}
	}
	if len(out) > maxVerifySymbols*2 {
		out = out[:maxVerifySymbols*2]
	}
	return out
}

func isCommonWord(s string) bool {
	switch s {
	case "HTTP", "JSON", "API", "URL", "SQL", "XML", "HTML", "CSS", "TODO", "NOTE", "Agent", "Build", "Plan", "Chat":
		return true
	}
	if len(s) <= 3 {
		return true
	}
	for _, r := range s {
		if !unicode.IsUpper(r) {
			return false
		}
	}
	return len(s) <= 5
}

// verifyHitWithCallgraph checks candidate symbols against the callgraph store.
func verifyHitWithCallgraph(store *callgraph.Store, directory string, hit docindex.SearchResult) string {
	if store == nil || directory == "" {
		return ""
	}
	candidates := extractVerifyCandidates(hit)
	if len(candidates) == 0 {
		return ""
	}
	var lines []string
	checked := 0
	for _, sym := range candidates {
		if checked >= maxVerifySymbols {
			break
		}
		checked++
		nodes, err := store.SearchNodes(directory, sym, 2)
		if err != nil || len(nodes) == 0 {
			lines = append(lines, "   代码: ⚠ "+sym+" 调用图未找到（文档可能过期）")
			continue
		}
		n := nodes[0]
		lines = append(lines, "   代码: ✓ "+sym+" → "+filepath.ToSlash(n.FilePath)+":"+strconv.Itoa(n.Line))
	}
	return strings.Join(lines, "\n")
}
