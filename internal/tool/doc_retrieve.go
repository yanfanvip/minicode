package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

// DocEmbedder lazily opens the embedding provider for semantic doc search.
type DocEmbedder func() (docindex.Embedder, error)

// DocRetrieveTool performs hybrid doc+note search (vector + FTS5) and returns
// plain content excerpts. No callgraph verification; no paths in output.
type DocRetrieveTool struct {
	Store     *docindex.Store
	Embedder  DocEmbedder
	NoteStore *note.Store
}

func NewDocRetrieveTool(
	store *docindex.Store,
	embedder DocEmbedder,
	noteStore *note.Store,
) DocRetrieveTool {
	return DocRetrieveTool{
		Store:     store,
		Embedder:  embedder,
		NoteStore: noteStore,
	}
}

func (DocRetrieveTool) ID() string { return "doc_retrieve" }

func (DocRetrieveTool) Description() string {
	return `混合检索已索引文档+笔记（向量语义 + FTS5 关键词），返回带路径和标签的内容摘录。参数: query(必填), subdir, top_k(默认5), max_excerpt(默认2000)`
}

func (DocRetrieveTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"required": ["query"],
		"properties": {
			"query": {
				"type": "string",
				"description": "自然语言搜索查询"
			},
			"subdir": {
				"type": "string",
				"description": "可选子目录，例如 documents"
			},
			"top_k": {
				"type": "integer",
				"description": "最大结果数（默认 5）"
			},
			"max_excerpt": {
				"type": "integer",
				"description": "每条命中内容最大字符数（默认 2000）"
			}
		}
	}`)
}

func (t DocRetrieveTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Store == nil {
		return Result{Title: "文档检索", Output: "文档索引不可用——请先在「文档索引」页面构建索引。"}, nil
	}
	if t.Embedder == nil {
		return Result{Title: "文档检索", Output: "嵌入模型不可用——语义搜索需要 embedding 提供商。"}, nil
	}
	embedder, err := t.Embedder()
	if err != nil || embedder == nil {
		return Result{Title: "文档检索", Output: fmt.Sprintf("嵌入模型不可用：%v", err)}, nil
	}

	var params struct {
		Query      string  `json:"query"`
		Subdir     string  `json:"subdir"`
		TopK       flexInt `json:"top_k"`
		MaxExcerpt flexInt `json:"max_excerpt"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse doc_retrieve args: %w", err)
	}
	if params.Query == "" {
		return Result{Title: "文档检索", Output: "query 参数是必需的"}, nil
	}

	topK := int(params.TopK)
	if topK <= 0 {
		topK = 5
	}
	if topK > 10 {
		topK = 10
	}
	maxExcerpt := int(params.MaxExcerpt)
	if maxExcerpt <= 0 {
		maxExcerpt = 2000
	}
	if maxExcerpt > 5000 {
		maxExcerpt = 5000
	}

	prefix := tctx.SessionDir
	if params.Subdir != "" {
		prefix = filepath.Join(tctx.SessionDir, filepath.FromSlash(params.Subdir))
	}

	// --- Embed the query once ---
	// Use a detached timeout for embedding so that upstream context cancellation
	// (LLM timeout, user abort, etc.) does not immediately kill the CPU-intensive
	// embedding inference. We still respect the parent's deadline if tighter.
	var embedCtx context.Context
	var embedCancel context.CancelFunc
	embedTimeout := 120 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining > 0 && remaining < embedTimeout {
			embedTimeout = remaining
		}
	}
	// context.Background() avoids inheriting parent cancellation; we still
	// enforce our own deadline.
	embedCtx, embedCancel = context.WithTimeout(context.Background(), embedTimeout)
	defer embedCancel()
	qVec, err := embedder.Embed(embedCtx, []string{params.Query})
	if err != nil || len(qVec) == 0 {
		return Result{Title: "文档检索", Output: fmt.Sprintf("嵌入查询失败：%v", err)}, nil
	}

	// --- Doc search: vector + FTS, then RRF merge ---
	docVecHits := docVectorSearchWithVector(ctx, t.Store, prefix, qVec[0], topK*2)
	docFTSHits := docFTSSearch(t.Store, prefix, params.Query, topK*2)
	docHits := rrfMergeDocHits(docVecHits, docFTSHits, topK)

	// --- Note search: vector + FTS, then RRF merge ---
	noteVecHits := noteVectorSearch(ctx, t.NoteStore, embedder, NoteWorkspaceDir(tctx), qVec[0], topK)
	noteFTSHits := noteFTSSearch(t.NoteStore, NoteWorkspaceDir(tctx), params.Query, topK)
	noteHits := rrfMergeNoteHits(noteVecHits, noteFTSHits, topK)

	// --- Build output: interleaved doc + note excerpts ---
	if len(docHits) == 0 && len(noteHits) == 0 {
		msg := "未找到匹配内容——请先构建文档索引，或扩大 subdir 范围。"
		if params.Subdir != "" {
			msg = fmt.Sprintf("在 %q 下未找到匹配结果。", params.Subdir)
		}
		return Result{Title: "文档检索", Output: msg}, nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("查询：%s\n\n", params.Query))

	idx := 0
	di, ni := 0, 0
	for di < len(docHits) && ni < len(noteHits) {
		idx++
		if docHits[di].score >= noteHits[ni].score {
			writeDocContent(&sb, idx, docHits[di], maxExcerpt)
			di++
		} else {
			writeNoteContent(&sb, idx, noteHits[ni], maxExcerpt)
			ni++
		}
	}
	for di < len(docHits) {
		idx++
		writeDocContent(&sb, idx, docHits[di], maxExcerpt)
		di++
	}
	for ni < len(noteHits) {
		idx++
		writeNoteContent(&sb, idx, noteHits[ni], maxExcerpt)
		ni++
	}

	return Result{
		Title:  fmt.Sprintf("文档检索（%d 条）", len(docHits)+len(noteHits)),
		Output: LimitToolOutputForTool("doc_retrieve", sb.String()),
	}, nil
}

