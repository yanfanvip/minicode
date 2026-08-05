package indexer

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"golang.org/x/sync/errgroup"
)

var skipDirs = map[string]struct{}{
	"node_modules": {}, "vendor": {}, ".git": {}, "dist": {}, "build": {},
	"out": {}, "target": {}, "__pycache__": {}, ".venv": {}, "venv": {},
	"env": {}, "coverage": {}, ".next": {}, ".nuxt": {}, ".cache": {}, ".minicode": {},
}

// Indexer scans a workspace directory for whitelisted document files and runs the
// IndexAgent on batches of documents to produce semantic labels per page.
type Indexer struct {
	dir              string
	model            string // optional model override for the IndexAgent
	excludes         []string
	docStore         *docindex.Store
	loopRunner       *agent.LoopRunner
	finalizeOpts     docindex.FinalizeOptions
	maxConcurrent    int  // number of parallel indexing sessions (Solution 2)
	maxKeywordsBatch int  // max keyword count per LLM batch (Solution 1)
	autoOnly         bool // skip LLM batches; index only what rules can label
	progress         *ProgressTracker
}

// ProgressTracker tracks indexing progress and publishes events via the bus.
type ProgressTracker struct {
	Total     atomic.Int32
	Completed atomic.Int32
	Failed    atomic.Int32
	Current   atomic.Value // stores string
}

// New creates a new Indexer. Pass an empty model to use the runner's default.
func New(dir string, docStore *docindex.Store, lr *agent.LoopRunner) *Indexer {
	return &Indexer{
		dir:              dir,
		docStore:         docStore,
		loopRunner:       lr,
		maxConcurrent:    5,    // default: 5 parallel workers
		maxKeywordsBatch: 3000, // default: ~3000 keywords per batch
		progress:         &ProgressTracker{},
	}
}

// WithModel sets the model override for sessions created by the indexer.
func (idx *Indexer) WithModel(model string) *Indexer {
	idx.model = model
	return idx
}

// WithExcludes sets additional patterns to skip during the directory walk.
// Patterns are matched against directory names and file basenames using filepath.Match.
func (idx *Indexer) WithExcludes(patterns []string) *Indexer {
	idx.excludes = patterns
	return idx
}

// WithMaxConcurrent sets the number of parallel indexing sessions.
func (idx *Indexer) WithMaxConcurrent(n int) *Indexer {
	if n > 0 {
		idx.maxConcurrent = n
	}
	return idx
}

// WithMaxKeywordsBatch sets the maximum number of keywords per LLM batch.
func (idx *Indexer) WithMaxKeywordsBatch(n int) *Indexer {
	if n > 0 {
		idx.maxKeywordsBatch = n
	}
	return idx
}

// WithAutoOnly restricts the run to documents that can be labeled from their own
// heading structure, skipping every document that would need an LLM session.
// This is what the automatic background build uses: it must never spend tokens
// the user did not ask for.
func (idx *Indexer) WithAutoOnly(v bool) *Indexer {
	idx.autoOnly = v
	return idx
}

// WithFinalize sets post-index embedding and dev-doc note sync options.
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

// docItem holds a file path and its extracted page corpora, ready for batching.
type docItem struct {
	path         string
	hash         string // source content hash recorded with every page row
	pages        []PageText
	corpora      []PageCorpus
	keywordCount int // total keywords across all pages
}

// stalDoc is a document that needs indexing, paired with the hash of the bytes
// that decision was made from.
type stalDoc struct {
	path string
	hash string
}

// pruneDeletedDocs drops index rows and section notes for documents that are no
// longer on disk. present is the set of files just discovered by the walk.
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
			// Still on disk but excluded from this run (a new exclude pattern,
			// say). Leaving it indexed is better than silently discarding work.
			continue
		}
		if err := idx.docStore.DeleteByDoc(docPath); err != nil {
			slog.Warn("prune deleted doc failed", "path", docPath, "err", err)
			continue
		}
		if idx.finalizeOpts.NoteStore != nil {
			workspaceDir := idx.finalizeOpts.WorkspaceDir
			if workspaceDir == "" {
				workspaceDir = idx.dir
			}
			if err := docindex.DeleteSectionNotes(idx.finalizeOpts.NoteStore, workspaceDir, docPath); err != nil {
				slog.Warn("prune section notes for deleted doc failed", "path", docPath, "err", err)
			}
		}
		pruned++
	}
	if pruned > 0 {
		slog.Info("pruned deleted documents from index", "dir", idx.dir, "count", pruned)
	}
}

