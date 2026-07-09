package docindex

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

const noteQueryPrefix = "doc-index:"

// NoteQueryKey returns the stable query key for an indexed dev document.
func NoteQueryKey(relPath string) string {
	return noteQueryPrefix + filepath.ToSlash(relPath)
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
