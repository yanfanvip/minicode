package indexer

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
)

var skipDirs = map[string]struct{}{
	"node_modules": {}, "vendor": {}, ".git": {}, "dist": {}, "build": {},
	"out": {}, "target": {}, "__pycache__": {}, ".venv": {}, "venv": {},
	"env": {}, "coverage": {}, ".next": {}, ".nuxt": {}, ".cache": {}, ".minicode": {},
}

// Indexer scans a workspace directory for whitelisted document files and builds
// a local RAG index with keyword extraction, auto-labeling, and vector embeddings.
// No LLM is required — all processing is rule-based.
type Indexer struct {
	dir           string
	excludes      []string
	docStore      *docindex.Store
	finalizeOpts  docindex.FinalizeOptions
	progress      *ProgressTracker
}

// ProgressTracker tracks indexing progress and publishes events via the bus.
type ProgressTracker struct {
	Total     atomic.Int32
	Completed atomic.Int32
	Failed    atomic.Int32
	Current   atomic.Value // stores string
}

// New creates a new Indexer.
func New(dir string, docStore *docindex.Store) *Indexer {
	return &Indexer{
		dir:      dir,
		docStore: docStore,
		progress: &ProgressTracker{},
	}
}

// WithExcludes sets additional patterns to skip during the directory walk.
func (idx *Indexer) WithExcludes(patterns []string) *Indexer {
	idx.excludes = patterns
	return idx
}

// WithFinalize sets post-index embedding options.
func (idx *Indexer) WithFinalize(opts docindex.FinalizeOptions) *Indexer {
	idx.finalizeOpts = opts
	return idx
}

// Progress returns the progress tracker for external monitoring.
func (idx *Indexer) Progress() *ProgressTracker {
	return idx.progress
}

// isExcluded reports whether a file or directory name matches any user-configured exclude pattern.
func (idx *Indexer) isExcluded(name string) bool {
	for _, pattern := range idx.excludes {
		if pattern == name {
			return true
		}
		if matched, _ := filepath.Match(pattern, name); matched {
			return true
		}
	}
	return false
}

// docItem holds a file path and its extracted page corpora, ready for indexing.
type docItem struct {
	path    string
	hash    string
	pages   []PageText
	corpora []PageCorpus
}

// stalDoc is a document that needs indexing, paired with the hash of the bytes
// that decision was made from and the file stat state observed while making it.
type stalDoc struct {
	path  string
	hash  string
	mtime int64 // unix millis
	size  int64
}

// pruneDeletedDocs drops index rows for documents that are no longer on disk.
func (idx *Indexer) pruneDeletedDocs(present []string) {
	indexed, err := idx.docStore.ListIndexedDocPaths(idx.dir)
	if err != nil {
		slog.Warn("could not list indexed docs for pruning", "dir", idx.dir, "err", err)
		return
	}
	if len(indexed) == 0 {
		return
	}
	alive := make(map[string]struct{}, len(present))
	for _, p := range present {
		alive[p] = struct{}{}
	}
	pruned := 0
	for _, docPath := range indexed {
		if _, ok := alive[docPath]; ok {
			continue
		}
		if _, err := os.Stat(docPath); err == nil {
			continue
		}
		if err := idx.docStore.DeleteByDoc(docPath); err != nil {
			slog.Warn("prune deleted doc failed", "path", docPath, "err", err)
			continue
		}
		pruned++
	}
	if pruned > 0 {
		slog.Debug("pruned deleted documents from index", "dir", idx.dir, "count", pruned)
	}
}

