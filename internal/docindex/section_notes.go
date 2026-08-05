package docindex

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

const (
	sectionNoteQueryPrefix = "doc-index:sec:"
	childPreviewRunes      = 50
)

// SectionNoteQuery returns a stable query key for one document section.
func SectionNoteQuery(relPath string, pageNum int) string {
	return fmt.Sprintf("%s%s#p%d", sectionNoteQueryPrefix, filepath.ToSlash(relPath), pageNum)
}

type sectionNode struct {
	entry    *PageEntry
	pageNum  int
	level    int
	title    string
	text     string
	children []*sectionNode
}

// SyncSectionNotes writes one note per section, leaf sections first with full body text.
// Parent sections reference child notes via links instead of duplicating child content.
// It returns the number of notes successfully synced.
func SyncSectionNotes(noteStore *note.Store, workspaceDir, docPath string, entries []*PageEntry, sectionTextFor func(pageNum int) string) (int, error) {
	if noteStore == nil || len(entries) == 0 {
		return 0, nil
	}
	relPath, err := filepath.Rel(workspaceDir, docPath)
	if err != nil {
		relPath = docPath
	}
	relPath = filepath.ToSlash(relPath)

	texts := make(map[int]string)
	for _, e := range entries {
		if sectionTextFor == nil {
			continue
		}
		if t := strings.TrimSpace(sectionTextFor(e.PageNum)); t != "" {
			texts[e.PageNum] = t
		}
	}

	root := buildSectionTree(entries, texts)
	if root == nil {
		return 0, nil
	}

	noteIDs := make(map[int]string)
	synced := 0
	for _, node := range postOrderSections(root) {
		if node.entry == nil {
			continue
		}
		noteID, err := syncSectionNote(noteStore, workspaceDir, relPath, node, noteIDs)
		if err != nil {
			slog.Warn("section note sync skipped", "path", relPath, "page", node.pageNum, "title", node.title, "err", err)
			continue
		}
		noteIDs[node.pageNum] = noteID
		synced++
	}
	slog.Info("section notes synced", "path", relPath, "sections", len(entries), "notes", synced)
	if err := pruneSectionNotes(noteStore, workspaceDir, relPath, noteIDs); err != nil {
		slog.Warn("prune section notes failed", "path", relPath, "err", err)
	}
	return synced, nil
}

// DeleteSectionNotes removes every section note belonging to a document.
// Used when the source file disappeared, so its notes do not outlive it.
func DeleteSectionNotes(noteStore *note.Store, workspaceDir, docPath string) error {
	if noteStore == nil {
		return nil
	}
	relPath, err := filepath.Rel(workspaceDir, docPath)
	if err != nil {
		relPath = docPath
	}
	return pruneSectionNotes(noteStore, workspaceDir, filepath.ToSlash(relPath), nil)
}