// --- internal types for ranked results ---

type rankedDocHit struct {
	docindex.SearchResult
	score float64
}

type rankedNoteHit struct {
	id      string
	title   string
	content string
	score   float64
}

// --- doc search helpers ---

func docVectorSearchWithVector(ctx context.Context, store *docindex.Store, prefix string, qvec []float32, limit int) []rankedDocHit {
	hits, err := store.SemanticSearchWithVector(ctx, prefix, qvec, limit)
	if err != nil || len(hits) == 0 {
		return nil
	}
	var out []rankedDocHit
	for _, h := range hits {
		out = append(out, rankedDocHit{SearchResult: h, score: h.Score})
	}
	return out
}

func docFTSSearch(store *docindex.Store, prefix, query string, limit int) []rankedDocHit {
	hits, err := store.FTSSearch(prefix, query, limit)
	if err != nil || len(hits) == 0 {
		return nil
	}
	var out []rankedDocHit
	for _, h := range hits {
		out = append(out, rankedDocHit{SearchResult: h, score: 1.0})
	}
	return out
}

// --- note search helpers ---

func noteVectorSearch(ctx context.Context, ns *note.Store, emb docindex.Embedder, dir string, qVec []float32, limit int) []rankedNoteHit {
	if ns == nil || dir == "" {
		return nil
	}
	notes, err := ns.ListForSemantic(dir)
	if err != nil || len(notes) == 0 {
		return nil
	}
	type scored struct {
		n     *note.Note
		score float64
	}
	var scoredNotes []scored
	for _, n := range notes {
		dvec := docindex.BytesToFloats(n.Embedding)
		if dvec == nil || len(dvec) != len(qVec) {
			continue
		}
		s := dotCosine(qVec, dvec)
		if s < 0 {
			s = 0
		}
		scoredNotes = append(scoredNotes, scored{n: n, score: s})
	}
	sort.Slice(scoredNotes, func(i, j int) bool { return scoredNotes[i].score > scoredNotes[j].score })
	if len(scoredNotes) > limit {
		scoredNotes = scoredNotes[:limit]
	}
	var out []rankedNoteHit
	for _, s := range scoredNotes {
		out = append(out, rankedNoteHit{
			id:      s.n.ID,
			title:   s.n.Title,
			content: s.n.Content,
			score:   s.score,
		})
	}
	return out
}

func noteFTSSearch(ns *note.Store, dir, query string, limit int) []rankedNoteHit {
	if ns == nil || dir == "" || query == "" {
		return nil
	}
	hits, err := ns.SearchContent(dir, query, limit)
	if err != nil || len(hits) == 0 {
		return nil
	}
	var out []rankedNoteHit
	for _, h := range hits {
		out = append(out, rankedNoteHit{
			id:      h.ID,
			title:   h.Title,
			content: h.Content,
			score:   1.0,
		})
	}
	return out
}

// --- RRF merge ---