// Run scans dir recursively for whitelisted document files and indexes each one.
// It groups small text files into batches (Solution 1), runs batches in parallel
// (Solution 2), and publishes progress events (Solution 5).
func (idx *Indexer) Run(ctx context.Context) error {
	// Phase 1: Walk, filter, dedup, and extract text.
	var allFiles []string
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
		}
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("walk files: %w", walkErr)
	}

	// Documents deleted since the last run must not survive in the index: the
	// tree and the semantic search would keep offering paths that no longer
	// exist. This runs before the empty-walk check, because "every document was
	// deleted" is exactly the case that most needs pruning.
	idx.pruneDeletedDocs(allFiles)

	if len(allFiles) == 0 {
		slog.Info("no indexable document files found", "dir", idx.dir)
		return nil
	}

	slog.Info("found indexable document files", "count", len(allFiles))

	// Filter out documents whose bytes are unchanged since they were indexed.
	var toIndex []stalDoc
	for _, filePath := range allFiles {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hash, err := FileContentHash(filePath)
		if err != nil {
			slog.Warn("could not hash document, skipping", "path", filePath, "err", err)
			continue
		}
		indexedHash, indexed, err := idx.docStore.DocContentHash(filePath)
		if err != nil {
			slog.Warn("could not check index status, skipping", "path", filePath, "err", err)
			continue
		}
		if indexed {
			if indexedHash == hash {
				slog.Debug("skipping unchanged document", "path", filePath)
				continue
			}
			// Rows are keyed by (doc_path, page_num); an edit that removes
			// sections would otherwise leave the trailing ones behind.
			reason := "content changed"
			if indexedHash == "" {
				reason = "no recorded hash (indexed before hashing existed)"
			}
			slog.Info("re-indexing document", "path", filePath, "reason", reason)
			if err := idx.docStore.DeleteByDoc(filePath); err != nil {
				slog.Warn("delete stale doc index failed", "path", filePath, "err", err)
				continue
			}
		}
		toIndex = append(toIndex, stalDoc{path: filePath, hash: hash})
	}

	if len(toIndex) == 0 {
		slog.Info("all documents already indexed and unchanged", "dir", idx.dir)
		return nil
	}

	// Extract text and build corpora for all files to index.
	var items []docItem
	for _, doc := range toIndex {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		pages, err := ExtractTextFile(doc.path)
		if err != nil {
			slog.Warn("failed to extract text, skipping", "path", doc.path, "err", err)
			continue
		}
		if len(pages) == 0 {
			slog.Info("no pages found, skipping", "path", doc.path)
			continue
		}
		for _, p := range pages {
			if err := idx.docStore.EnsureSectionMeta(doc.path, p.PageNum, p.SectionTitle, p.HeadingLevel, doc.hash); err != nil {
				slog.Warn("ensure section meta failed", "path", doc.path, "page", p.PageNum, "err", err)
			}
		}
		corpora := BuildCorpora(pages)
		kwCount := 0
		for _, c := range corpora {
			kwCount += len(c.Keywords)
		}
		items = append(items, docItem{
			path:         doc.path,
			hash:         doc.hash,
			pages:        pages,
			corpora:      corpora,
			keywordCount: kwCount,
		})
	}

	if len(items) == 0 {
		return nil
	}

	idx.progress.Total.Store(int32(len(items)))

	var llmItems []docItem
	for _, item := range items {
		ext := strings.ToLower(filepath.Ext(item.path))
		if CanAutoIndexBySection(ext, item.pages) {
			if err := idx.processAutoIndex(ctx, item); err != nil {
				slog.Warn("auto section indexing failed, falling back to LLM", "path", item.path, "err", err)
				llmItems = append(llmItems, item)
			}
			continue
		}
		llmItems = append(llmItems, item)
	}

	if len(llmItems) == 0 {
		idx.publishProgress(ctx, "done")
		slog.Info("indexing complete", "dir", idx.dir, "total", len(items))
		return nil
	}

	if idx.autoOnly {
		// Say what was left out. A silent skip reads as "everything is indexed".
		skipped := make([]string, 0, len(llmItems))
		for _, item := range llmItems {
			skipped = append(skipped, filepath.Base(item.path))
			// Drop the section skeletons written above: without labels they are
			// dead rows that would count as "indexed" on the next run.
			if err := idx.docStore.DeleteByDoc(item.path); err != nil {
				slog.Warn("discard unlabeled doc rows failed", "path", item.path, "err", err)
			}
		}
		if err := docindex.FinalizePendingEmbeddings(ctx, idx.docStore, idx.finalizeOpts); err != nil {
			slog.Warn("finalize pending doc embeddings failed", "dir", idx.dir, "err", err)
		}
		idx.publishProgress(ctx, "done")
		slog.Info("auto indexing complete; documents needing an LLM pass were skipped",
			"dir", idx.dir, "autoIndexed", len(items)-len(llmItems), "skipped", len(skipped), "files", skipped)
		return nil
	}

	// Phase 2: Assemble batches and run in parallel for remaining documents.
	idx.publishProgress(ctx, "indexing")

	batches := idx.assembleBatches(llmItems)
	slog.Info("assembled batches", "totalFiles", len(llmItems), "batches", len(batches), "autoIndexed", len(items)-len(llmItems))

	g, gCtx := errgroup.WithContext(ctx)
	g.SetLimit(idx.maxConcurrent)

	for _, batch := range batches {
		batch := batch // capture
		g.Go(func() error {
			return idx.processBatch(gCtx, batch)
		})
	}

	if err := g.Wait(); err != nil {
		return fmt.Errorf("parallel indexing: %w", err)
	}

	if err := docindex.FinalizePendingEmbeddings(ctx, idx.docStore, idx.finalizeOpts); err != nil {
		slog.Warn("finalize pending doc embeddings failed", "dir", idx.dir, "err", err)
	}

	idx.publishProgress(ctx, "done")
	slog.Info("indexing complete", "dir", idx.dir, "total", len(items), "llmFiles", len(llmItems))
	return nil
}

