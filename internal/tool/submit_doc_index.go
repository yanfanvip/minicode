package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
)

// SubmitDocIndexTool allows the index agent to store semantic page labels.
type SubmitDocIndexTool struct {
	Store *docindex.Store
}

// NewSubmitDocIndexTool creates a new SubmitDocIndexTool.
func NewSubmitDocIndexTool(store *docindex.Store) SubmitDocIndexTool {
	return SubmitDocIndexTool{Store: store}
}

func (SubmitDocIndexTool) ID() string { return "submit_doc_index" }

func (SubmitDocIndexTool) Description() string {
	return `为已索引的文档提交语义页面标签。

在你分析完所有页面关键词语料库并确定每个页面的 2-5 个简洁语义标签后，调用此工具。
包含所有页面——不要跳过任何页面。

参数：
- doc_path: 正在索引的文档的绝对路径
- pages: 包含每一页的 {page_num, labels} 对象数组`
}

func (SubmitDocIndexTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"required": ["doc_path", "pages"],
		"properties": {
			"doc_path": {
				"type": "string",
				"description": "正在索引的文档的绝对路径"
			},
			"pages": {
				"type": "array",
				"description": "页面标签对象数组，每页一个",
				"items": {
					"type": "object",
					"required": ["page_num", "labels"],
					"properties": {
						"page_num": {
							"type": "integer",
							"description": "从 1 开始的页码"
						},
						"labels": {
							"type": "array",
							"description": "此页面的 2-5 个简洁语义标签",
							"items": {"type": "string"}
						}
					}
				}
			}
		}
	}`)
}

func (t SubmitDocIndexTool) Execute(_ context.Context, args json.RawMessage, _ Context) (Result, error) {
	if t.Store == nil {
		return Result{Title: "文档索引", Output: "文档索引存储不可用。"}, nil
	}
	var params struct {
		DocPath string `json:"doc_path"`
		Pages   []struct {
			PageNum flexInt  `json:"page_num"`
			Labels  flexStringList `json:"labels"`
		} `json:"pages"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse submit_doc_index args: %w", err)
	}
	if params.DocPath == "" {
		return Result{Title: "文档索引", Output: "doc_path 参数是必需的"}, nil
	}
	if len(params.Pages) == 0 {
		return Result{Title: "文档索引", Output: "pages 数组为空"}, nil
	}

	var updated int
	now := time.Now().UnixMilli()
	for _, p := range params.Pages {
		labels := []string(p.Labels)
		if labels == nil {
			labels = []string{}
		}
		// Upsert so labels are saved even if the row was never pre-registered.
		if err := t.Store.Upsert(&docindex.PageEntry{
			DocPath:   params.DocPath,
			PageNum:   int(p.PageNum),
			Keywords:  []string{},
			Labels:    labels,
			IndexedAt: now,
		}); err != nil {
			return Result{}, fmt.Errorf("upsert labels for page %d: %w", p.PageNum, err)
		}
		updated++
	}

	return Result{
		Title:  "文档索引",
		Output: fmt.Sprintf("已更新 %s 的 %d 个页面标签", params.DocPath, updated),
	}, nil
}
