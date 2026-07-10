package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

const (
	maxInsightChars   = 600
	insightQueryPrefix = "insight:"
)

var insightSlugPattern = regexp.MustCompile(`[^a-z0-9]+`)

// SaveInsightTool persists concise task insights (architecture, flows, conventions)
// that are hard to verify from code alone.
type SaveInsightTool struct {
	NoteStore *note.Store
}

func NewSaveInsightTool(store *note.Store) SaveInsightTool {
	return SaveInsightTool{NoteStore: store}
}

func (SaveInsightTool) ID() string { return "save_insight" }

func (SaveInsightTool) Description() string {
	return `沉淀精简任务笔记：整体框架、流程设计、代码难验证的约定/意图。每条≤600字；同 category+topic 更新而非重复创建。
参数: category(architecture|flow|convention), topic(短标题), content(精简要点，建议 bullet)`
}

func (SaveInsightTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"required": ["category", "topic", "content"],
		"properties": {
			"category": {
				"type": "string",
				"enum": ["architecture", "flow", "convention"],
				"description": "architecture=整体框架, flow=流程设计, convention=隐性约定/设计意图"
			},
			"topic": {
				"type": "string",
				"description": "短标题，如「Agent 探索流程」「KV Cache 分层」"
			},
			"content": {
				"type": "string",
				"description": "精简要点（≤600字），优先 bullet；勿写 callgraph 可查的实现细节"
			}
		}
	}`)
}

func (t SaveInsightTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.NoteStore == nil {
		return Result{Title: "沉淀笔记", Output: "笔记存储不可用。"}, nil
	}
	var params struct {
		Category string `json:"category"`
		Topic    string `json:"topic"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, fmt.Errorf("parse save_insight args: %w", err)
	}

	category := strings.TrimSpace(strings.ToLower(params.Category))
	topic := strings.TrimSpace(params.Topic)
	content := strings.TrimSpace(params.Content)
	if category == "" || topic == "" || content == "" {
		return Result{Title: "沉淀笔记", Output: "category、topic、content 均为必填。"}, nil
	}
	if !isInsightCategory(category) {
		return Result{Title: "沉淀笔记", Output: "category 须为 architecture、flow 或 convention。"}, nil
	}
	if utf8.RuneCountInString(content) > maxInsightChars {
		return Result{Title: "沉淀笔记", Output: fmt.Sprintf("content 超过 %d 字上限，请精简后重试。", maxInsightChars)}, nil
	}

	dir := tctx.ProjectDir
	if dir == "" {
		dir = tctx.SessionDir
	}
	queryKey := insightQueryKey(category, topic)
	title := insightTitle(category, topic)
	body := formatInsightBody(category, topic, content)

	existing, err := t.NoteStore.GetByQuery(dir, queryKey)
	if err != nil {
		return Result{}, fmt.Errorf("lookup insight note: %w", err)
	}
	if existing != nil {
		if err := t.NoteStore.SaveContent(existing.ID, title, body); err != nil {
			return Result{}, fmt.Errorf("update insight note: %w", err)
		}
		path := ".minicode/notes/" + existing.ID + ".md"
		return Result{
			Title:  "更新沉淀笔记",
			Output: fmt.Sprintf("已更新 %s\n路径: %s\n类别: %s", title, path, categoryLabel(category)),
		}, nil
	}

	now := note.Now()
	n := &note.Note{
		ID:        id.NewNoteID(),
		Directory: dir,
		Title:     title,
		Query:     queryKey,
		Content:   body,
		SessionID: string(tctx.SessionID),
		Status:    note.StatusDone,
		Source:    note.SourceInsight,
		Version:   0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := t.NoteStore.Create(n); err != nil {
		return Result{}, fmt.Errorf("create insight note: %w", err)
	}
	path := ".minicode/notes/" + n.ID + ".md"
	return Result{
		Title:  "沉淀笔记",
		Output: fmt.Sprintf("已保存 %s\n路径: %s\n类别: %s", title, path, categoryLabel(category)),
	}, nil
}

func isInsightCategory(c string) bool {
	switch c {
	case "architecture", "flow", "convention":
		return true
	default:
		return false
	}
}

func insightQueryKey(category, topic string) string {
	return insightQueryPrefix + category + ":" + insightSlug(topic)
}

func insightSlug(topic string) string {
	original := strings.TrimSpace(topic)
	s := strings.ToLower(original)
	s = insightSlugPattern.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "h" + topicHash(original)
	} else if topicHasNonASCII(original) {
		s = s + "-" + topicHash(original)
	}
	if len(s) > 48 {
		s = s[:48]
		s = strings.Trim(s, "-")
	}
	return s
}

func topicHasNonASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return true
		}
	}
	return false
}

func topicHash(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%08x", h.Sum32())
}

func insightTitle(category, topic string) string {
	return categoryLabel(category) + " · " + topic
}

func categoryLabel(category string) string {
	switch category {
	case "architecture":
		return "架构"
	case "flow":
		return "流程"
	case "convention":
		return "约定"
	default:
		return category
	}
}

func formatInsightBody(category, topic, content string) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(insightTitle(category, topic))
	b.WriteString("\n\n")
	b.WriteString(normalizeInsightContent(content))
	return b.String()
}

func normalizeInsightContent(content string) string {
	lines := strings.Split(content, "\n")
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "*") && !unicode.IsDigit([]rune(line)[0]) {
			line = "- " + line
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return content
	}
	return strings.Join(out, "\n")
}
