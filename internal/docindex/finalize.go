package docindex

import (
	"context"
	"log/slog"

	"github.com/prasenjeet-symon/minicode/internal/note"
)

// FinalizeOptions controls post-label embedding and note sync.
type FinalizeOptions struct {
	WorkspaceDir string
	NoteStore    *note.Store
	Embedder     Embedder
}

// FinalizeDocument computes embedding vectors and optionally syncs dev-doc notes.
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
			vec, summary, err := ComputeEmbedding(ctx, opts.Embedder, docPath, entry.Labels)
			if err != nil {
				slog.Warn("doc embedding failed", "path", docPath, "err", err)
			} else if err := store.UpdateEmbedding(docPath, entry.PageNum, floatsToBytes(vec), summary); err != nil {
				slog.Warn("doc embedding store failed", "path", docPath, "err", err)
			} else if opts.NoteStore != nil && summary != "" {
				if err := SyncDevDocumentNote(opts.NoteStore, opts.WorkspaceDir, docPath, summary); err != nil {
					slog.Warn("doc note sync failed", "path", docPath, "err", err)
				}
			}
		}
	}
	return nil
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
	for _, entry := range pending {
		if err := FinalizeDocument(ctx, store, opts, entry.DocPath); err != nil {
			slog.Warn("finalize pending doc failed", "path", entry.DocPath, "err", err)
		}
	}
	return nil
}