const rrfK = 60.0 // standard Reciprocal Rank Fusion constant

func rrfMergeDocHits(vecHits, ftsHits []rankedDocHit, topK int) []rankedDocHit {
	ranks := make(map[string]float64)

	for rank, h := range vecHits {
		key := docKey(h)
		ranks[key] += 1.0 / (rrfK + float64(rank+1))
	}
	for rank, h := range ftsHits {
		key := docKey(h)
		ranks[key] += 1.0 / (rrfK + float64(rank+1))
	}

	type kv struct {
		key   string
		score float64
	}
	var sorted []kv
	for k, v := range ranks {
		sorted = append(sorted, kv{k, v})
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].score > sorted[j].score })
	if len(sorted) > topK {
		sorted = sorted[:topK]
	}

	all := make(map[string]rankedDocHit)
	for _, h := range vecHits {
		all[docKey(h)] = h
	}
	for _, h := range ftsHits {
		k := docKey(h)
		if _, ok := all[k]; !ok {
			all[k] = h
		}
	}

	var out []rankedDocHit
	for _, s := range sorted {
		if h, ok := all[s.key]; ok {
			h.score = s.score
			out = append(out, h)
		}
	}
	return out
}

func rrfMergeNoteHits(vecHits, ftsHits []rankedNoteHit, topK int) []rankedNoteHit {
	ranks := make(map[string]float64)

	for rank, h := range vecHits {
		ranks[h.id] += 1.0 / (rrfK + float64(rank+1))
	}
	for rank, h := range ftsHits {
		ranks[h.id] += 1.0 / (rrfK + float64(rank+1))
	}

	type kv struct {
		id    string
		score float64
	}
	var sorted []kv
	for k, v := range ranks {
		sorted = append(sorted, kv{k, v})
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].score > sorted[j].score })
	if len(sorted) > topK {
		sorted = sorted[:topK]
	}

	all := make(map[string]rankedNoteHit)
	for _, h := range vecHits {
		all[h.id] = h
	}
	for _, h := range ftsHits {
		if _, ok := all[h.id]; !ok {
			all[h.id] = h
		}
	}

	var out []rankedNoteHit
	for _, s := range sorted {
		if h, ok := all[s.id]; ok {
			h.score = s.score
			out = append(out, h)
		}
	}
	return out
}

func docKey(h rankedDocHit) string {
	return fmt.Sprintf("%s#%d", h.DocPath, h.PageNum)
}

// --- output helpers ---

func writeDocContent(sb *strings.Builder, idx int, h rankedDocHit, maxChars int) {
	text := strings.TrimSpace(h.Summary)
	if text == "" {
		return
	}
	// Strip markdown headings and metadata lines, keep body
	lines := strings.Split(text, "\n")
	var body []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") ||
			strings.HasPrefix(trimmed, "**路径") || strings.HasPrefix(trimmed, "**章节") ||
			strings.HasPrefix(trimmed, "**知识点") {
			continue
		}
		body = append(body, trimmed)
	}
	content := strings.Join(body, "\n")
	if content == "" {
		content = text
	}
	runes := []rune(content)
	if len(runes) > maxChars {
		content = string(runes[:maxChars]) + "\n...(摘录已截断)"
	}
	// Prepend file path and section title for context.
	header := ""
	relPath := h.DocPath
	if idx := strings.LastIndex(h.DocPath, "/"); idx >= 0 {
		relPath = h.DocPath[idx+1:]
	}
	if h.SectionTitle != "" {
		header = fmt.Sprintf("%d. [%s > %s]\n", idx, relPath, h.SectionTitle)
	} else {
		header = fmt.Sprintf("%d. [%s]\n", idx, relPath)
	}
	if len(h.Labels) > 0 {
		header += fmt.Sprintf("   标签: %s\n", strings.Join(h.Labels, ", "))
	}
	sb.WriteString(header)
	sb.WriteString(content)
	sb.WriteString("\n")
}

func writeNoteContent(sb *strings.Builder, idx int, h rankedNoteHit, maxChars int) {
	content := strings.TrimSpace(h.content)
	if content == "" {
		return
	}
	runes := []rune(content)
	if len(runes) > maxChars {
		content = string(runes[:maxChars]) + "\n...(摘录已截断)"
	}
	title := h.title
	if title == "" {
		title = "(无标题)"
	}
	sb.WriteString(fmt.Sprintf("%d. [笔记] %s\n%s\n", idx, title, content))
}

// dotCosine computes cosine similarity between two vectors.
func dotCosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