func (idx *Indexer) processAutoIndex(ctx context.Context, item docItem) error {
	if idx.docStore == nil {
		return fmt.Errorf("doc store unavailable")
	}
	baseName := filepath.Base(item.path)
	now := time.Now().UnixMilli()
	pageTexts := make(map[int]string, len(item.pages))

	for _, page := range item.pages {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		corpus := corpusForPage(item.corpora, page.PageNum)
		labels := AutoSectionLabels(page, corpus, baseName)
		if len(labels) == 0 {
			slog.Warn("no labels for section, skipping labels", "path", item.path, "page", page.PageNum)
			labels = []string{page.SectionTitle}
			if labels[0] == "" {
				labels = []string{baseName}
			}
		}
		pageTexts[page.PageNum] = page.Text
		if err := idx.docStore.Upsert(&docindex.PageEntry{
			DocPath:      item.path,
			PageNum:      page.PageNum,
			SectionTitle: page.SectionTitle,
			HeadingLevel: page.HeadingLevel,
			Keywords:     corpus.Keywords,
			Labels:       labels,
			ContentHash:  item.hash,
			IndexedAt:    now,
		}); err != nil {
			return fmt.Errorf("upsert auto labels page %d: %w", page.PageNum, err)
		}
	}

	slog.Info("auto-indexed markdown by section", "path", item.path, "sections", len(item.pages))

	finalizeOpts := idx.finalizeOpts
	if finalizeOpts.SectionText == nil {
		finalizeOpts.SectionText = func(docPath string, pageNum int) (string, error) {
			if docPath != item.path {
				return "", fmt.Errorf("unexpected doc path")
			}
			if text, ok := pageTexts[pageNum]; ok {
				return text, nil
			}
			return "", fmt.Errorf("page %d not found", pageNum)
		}
	}

	if err := docindex.FinalizeDocument(ctx, idx.docStore, finalizeOpts, item.path); err != nil {
		return err
	}

	idx.progress.Completed.Add(1)
	idx.publishProgress(ctx, "indexing")
	return nil
}

// batch represents a group of documents to be sent to a single LLM session.
type batch struct {
	items []docItem
}

// assembleBatches groups documents into keyword-count-bounded batches to minimize
// LLM sessions while staying within context limits.
func (idx *Indexer) assembleBatches(items []docItem) []*batch {
	var batches []*batch

	var currentBatch []docItem
	var currentKW int
	for _, item := range items {
		if len(currentBatch) > 0 && currentKW+item.keywordCount > idx.maxKeywordsBatch {
			batches = append(batches, &batch{items: currentBatch})
			currentBatch = nil
			currentKW = 0
		}
		currentBatch = append(currentBatch, item)
		currentKW += item.keywordCount
	}
	if len(currentBatch) > 0 {
		batches = append(batches, &batch{items: currentBatch})
	}

	return batches
}

func (item docItem) pageLabel(pageNum int) string {
	for _, p := range item.pages {
		if p.PageNum == pageNum {
			if p.SectionTitle != "" {
				return fmt.Sprintf("%d (%s)", pageNum, p.SectionTitle)
			}
			break
		}
	}
	return fmt.Sprintf("%d", pageNum)
}

