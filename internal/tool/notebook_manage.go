package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/note"
)

// NotebookManageTool provides delete and search operations on notebook notes.
type NotebookManageTool struct {
	NoteStore *note.Store
}

func NewNotebookManageTool(store *note.Store) NotebookManageTool {
	return NotebookManageTool{NoteStore: store}
}

func (NotebookManageTool) ID() string { return "notebook_manage" }

func (NotebookManageTool) Description() string {
	return `笔记管理工具：按 ID 删除笔记，或按关键词/分类搜索笔记列表。
参数: action(delete|search), id(delete时必填), keyword(search可选), max(search默认20), category(search可选)`
}

func (NotebookManageTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"required": ["action"],
		"properties": {
			"action": {
				"type": "string",
				"enum": ["delete", "search"],
				"description": "delete=按ID删除笔记, search=搜索笔记列表"
			},
			"id": {
				"type": "string",
				"description": "笔记ID（delete 时必填）"
			},
			"keyword": {
				"type": "string",
				"description": "搜索关键词（search 时可选，支持 FTS5 匹配语法）"
			},
			"max": {
				"type": "integer",
				"description": "搜索最大返回数（search 时可选，默认20，最大100）"
			},
			"category": {
				"type": "string",
				"enum": ["architecture", "flow", "convention"],
				"description": "按类别筛选（search 时可选）"
			}
		}
	}`)
}

func (t NotebookManageTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.NoteStore == nil {
		return Result{Title: "笔记管理", Output: "笔记存储不可用。"}, nil
	}

	var params struct {
		Action   string `json:"action"`
		ID       string `json:"id"`
		Keyword  string `json:"keyword"`
		Max      int    `json:"max"`
		Category string `json:"category"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse notebook_manage args: %w", err)
	}

	action := strings.TrimSpace(strings.ToLower(params.Action))
	switch action {
	case "delete":
		return t.executeDelete(params.ID, tctx)
	case "search":
		return t.executeSearch(params.Keyword, params.Category, params.Max, tctx)
	default:
		return Result{Title: "笔记管理", Output: "action 须为 delete 或 search。"}, nil
	}
}

func (t NotebookManageTool) executeDelete(noteID string, tctx Context) (Result, error) {
	noteID = strings.TrimSpace(noteID)
	if noteID == "" {
		return Result{Title: "删除笔记", Output: "id 为必填参数。"}, nil
	}

	existing, err := t.NoteStore.Get(noteID)
	if err != nil {
		return Result{}, fmt.Errorf("lookup note: %w", err)
	}
	if existing == nil {
		return Result{Title: "删除笔记", Output: fmt.Sprintf("未找到 ID 为 %s 的笔记。", noteID)}, nil
	}

	if err := t.NoteStore.Delete(noteID); err != nil {
		return Result{}, fmt.Errorf("delete note: %w", err)
	}

	return Result{
		Title:  "删除笔记",
		Output: fmt.Sprintf("已删除笔记 %s（%s）。", noteID, existing.Title),
	}, nil
}

func (t NotebookManageTool) executeSearch(keyword, category string, max int, tctx Context) (Result, error) {
	// Map short category names to source values used in the database.
	// insight notes have source="insight" and title prefixed with category label.
	source := ""
	if category != "" {
		source = category
	}

	items, err := t.NoteStore.SearchLite(keyword, source, max)
	if err != nil {
		return Result{}, fmt.Errorf("search notes: %w", err)
	}

	if len(items) == 0 {
		return Result{
			Title:  "搜索笔记",
			Output: "未找到匹配的笔记。",
		}, nil
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("找到 %d 条笔记：\n\n", len(items)))
	for i, item := range items {
		b.WriteString(fmt.Sprintf("%d. **%s** (id: `%s`)\n", i+1, item.Topic, item.ID))
	}

	return Result{
		Title:  "搜索笔记",
		Output: b.String(),
	}, nil
}