// Run scans dir recursively for whitelisted document files and indexes each one.
// All processing is local: keyword extraction, auto-labeling, and vector embedding.
func (idx *Indexer) Run(ctx context.Context) error {
	// Phase 1: Walk, filter, dedup, and extract text.
	var allFiles []string
	statByPath := make(map[string]fs.FileInfo)
	walkErr := filepath.WalkDir(idx.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries, keep walking
		}
		if d.IsDir() {
			if path != idx.dir {
				if _, skip := skipDirs[d.Name()]; skip {
					return filepath.SkipDir
				}
				if idx.isExcluded(d.Name()) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if idx.isExcluded(filepath.Base(path)) {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if IsDocFile(ext) {
			allFiles = append(allFiles, path)
			// d.Info() reuses the stat data the directory read already produced
			// on most platforms, so this doesn't cost an extra syscall per file.
			if info, err := d.Info(); err == nil {
				statByPath[path] = info
			}
		}
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("walk files: %w", walkErr)
	}

	idx.pruneDeletedDocs(allFiles)

	if len(allFiles) == 0 {
		slog.Debug("no indexable document files found", "dir", idx.dir)
		return nil
	}

	slog.Debug("found indexable document files", "count", len(allFiles))

	// Filter out documents whose bytes are unchanged since they were indexed.
	var toIndex []stalDoc
	for _, filePath := range allFiles {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		var mtime, size int64
		if info, ok := statByPath[filePath]; ok {
			mtime = info.ModTime().UnixMilli()
			size = info.Size()
		}

		indexedHash, indexedMtime, indexedSize, indexed, err := idx.docStore.DocFileState(filePath)
		if err != nil {
			slog.Warn("could not check index status, skipping", "path", filePath, "err", err)
			continue
		}

		// A file whose mtime and size both match what was recorded at the last
		// successful index is assumed unchanged, skipping the full content
		// read+hash below. Either value differing (including a file the
		// indexer has never stat'd, mtime=0) falls through to the real hash
		// comparison, which stays the source of truth for actual staleness.
		if indexed && mtime != 0 && size != 0 && mtime == indexedMtime && size == indexedSize {
			slog.Debug("skipping unchanged document (mtime/size match)", "path", filePath)
			continue
		}

		hash, err := FileContentHash(filePath)
		if err != nil {
			slog.Warn("could not hash document, skipping", "path", filePath, "err", err)
			continue
		}
		if indexed {
			if indexedHash == hash {
				slog.Debug("skipping unchanged document", "path", filePath)
				continue
			}
			reason := "content changed"
			if indexedHash == "" {
				reason = "no recorded hash (indexed before hashing existed)"
			}
			slog.Debug("re-indexing document", "path", filePath, "reason", reason)
			if err := idx.docStore.DeleteByDoc(filePath); err != nil {
				slog.Warn("delete stale doc index failed", "path", filePath, "err", err)
				continue
			}
		}
		toIndex = append(toIndex, stalDoc{path: filePath, hash: hash, mtime: mtime, size: size})
	}

	if len(toIndex) == 0 {
		slog.Debug("all documents already indexed and unchanged", "dir", idx.dir)
		return nil
	}

	// Phase 2: Extract text, auto-label, and index each document.
	idx.progress.Total.Store(int32(len(toIndex)))

	for _, doc := range toIndex {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := idx.processDocument(ctx, doc); err != nil {
			slog.Warn("indexing document failed", "path", doc.path, "err", err)
			idx.progress.Failed.Add(1)
		}
	}

	// Phase 3: Finalize embeddings for all newly indexed pages.
	if err := docindex.FinalizePendingEmbeddings(ctx, idx.docStore, idx.finalizeOpts); err != nil {
		slog.Warn("finalize pending doc embeddings failed", "dir", idx.dir, "err", err)
	}

	idx.publishProgress(ctx, "done")
	slog.Debug("indexing complete", "dir", idx.dir, "total", len(toIndex))
	return nil
}

// processDocument handles a single document: extract → auto-label → upsert → finalize.
func (idx *Indexer) processDocument(ctx context.Context, doc stalDoc) error {
	pages, err := ExtractTextFile(doc.path)
	if err != nil {
		return fmt.Errorf("extract text: %w", err)
	}
	if len(pages) == 0 {
		slog.Debug("no pages found, skipping", "path", doc.path)
		return nil
	}

	// Ensure section metadata and build corpora.
	for _, p := range pages {
		if err := idx.docStore.EnsureSectionMeta(doc.path, p.PageNum, p.SectionTitle, p.HeadingLevel, doc.hash, doc.mtime, doc.size); err != nil {
			slog.Warn("ensure section meta failed", "path", doc.path, "page", p.PageNum, "err", err)
		}
	}
	corpora := BuildCorpora(pages)

	// Auto-label all sections (no LLM needed).
	baseName := filepath.Base(doc.path)
	now := time.Now().UnixMilli()
	pageTexts := make(map[int]string, len(pages))

	for _, page := range pages {
		corpus := corpusForPage(corpora, page.PageNum)
		labels := AutoSectionLabels(page, corpus, baseName)
		if len(labels) == 0 {
			labels = []string{page.SectionTitle}
			if labels[0] == "" {
				labels = []string{baseName}
			}
		}
		pageTexts[page.PageNum] = page.Text
		if err := idx.docStore.Upsert(&docindex.PageEntry{
			DocPath:      doc.path,
			PageNum:      page.PageNum,
			SectionTitle: page.SectionTitle,
			HeadingLevel: page.HeadingLevel,
			Keywords:     corpus.Keywords,
			Labels:       labels,
			ContentHash:  doc.hash,
			IndexedAt:    now,
		}); err != nil {
			return fmt.Errorf("upsert page %d: %w", page.PageNum, err)
		}
	}

	slog.Debug("auto-indexed document", "path", doc.path, "sections", len(pages))

	// Finalize embeddings for this document.
	finalizeOpts := idx.finalizeOpts
	finalizeOpts.SectionText = func(docPath string, pageNum int) (string, error) {
		if docPath != doc.path {
			return "", fmt.Errorf("unexpected doc path")
		}
		if text, ok := pageTexts[pageNum]; ok {
			return text, nil
		}
		return "", fmt.Errorf("page %d not found", pageNum)
	}

	if err := docindex.FinalizeDocument(ctx, idx.docStore, finalizeOpts, doc.path); err != nil {
		return err
	}

	idx.progress.Completed.Add(1)
	idx.publishProgress(ctx, "indexing")
	return nil
}

// publishProgress emits a progress event on the bus if available.
func (idx *Indexer) publishProgress(ctx context.Context, phase string) {
	// Progress publishing is handled by the caller via events.
	_ = phase
}
