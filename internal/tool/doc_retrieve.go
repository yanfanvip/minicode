package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
)

// DocEmbedder lazily opens the embedding provider for semantic doc search.
type DocEmbedder func() (docindex.Embedder, error)

// DocRetrieveTool performs semantic doc search and returns inline excerpts
// with optional callgraph symbol verification.
type DocRetrieveTool struct {
	Store         *docindex.Store
	Embedder      DocEmbedder
	NoteStore     *note.Store
	Semantic   semantic.API
}

func NewDocRetrieveTool(
	store *docindex.Store,
	embedder DocEmbedder,
	noteStore *note.Store,
	sem semantic.API,
) DocRetrieveTool {
	return DocRetrieveTool{
		Store:      store,
		Embedder:   embedder,
		NoteStore:  noteStore,
		Semantic:   sem,
	}
}

func (DocRetrieveTool) ID() string { return "doc_retrieve" }

func (DocRetrieveTool) Description() string {
	return `语义检索已索引文档并内联笔记/摘要摘录；自动 callgraph 校验符号。无需再 read 笔记。参数: query(必填), subdir, top_k(默认3), verify_code(默认true), max_excerpt(默认1200)`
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
				"description": "最大结果数（默认 3）"
			},
			"verify_code": {
				"type": "boolean",
				"description": "是否用 callgraph 校验文档中的符号（默认 true）"
			},
			"max_excerpt": {
				"type": "integer",
				"description": "每条命中内联摘录最大字符数（默认 1200）"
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
		Query       string `json:"query"`
		Subdir      string `json:"subdir"`
		TopK        int    `json:"top_k"`
		VerifyCode  *bool  `json:"verify_code"`
		MaxExcerpt  int    `json:"max_excerpt"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse doc_retrieve args: %w", err)
	}
	if params.Query == "" {
		return Result{Title: "文档检索", Output: "query 参数是必需的"}, nil
	}

	topK := params.TopK
	if topK <= 0 {
		topK = 3
	}
	if topK > 10 {
		topK = 10
	}
	verifyCode := true
	if params.VerifyCode != nil {
		verifyCode = *params.VerifyCode
	}
	maxExcerpt := params.MaxExcerpt
	if maxExcerpt <= 0 {
		maxExcerpt = defaultExcerptChars
	}
	if maxExcerpt > 3000 {
		maxExcerpt = 3000
	}

	prefix := tctx.SessionDir
	title := "文档检索"
	if params.Subdir != "" {
		prefix = filepath.Join(tctx.SessionDir, filepath.FromSlash(params.Subdir))
		title = fmt.Sprintf("文档检索 / %s", params.Subdir)
	}

	hits, err := t.Store.SemanticSearch(ctx, embedder, prefix, params.Query, topK)
	if err != nil {
		return Result{Title: title, Output: fmt.Sprintf("检索失败：%v", err)}, nil
	}
	if len(hits) == 0 {
		msg := "未找到匹配的已索引文档——请先构建文档索引，或扩大 subdir 范围。"
		if params.Subdir != "" {
			msg = fmt.Sprintf("在 %q 下未找到匹配结果。", params.Subdir)
		}
		return Result{Title: title, Output: msg}, nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("查询：%s\n\n", params.Query))
	for i, hit := range hits {
		rel := hit.DocPath
		if relPath, err := filepath.Rel(tctx.SessionDir, hit.DocPath); err == nil {
			rel = filepath.ToSlash(relPath)
		}
		sb.WriteString(fmt.Sprintf("%d. %s", i+1, rel))
		if hit.SectionTitle != "" {
			sb.WriteString(fmt.Sprintf(" § %s", hit.SectionTitle))
		} else if hit.PageNum > 1 {
			sb.WriteString(fmt.Sprintf(" (p%d)", hit.PageNum))
		}
		sb.WriteString(fmt.Sprintf("  (score=%.3f)\n", hit.Score))
		if len(hit.Labels) > 0 {
			sb.WriteString("   标签: ")
			sb.WriteString(strings.Join(hit.Labels, ", "))
			sb.WriteByte('\n')
		}
		notePath := notePathForDocHit(t.NoteStore, NoteWorkspaceDir(tctx), rel, hit.PageNum)
		if notePath != "" {
			sb.WriteString("   笔记: ")
			sb.WriteString(notePath)
			sb.WriteByte('\n')
		}
		if ex := excerptForHit(t.NoteStore, hit, notePath, maxExcerpt); ex != "" {
			sb.WriteString("   --- 摘录 ---\n")
			for _, line := range strings.Split(ex, "\n") {
				sb.WriteString("   ")
				sb.WriteString(line)
				sb.WriteByte('\n')
			}
		}
		if verifyCode {
			if v := verifyHitWithSemantic(t.Semantic, tctx.SessionDir, hit); v != "" {
				sb.WriteString(v)
				sb.WriteByte('\n')
			}
		}
		sb.WriteByte('\n')
	}
	sb.WriteString("摘录已内联；实现细节或 ⚠ 符号请 read 源码验证（冲突以源码为准）。")
	appendMatchingInsightNotes(&sb, t.NoteStore, NoteWorkspaceDir(tctx), params.Query, 2)

	return Result{
		Title:  fmt.Sprintf("%s（%d 条）", title, len(hits)),
		Output: LimitToolOutputForTool("doc_retrieve", sb.String()),
	}, nil
}