// processBatch handles a single batch. It builds the prompt, creates a session,
// and runs the IndexAgent loop.
func (idx *Indexer) processBatch(ctx context.Context, b *batch) error {
	var userText string
	var title string

	if len(b.items) == 1 {
		item := b.items[0]
		var sb strings.Builder
		for _, c := range item.corpora {
			kw := c.Keywords
			if len(kw) == 0 {
				kw = []string{"(empty)"}
			}
			fmt.Fprintf(&sb, "%s: %s\n", item.pageLabel(c.PageNum), strings.Join(kw, ","))
		}
		userText = fmt.Sprintf("请为以下文档建立索引：%s\n\n页面（page_num/章节: keywords）：\n%s",
			item.path, sb.String())
		title = fmt.Sprintf("索引：%s", filepath.Base(item.path))
	} else {
		var sb strings.Builder
		sb.WriteString("请为以下文档建立索引。每个文档分别调用一次 submit_doc_index。\n\n")
		for _, item := range b.items {
			sb.WriteString(fmt.Sprintf("文档：%s\n", item.path))
			for _, c := range item.corpora {
				kw := c.Keywords
				if len(kw) == 0 {
					kw = []string{"(empty)"}
				}
				fmt.Fprintf(&sb, "%s: %s\n", item.pageLabel(c.PageNum), strings.Join(kw, ","))
			}
			sb.WriteString("\n")
		}
		userText = sb.String()
		title = fmt.Sprintf("批量索引：%d 个文件", len(b.items))
	}

	slog.Info("processing batch", "title", title, "files", len(b.items))

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   idx.dir,
		Directory:   idx.dir,
		Title:       title,
		Model:       idx.model,
		SessionType: "index",
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	store := idx.loopRunner.StoreForDir(idx.dir)
	if store == nil {
		return fmt.Errorf("session store unavailable for %s", idx.dir)
	}
	if err := store.Create(sess); err != nil {
		return fmt.Errorf("create session: %w", err)
	}

	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sess.ID,
		Role:      session.RoleUser,
		Agent:     "index",
		CreatedAt: session.Now(),
	}
	if err := store.CreateMessage(userMsg); err != nil {
		return fmt.Errorf("create user message: %w", err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: userText})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sess.ID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := store.CreatePart(userPart); err != nil {
		return fmt.Errorf("create user part: %w", err)
	}

	ctx = idx.loopRunner.WithWorkspace(ctx, idx.dir)
	if err := idx.loopRunner.RunLoop(ctx, sess.ID, "index", 0, 0, ""); err != nil {
		slog.Warn("index agent loop failed", "title", title, "err", err)
		for range b.items {
			idx.progress.Failed.Add(1)
		}
	} else {
		completed := idx.progress.Completed.Add(int32(len(b.items)))
		slog.Info("batch completed", "title", title, "files", len(b.items),
			"totalCompleted", completed)
		for _, item := range b.items {
			if err := docindex.FinalizeDocument(ctx, idx.docStore, idx.finalizeOpts, item.path); err != nil {
				slog.Warn("finalize indexed doc failed", "path", item.path, "err", err)
			}
		}
	}

	idx.publishProgress(ctx, "indexing")
	return nil
}

// publishProgress emits a progress event on the bus if available.
func (idx *Indexer) publishProgress(ctx context.Context, phase string) {
	if idx.loopRunner.Bus == nil {
		return
	}
	idx.loopRunner.Bus.Publish("docindex.progress", map[string]any{
		"directory": idx.dir,
		"phase":     phase,
		"total":     idx.progress.Total.Load(),
		"completed": idx.progress.Completed.Load(),
		"failed":    idx.progress.Failed.Load(),
	})
}

// IndexDocument extracts text from a document file, builds keyword corpora,
// then runs the IndexAgent in batches to produce labels.
func (idx *Indexer) IndexDocument(ctx context.Context, filePath string) error {
	slog.Info("indexing document", "path", filePath)

	pages, err := ExtractTextFile(filePath)
	if err != nil {
		return fmt.Errorf("extract pages: %w", err)
	}
	if len(pages) == 0 {
		slog.Info("no pages found", "path", filePath)
		return nil
	}
	hash, err := FileContentHash(filePath)
	if err != nil {
		return fmt.Errorf("hash document: %w", err)
	}
	for _, p := range pages {
		if err := idx.docStore.EnsureSectionMeta(filePath, p.PageNum, p.SectionTitle, p.HeadingLevel, hash); err != nil {
			slog.Warn("ensure section meta failed", "path", filePath, "page", p.PageNum, "err", err)
		}
	}

	corpora := BuildCorpora(pages)
	kwCount := 0
	for _, c := range corpora {
		kwCount += len(c.Keywords)
	}

	item := docItem{
		path:         filePath,
		hash:         hash,
		pages:        pages,
		corpora:      corpora,
		keywordCount: kwCount,
	}

	batches := idx.assembleBatches([]docItem{item})
	for _, b := range batches {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := idx.processBatch(ctx, b); err != nil {
			slog.Warn("batch failed", "doc", filePath, "err", err)
		}
	}

	slog.Info("document indexed", "path", filePath)
	return nil
}
