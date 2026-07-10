package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

// DocEmbedder lazily opens the embedding provider for semantic doc search.
type DocEmbedder func() (docindex.Embedder, error)

// DocSearchTool performs vector search over indexed project documents.
// Prefer doc_retrieve for Chat/Build/Plan — it inlines excerpts and verifies symbols.
type DocSearchTool struct {
	Store     *docindex.Store
	Embedder  DocEmbedder
	NoteStore *note.Store
}

func NewDocSearchTool(store *docindex.Store, embedder DocEmbedder, noteStore *note.Store) DocSearchTool {
	return DocSearchTool{Store: store, Embedder: embedder, NoteStore: noteStore}
}

func (DocSearchTool) ID() string { return "doc_search" }

func (DocSearchTool) Description() string {
	return `语义搜索已索引文档（仅返回路径与短摘要）。推荐改用 doc_retrieve 内联摘录。参数: query(必填), subdir, top_k(默认5)`
}

func (DocSearchTool) Parameters() json.RawMessage {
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
				"description": "可选的相对子目录，例如 documents"
			},
			"top_k": {
				"type": "integer",
				"description": "返回的最大结果数（默认 5）"
			}
		}
	}`)
}

func (t DocSearchTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Store == nil {
		return Result{Title: "文档搜索", Output: "文档索引不可用——请先在「文档索引」页面构建索引。"}, nil
	}
	if t.Embedder == nil {
		return Result{Title: "文档搜索", Output: "嵌入模型不可用——语义搜索需要 embedding 提供商（默认使用本地模型）。"}, nil
	}
	embedder, err := t.Embedder()
	if err != nil || embedder == nil {
		return Result{Title: "文档搜索", Output: fmt.Sprintf("嵌入模型不可用：%v", err)}, nil
	}

	var params struct {
		Query  string `json:"query"`
		Subdir string `json:"subdir"`
		TopK   int    `json:"top_k"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse doc_search args: %w", err)
	}
	if params.Query == "" {
		return Result{Title: "文档搜索", Output: "query 参数是必需的"}, nil
	}
	topK := params.TopK
	if topK <= 0 {
		topK = 5
	}
	if topK > 20 {
		topK = 20
	}

	prefix := tctx.SessionDir
	title := "文档搜索"
	if params.Subdir != "" {
		prefix = filepath.Join(tctx.SessionDir, filepath.FromSlash(params.Subdir))
		title = fmt.Sprintf("文档搜索 / %s", params.Subdir)
	}

	hits, err := t.Store.SemanticSearch(ctx, embedder, prefix, params.Query, topK)
	if err != nil {
		return Result{Title: title, Output: fmt.Sprintf("搜索失败：%v", err)}, nil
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
			if ex := excerptForHit(t.NoteStore, hit, notePath, 400); ex != "" {
				preview := ex
				if len([]rune(preview)) > 200 {
					preview = string([]rune(preview)[:200]) + "..."
				}
				sb.WriteString("   摘录: ")
				sb.WriteString(strings.ReplaceAll(preview, "\n", " "))
				sb.WriteByte('\n')
			}
		} else if hit.Summary != "" {
			lines := strings.Split(strings.TrimSpace(hit.Summary), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				if len(line) > 100 {
					line = line[:100] + "..."
				}
				sb.WriteString("   ")
				sb.WriteString(line)
				sb.WriteByte('\n')
				break
			}
		}
		sb.WriteByte('\n')
	}
	sb.WriteString("优先使用 doc_retrieve；或 read 笔记后 read 源码验证（冲突以源码为准）。")

	return Result{
		Title:  fmt.Sprintf("%s（%d 条结果）", title, len(hits)),
		Output: LimitToolOutputForTool("doc_search", sb.String()),
	}, nil
}