func pruneSectionNotes(noteStore *note.Store, workspaceDir, relPath string, active map[int]string) error {
	notes, err := noteStore.List(workspaceDir)
	if err != nil {
		return err
	}
	secPrefix := sectionNoteQueryPrefix + filepath.ToSlash(relPath) + "#p"
	kpPrefix := "doc-index:kp:" + filepath.ToSlash(relPath) + "#"
	for _, n := range notes {
		switch {
		case strings.HasPrefix(n.Query, secPrefix):
			pageNum := parseSectionNotePage(n.Query, secPrefix)
			if pageNum <= 0 || active[pageNum] == "" {
				if err := noteStore.Delete(n.ID); err != nil {
					return err
				}
			}
		case strings.HasPrefix(n.Query, kpPrefix):
			if err := noteStore.Delete(n.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseSectionNotePage(query, prefix string) int {
	if !strings.HasPrefix(query, prefix) {
		return 0
	}
	var pageNum int
	if _, err := fmt.Sscanf(strings.TrimPrefix(query, prefix), "%d", &pageNum); err != nil {
		return 0
	}
	return pageNum
}

func buildSectionTree(entries []*PageEntry, texts map[int]string) *sectionNode {
	if len(entries) == 0 {
		return nil
	}
	sorted := append([]*PageEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].PageNum < sorted[j].PageNum
	})

	root := &sectionNode{level: 0, title: ""}
	stack := []*sectionNode{root}

	for _, e := range sorted {
		level := e.HeadingLevel
		if level <= 0 {
			level = 1
		}
		title := strings.TrimSpace(e.SectionTitle)
		if title == "" {
			title = fmt.Sprintf("第 %d 节", e.PageNum)
		}
		node := &sectionNode{
			entry:   e,
			pageNum: e.PageNum,
			level:   level,
			title:   title,
			text:    texts[e.PageNum],
		}
		for len(stack) > 1 && stack[len(stack)-1].level >= node.level {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, node)
		stack = append(stack, node)
	}
	return root
}

func postOrderSections(root *sectionNode) []*sectionNode {
	if root == nil {
		return nil
	}
	var out []*sectionNode
	var walk func(*sectionNode)
	walk = func(n *sectionNode) {
		for _, c := range n.children {
			walk(c)
		}
		if n.entry != nil {
			out = append(out, n)
		}
	}
	walk(root)
	return out
}

func syncSectionNote(noteStore *note.Store, workspaceDir, relPath string, node *sectionNode, childNoteIDs map[int]string) (string, error) {
	title := node.title
	query := SectionNoteQuery(relPath, node.pageNum)

	var content string
	if len(node.children) == 0 {
		content = buildLeafSectionNoteContent(relPath, node.entry, node.text)
	} else {
		content = buildParentSectionNoteContent(relPath, node.entry, node.text, node.children, childNoteIDs)
	}
	if strings.TrimSpace(content) == "" {
		content = "# " + title + "\n"
	}

	existing, err := noteStore.GetByQuery(workspaceDir, query)
	if err != nil {
		return "", fmt.Errorf("lookup section note: %w", err)
	}
	if existing != nil {
		if err := noteStore.UpdateContent(existing.ID, title, content, note.StatusDone, existing.Version+1); err != nil {
			return "", err
		}
		return existing.ID, nil
	}

	now := note.Now()
	n := &note.Note{
		ID:        id.NewNoteID(),
		Directory: workspaceDir,
		Title:     title,
		Query:     query,
		Content:   content,
		Status:    note.StatusDone,
		Source:    note.SourceIndex,
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := noteStore.Create(n); err != nil {
		return "", err
	}
	return n.ID, nil
}

func buildLeafSectionNoteContent(relPath string, entry *PageEntry, sectionText string) string {
	if entry == nil {
		return ""
	}
	title := sectionTitle(entry)
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(title)
	b.WriteString("\n\n")
	writeSectionMeta(&b, relPath, entry)
	body := strings.TrimSpace(sectionText)
	if body == "" {
		body = strings.TrimSpace(entry.Summary)
	}
	if body != "" {
		b.WriteString("## 章节内容\n\n")
		b.WriteString(body)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func buildParentSectionNoteContent(relPath string, entry *PageEntry, sectionText string, children []*sectionNode, childNoteIDs map[int]string) string {
	if entry == nil {
		return ""
	}
	title := sectionTitle(entry)
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(title)
	b.WriteString("\n\n")
	writeSectionMeta(&b, relPath, entry)

	if len(children) > 0 {
		b.WriteString("## 子章节\n\n")
		for _, child := range children {
			preview := excerptPlain(child.text, childPreviewRunes)
			if preview == "" {
				preview = excerptPlain(child.title, childPreviewRunes)
			}
			fmt.Fprintf(&b, "### %s\n\n", child.title)
			if preview != "" {
				b.WriteString(preview)
				if utf8.RuneCountInString(strings.TrimSpace(child.text)) > childPreviewRunes {
					b.WriteString(" …")
				}
				b.WriteString("\n\n")
			}
			if noteID := childNoteIDs[child.pageNum]; noteID != "" {
				fmt.Fprintf(&b, "链接内容：[查看完整笔记](%s)\n\n", sectionNoteRelativeLink(noteID))
			}
		}
	}

	body := strings.TrimSpace(sectionText)
	if body != "" {
		b.WriteString("## 本章内容\n\n")
		b.WriteString(body)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

func writeSectionMeta(b *strings.Builder, relPath string, entry *PageEntry) {
	b.WriteString("**文档:** `")
	b.WriteString(filepath.ToSlash(relPath))
	b.WriteString("`")
	if entry.HeadingLevel > 0 {
		fmt.Fprintf(b, " · **级别:** H%d", entry.HeadingLevel)
	}
	b.WriteString("\n\n")
	if len(entry.Labels) > 0 {
		b.WriteString("**知识点:** ")
		b.WriteString(strings.Join(entry.Labels, " · "))
		b.WriteString("\n\n")
	}
}

func sectionTitle(entry *PageEntry) string {
	if entry == nil {
		return "未命名章节"
	}
	if t := strings.TrimSpace(entry.SectionTitle); t != "" {
		return t
	}
	if entry.PageNum > 1 {
		return fmt.Sprintf("第 %d 节", entry.PageNum)
	}
	return "文档概述"
}

// sectionNoteRelativeLink returns a workspace-relative path to the note markdown file.
func sectionNoteRelativeLink(noteID string) string {
	return ".minicode/notes/" + noteID + ".md"
}

func excerptPlain(text string, maxRunes int) string {
	text = strings.TrimSpace(stripMarkdownDecorations(text))
	if text == "" || maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes])
}

func stripMarkdownDecorations(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		}
		if strings.HasPrefix(trimmed, "```") {
			continue
		}
		out = append(out, trimmed)
	}
	return strings.Join(out, " ")
}
