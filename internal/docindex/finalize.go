package docindex

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/prasenjeet-symon/minicode/internal/note"
)

// FinalizeOptions controls post-label embedding and note sync.
type FinalizeOptions struct {
	WorkspaceDir string
	NoteStore    *note.Store
	Embedder     Embedder
	SectionText  func(docPath string, pageNum int) (string, error)
}

// FinalizeDocument computes per-section embedding vectors and optionally syncs dev-doc notes.
func FinalizeDocument(ctx context.Context, store *Store, opts FinalizeOptions, docPath string) error {
	if store == nil {
		return nil
	}
	entries, err := store.GetByDoc(docPath)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if len(entry.Labels) == 0 {
			continue
		}
		if opts.Embedder != nil {
			sectionText, _ := loadSectionText(opts, docPath, entry.PageNum)
			vec, summary, err := ComputePageEmbedding(ctx, opts.Embedder, entry, sectionText)
			if err != nil {
				slog.Warn("doc embedding failed", "path", docPath, "page", entry.PageNum, "err", err)
				continue
			}
			if err := store.UpdateEmbedding(docPath, entry.PageNum, floatsToBytes(vec), summary); err != nil {
				slog.Warn("doc embedding store failed", "path", docPath, "page", entry.PageNum, "err", err)
				continue
			}
			entry.Summary = summary
		}
	}

	if opts.NoteStore != nil {
		entries, _ = store.GetByDoc(docPath)
		sectionBodies := make(map[int]string)
		if err := SyncKnowledgePointNotes(opts.NoteStore, opts.WorkspaceDir, docPath, entries, func(pageNum int) string {
			if text, ok := sectionBodies[pageNum]; ok {
				return text
			}
			text, err := loadSectionText(opts, docPath, pageNum)
			if err != nil {
				return ""
			}
			sectionBodies[pageNum] = text
			return text
		}); err != nil {
			slog.Warn("knowledge point note sync failed", "path", docPath, "err", err)
		}
	}
	return nil
}

func relPathForNote(workspaceDir, docPath string) string {
	rel, err := filepath.Rel(workspaceDir, docPath)
	if err != nil {
		return docPath
	}
	return filepath.ToSlash(rel)
}

func loadSectionText(opts FinalizeOptions, docPath string, pageNum int) (string, error) {
	if opts.SectionText != nil {
		return opts.SectionText(docPath, pageNum)
	}
	preview, err := ReadContentPreview(docPath)
	return preview, err
}

// FinalizePendingEmbeddings backfills vectors for labeled pages missing embeddings.
func FinalizePendingEmbeddings(ctx context.Context, store *Store, opts FinalizeOptions) error {
	if store == nil || opts.Embedder == nil {
		return nil
	}
	pending, err := store.ListPendingEmbeddings(opts.WorkspaceDir)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{})
	for _, entry := range pending {
		if _, ok := seen[entry.DocPath]; ok {
			continue
		}
		seen[entry.DocPath] = struct{}{}
		if err := FinalizeDocument(ctx, store, opts, entry.DocPath); err != nil {
			slog.Warn("finalize pending doc failed", "path", entry.DocPath, "err", err)
		}
	}
	return nil
}
