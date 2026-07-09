package docindex

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

const noteQueryPrefix = "doc-index:"
const knowledgePointQueryPrefix = "doc-index:kp:"

// NoteQueryKey returns the stable query key for an indexed dev document.
func NoteQueryKey(relPath string) string {
	return noteQueryPrefix + filepath.ToSlash(relPath)
}

// KnowledgePointNoteQuery returns a stable query key for one knowledge point.
func KnowledgePointNoteQuery(relPath string, pageNum int, label string) string {
	safeLabel := strings.NewReplacer("/", "-", "#", "-", " ", "-").Replace(strings.TrimSpace(label))
	return fmt.Sprintf("%s%s#p%d#%s", knowledgePointQueryPrefix, filepath.ToSlash(relPath), pageNum, safeLabel)
}

// BuildKnowledgePointNoteContent renders markdown for a single knowledge point note.
func BuildKnowledgePointNoteContent(relPath string, entry *PageEntry, label, sectionText string) string {
	if entry == nil || label == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(label)
	b.WriteString("\n\n")
	b.WriteString("**文档:** `")
	b.WriteString(filepath.ToSlash(relPath))
	b.WriteString("`\n\n")
	if entry.SectionTitle != "" {
		b.WriteString("**章节:** ")
		b.WriteString(entry.SectionTitle)
		b.WriteString("\n\n")
	} else if entry.PageNum > 1 {
		fmt.Fprintf(&b, "**位置:** 第 %d 页\n\n", entry.PageNum)
	}
	if len(entry.Labels) > 0 {
		b.WriteString("**相关知识点:** ")
		b.WriteString(strings.Join(entry.Labels, " · "))
		b.WriteString("\n\n")
	}
	preview := strings.TrimSpace(sectionText)
	if preview == "" {
		preview = strings.TrimSpace(entry.Summary)
	}
	if preview != "" {
		runes := []rune(preview)
		if len(runes) > 1200 {
			preview = string(runes[:1200]) + "…"
		}
		b.WriteString("## 内容摘要\n\n")
		b.WriteString(preview)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// SyncKnowledgePointNotes creates or updates one note per knowledge point label.
func SyncKnowledgePointNotes(noteStore *note.Store, workspaceDir, docPath string, entries []*PageEntry, sectionTextFor func(pageNum int) string) error {
	if noteStore == nil || len(entries) == 0 {
		return nil
	}
	relPath, err := filepath.Rel(workspaceDir, docPath)
	if err != nil {
		relPath = docPath
	}
	relPath = filepath.ToSlash(relPath)

	for _, entry := range entries {
		if len(entry.Labels) == 0 {
			continue
		}
		body := ""
		if sectionTextFor != nil {
			body = sectionTextFor(entry.PageNum)
		}
		for _, label := range entry.Labels {
			label = strings.TrimSpace(label)
			if label == "" {
				continue
			}
			content := BuildKnowledgePointNoteContent(relPath, entry, label, body)
			if content == "" {
				continue
			}
			if err := syncKnowledgePointNote(noteStore, workspaceDir, relPath, entry, label, content); err != nil {
				return err
			}
		}
	}
	return nil
}

func syncKnowledgePointNote(noteStore *note.Store, workspaceDir, relPath string, entry *PageEntry, label, content string) error {
	query := KnowledgePointNoteQuery(relPath, entry.PageNum, label)
	title := label
	if entry.SectionTitle != "" && !strings.EqualFold(entry.SectionTitle, label) {
		title = label + " · " + entry.SectionTitle
	}
	if utf8.RuneCountInString(title) > 80 {
		runes := []rune(title)
		title = string(runes[:80]) + "…"
	}

	existing, err := noteStore.GetByQuery(workspaceDir, query)
	if err != nil {
		return fmt.Errorf("lookup knowledge point note: %w", err)
	}
	if existing != nil {
		return noteStore.UpdateContent(existing.ID, title, content, note.StatusDone, existing.Version+1)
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
	return noteStore.Create(n)
}

// IsDevDocument reports whether relPath lives under documents/.
func IsDevDocument(relPath string) bool {
	rel := filepath.ToSlash(strings.TrimPrefix(relPath, "./"))
	return rel == "documents" || strings.HasPrefix(rel, "documents/")
}

// SyncDevDocumentNote creates or updates a project note for an indexed dev document.
func SyncDevDocumentNote(noteStore *note.Store, workspaceDir, docPath, summary string) error {
	if noteStore == nil || summary == "" {
		return nil
	}
	relPath, err := filepath.Rel(workspaceDir, docPath)
	if err != nil {
		relPath = docPath
	}
	relPath = filepath.ToSlash(relPath)
	if !IsDevDocument(relPath) {
		return nil
	}

	query := NoteQueryKey(relPath)
	title := strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath))
	existing, err := noteStore.GetByQuery(workspaceDir, query)
	if err != nil {
		return fmt.Errorf("lookup doc note: %w", err)
	}
	if existing != nil {
		return noteStore.UpdateContent(existing.ID, title, summary, note.StatusDone, existing.Version+1)
	}

	now := note.Now()
	n := &note.Note{
		ID:        id.NewNoteID(),
		Directory: workspaceDir,
		Title:     title,
		Query:     query,
		Content:   summary,
		Status:    note.StatusDone,
		Source:    note.SourceIndex,
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return noteStore.Create(n)
}
