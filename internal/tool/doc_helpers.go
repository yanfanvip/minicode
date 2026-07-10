package tool

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
)

const (
	defaultExcerptChars = 1200
	maxVerifySymbols    = 4
)

var (
	backtickPattern    = regexp.MustCompile("`([^`]+)`")
	identifierPattern  = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]{2,}\b`)
	goLowerFuncPattern = regexp.MustCompile(`\b[a-z][a-zA-Z0-9_]{2,}\b`)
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
	for _, m := range goLowerFuncPattern.FindAllString(combined, -1) {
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

// verifyHitWithSemantic checks candidate symbols via the unified Semantic API.
func verifyHitWithSemantic(api semantic.API, directory string, hit docindex.SearchResult) string {
	if api == nil || directory == "" {
		return verifyHitWithCallgraph(nil, directory, hit)
	}
	candidates := extractVerifyCandidates(hit)
	if len(candidates) == 0 {
		return ""
	}
	var lines []string
	checked := 0
	ctx := context.Background()
	for _, sym := range candidates {
		if checked >= maxVerifySymbols {
			break
		}
		checked++
		hits, err := api.Search(ctx, semantic.Query{
			Directory: directory,
			Text:      sym,
			Limit:     3,
			Mode:      semantic.ModePrecise,
		})
		if err != nil || len(hits) == 0 {
			lines = append(lines, "   代码: ⚠ "+sym+" 调用图未找到（文档可能过期）")
			continue
		}
		n := pickBestVerifyHit(hits, hit, sym)
		lines = append(lines, "   代码: ✓ "+sym+" → "+filepath.ToSlash(n.FilePath)+":"+strconv.Itoa(n.Line))
	}
	return strings.Join(lines, "\n")
}

func pickBestVerifyHit(hits []semantic.SymbolHit, hit docindex.SearchResult, sym string) semantic.SymbolHit {
	if len(hits) == 1 {
		return hits[0]
	}
	rel := filepath.ToSlash(hit.DocPath)
	for _, h := range hits {
		if strings.EqualFold(h.Name, sym) && strings.Contains(h.FilePath, rel) {
			return h
		}
	}
	for _, h := range hits {
		if strings.EqualFold(h.Name, sym) {
			return h
		}
	}
	return hits[0]
}

// verifyHitWithCallgraph checks candidate symbols against the legacy callgraph store.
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

// appendMatchingInsightNotes appends task insight notes whose title/content match query terms.
func appendMatchingInsightNotes(sb *strings.Builder, noteStore *note.Store, workspaceDir, query string, max int) {
	if noteStore == nil || workspaceDir == "" || query == "" || max <= 0 {
		return
	}
	notes, err := noteStore.List(workspaceDir)
	if err != nil || len(notes) == 0 {
		return
	}
	terms := insightQueryTerms(query)
	if len(terms) == 0 {
		return
	}
	type scored struct {
		n     *note.Note
		score int
	}
	var hits []scored
	for _, nt := range notes {
		if nt.Status != note.StatusDone {
			continue
		}
		if nt.Source != note.SourceInsight && !strings.HasPrefix(nt.Query, insightQueryPrefix) {
			continue
		}
		text := strings.ToLower(nt.Title + "\n" + nt.Content)
		score := 0
		for _, term := range terms {
			if strings.Contains(text, term) {
				score++
			}
		}
		if score > 0 {
			hits = append(hits, scored{n: nt, score: score})
		}
	}
	if len(hits) == 0 {
		return
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].n.UpdatedAt > hits[j].n.UpdatedAt
	})
	sb.WriteString("\n--- 相关任务沉淀 ---\n")
	for i, h := range hits {
		if i >= max {
			break
		}
		path := ".minicode/notes/" + h.n.ID + ".md"
		sb.WriteString(fmt.Sprintf("· %s (%s)\n", h.n.Title, path))
		if ex := loadNoteExcerpt(noteStore, path, 300); ex != "" {
			preview := strings.ReplaceAll(ex, "\n", " ")
			if len([]rune(preview)) > 120 {
				preview = string([]rune(preview)[:120]) + "..."
			}
			sb.WriteString("  ")
			sb.WriteString(preview)
			sb.WriteByte('\n')
		}
	}
}

func insightQueryTerms(query string) []string {
	seen := make(map[string]bool)
	var terms []string
	for _, raw := range strings.Fields(strings.ToLower(query)) {
		raw = strings.Trim(raw, "，。、；：\"'()[]")
		if len(raw) < 2 || seen[raw] {
			continue
		}
		seen[raw] = true
		terms = append(terms, raw)
	}
	return terms
}
