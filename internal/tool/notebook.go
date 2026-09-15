package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

const (
	maxInsightChars   = 2000
	insightQueryPrefix = "insight:"
)

var insightSlugPattern = regexp.MustCompile(`[^a-z0-9]+`)

// NotebookTool persists concise task insights (architecture, flows, conventions)
// that are hard to verify from code alone, and supports CRUD + hybrid search operations.
type NotebookTool struct {
	NoteStore *note.Store
	Embedder  DocEmbedder // optional; enables vector search in search action
}

func NewNotebookTool(store *note.Store, embedder DocEmbedder) NotebookTool {
	return NotebookTool{NoteStore: store, Embedder: embedder}
}

func (NotebookTool) ID() string { return "notebook" }

func (NotebookTool) Description() string {
	return `笔记工具：沉淀精简任务笔记（整体框架、流程设计、约定/意图），支持完整 CRUD 与混合检索。
action 省略或 create 时为写入/更新（同 category+topic 并非重复创建）；
source=todolist 时为任务进度跟踪（topic 作为标题，无需 category，同 topic 自动替换）；
update 按 id 更新已有笔记内容；
delete 按 id 删除；
list 列出当前项目下所有笔记（可选 source 过滤）；
search 支持向量语义 + FTS5 关键词混合检索。
已沉淀的笔记会自动在 doc_retrieve 搜索时内联展示。
参数: action(create|update|delete|list|search), source(insight|todolist), category, topic, content(写入时), title(update时新标题), id(update/delete时), keyword(search时), max(search/list时)`
}

func (NotebookTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["create", "update", "delete", "list", "search"],
				"description": "create=写入/更新笔记(默认), update=按ID更新笔记内容/标题, delete=按ID删除, list=列出所有笔记, search=混合检索(向量+关键词)"
			},
			"source": {
				"type": "string",
				"enum": ["insight", "todolist"],
				"description": "笔记来源：insight=沉淀笔记(默认), todolist=任务进度跟踪。create时指定可跳过category要求"
			},
			"category": {
				"type": "string",
				"enum": ["architecture", "flow", "convention"],
				"description": "architecture=整体框架, flow=流程设计, convention=隐性约定/设计意图 (insight create时必填)"
			},
			"topic": {
				"type": "string",
				"description": "短标题，如「Agent 探索流程」「KV Cache 分层」 (create时必填)"
			},
			"content": {
				"type": "string",
				"description": "精简要点（≤2000字），优先 bullet；勿写 callgraph 可查的实现细节 (create/update时必填)"
			},
			"title": {
				"type": "string",
				"description": "新标题 (update时可选，不填则保留原标题)"
			},
			"id": {
				"type": "string",
				"description": "笔记ID（update/delete时必填）"
			},
			"keyword": {
				"type": "string",
				"description": "搜索关键词（search时必填，支持语义和 FTS5 匹配）"
			},
			"max": {
				"type": "integer",
				"description": "搜索/列表最大返回数（search/list时可选，默认20，最大100）"
			}
		}
	}`)
}

func (t NotebookTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.NoteStore == nil {
		return Result{Title: "笔记", Output: "笔记存储不可用。"}, nil
	}

	var params struct {
		Action   string `json:"action"`
		Source   string `json:"source"`
		Category string `json:"category"`
		Topic    string `json:"topic"`
		Content  string `json:"content"`
		Title    string `json:"title"`
		ID       string `json:"id"`
		Keyword  string `json:"keyword"`
		Max      int    `json:"max"`
	}
	if args != nil {
		if err := json.Unmarshal(args, &params); err != nil {
			return Result{}, fmt.Errorf("parse notebook args: %w", err)
		}
	}

	action := strings.TrimSpace(strings.ToLower(params.Action))
	// Default to create when action is omitted (backward compatibility).
	if action == "" {
		action = "create"
	}

	switch action {
	case "create":
		return t.executeCreate(params.Source, params.Category, params.Topic, params.Content, tctx)
	case "update":
		return t.executeUpdate(params.ID, params.Title, params.Content, tctx)
	case "delete":
		return t.executeDelete(params.ID, tctx)
	case "list":
		return t.executeList(params.Source, params.Max, tctx)
	case "search":
		return t.executeSearch(params.Keyword, params.Max, tctx)
	default:
		return Result{Title: "笔记", Output: "action 须为 create、update、delete、list 或 search。"}, nil
	}
}

// --- create ---

func (t NotebookTool) executeCreate(source, category, topic, content string, tctx Context) (Result, error) {
	source = strings.TrimSpace(strings.ToLower(source))
	if source == "" {
		source = note.SourceInsight
	}
	topic = strings.TrimSpace(topic)
	content = strings.TrimSpace(content)

	// Todolist mode: category not required, source=todolist
	if source == note.SourceTodoList {
		return t.executeCreateTodoList(topic, content, tctx)
	}

	// Insight mode: category required
	category = strings.TrimSpace(strings.ToLower(category))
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
		return Result{
			Title:  "更新沉淀笔记",
			Output: fmt.Sprintf("已更新 %s (id: %s)\n类别: %s", title, existing.ID, categoryLabel(category)),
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
	return Result{
		Title:  "沉淀笔记",
		Output: fmt.Sprintf("已保存 %s (id: %s)\n类别: %s", title, n.ID, categoryLabel(category)),
	}, nil
}

// executeCreateTodoList handles todolist-specific create: topic as title, no category, source=todolist.
// Same topic replaces (upsert) existing todolist entry.
func (t NotebookTool) executeCreateTodoList(topic, content string, tctx Context) (Result, error) {
	if topic == "" || content == "" {
		return Result{Title: "任务进度", Output: "topic、content 均为必填。"}, nil
	}
	if utf8.RuneCountInString(content) > maxInsightChars {
		return Result{Title: "任务进度", Output: fmt.Sprintf("content 超过 %d 字上限，请精简后重试。", maxInsightChars)}, nil
	}

	dir := tctx.ProjectDir
	if dir == "" {
		dir = tctx.SessionDir
	}
	queryKey := todolistQueryKey(topic)
	title := topic
	body := formatInsightBody("todolist", topic, content)

	existing, err := t.NoteStore.GetByQuery(dir, queryKey)
	if err != nil {
		return Result{}, fmt.Errorf("lookup todolist note: %w", err)
	}
	if existing != nil {
		if err := t.NoteStore.SaveContent(existing.ID, title, body); err != nil {
			return Result{}, fmt.Errorf("update todolist note: %w", err)
		}
		return Result{
			Title:  "更新任务进度",
			Output: fmt.Sprintf("已更新 %s (id: %s)", title, existing.ID),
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
		Source:    note.SourceTodoList,
		Version:   0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := t.NoteStore.Create(n); err != nil {
		return Result{}, fmt.Errorf("create todolist note: %w", err)
	}
	return Result{
		Title:  "任务进度",
		Output: fmt.Sprintf("已保存 %s (id: %s)", title, n.ID),
	}, nil
}

// --- delete ---

func (t NotebookTool) executeDelete(noteID string, tctx Context) (Result, error) {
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

// --- update ---

func (t NotebookTool) executeUpdate(noteID, newTitle, newContent string, tctx Context) (Result, error) {
	noteID = strings.TrimSpace(noteID)
	newContent = strings.TrimSpace(newContent)
	if noteID == "" {
		return Result{Title: "更新笔记", Output: "id 为必填参数。"}, nil
	}
	if newContent == "" {
		return Result{Title: "更新笔记", Output: "content 为必填参数。"}, nil
	}
	if utf8.RuneCountInString(newContent) > maxInsightChars {
		return Result{Title: "更新笔记", Output: fmt.Sprintf("content 超过 %d 字上限，请精简后重试。", maxInsightChars)}, nil
	}

	existing, err := t.NoteStore.Get(noteID)
	if err != nil {
		return Result{}, fmt.Errorf("lookup note: %w", err)
	}
	if existing == nil {
		return Result{Title: "更新笔记", Output: fmt.Sprintf("未找到 ID 为 %s 的笔记。", noteID)}, nil
	}

	title := existing.Title
	if strings.TrimSpace(newTitle) != "" {
		title = strings.TrimSpace(newTitle)
	}
	body := formatInsightBodyFromTitle(title, newContent)

	if err := t.NoteStore.SaveContent(noteID, title, body); err != nil {
		return Result{}, fmt.Errorf("update note: %w", err)
	}

	return Result{
		Title:  "更新笔记",
		Output: fmt.Sprintf("已更新笔记 %s（%s）。", noteID, title),
	}, nil
}

// --- list ---

func (t NotebookTool) executeList(source string, max int, tctx Context) (Result, error) {
	dir := NoteWorkspaceDir(tctx)
	source = strings.TrimSpace(strings.ToLower(source))

	var notes []*note.Note
	var err error
	if source == note.SourceTodoList {
		notes, err = t.NoteStore.ListBySource(dir, source)
	} else {
		notes, err = t.NoteStore.List(dir)
	}
	if err != nil {
		return Result{}, fmt.Errorf("list notes: %w", err)
	}

	if len(notes) == 0 {
		return Result{Title: "笔记列表", Output: "当前项目下暂无笔记。"}, nil
	}

	if max <= 0 {
		max = 20
	}
	if max > 100 {
		max = 100
	}

	var b strings.Builder
	shown := len(notes)
	if shown > max {
		shown = max
	}
	b.WriteString(fmt.Sprintf("共 %d 条笔记（显示前 %d 条）：\n\n", len(notes), shown))
	for i := 0; i < shown; i++ {
		n := notes[i]
		b.WriteString(fmt.Sprintf("%d. **%s** (id: `%s`, 更新: %s)\n",
			i+1, n.Title, n.ID, formatNoteTime(n.UpdatedAt)))
	}

	return Result{
		Title:  "笔记列表",
		Output: b.String(),
	}, nil
}

// --- search (hybrid: vector + FTS5) ---

func (t NotebookTool) executeSearch(keyword string, max int, tctx Context) (Result, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return Result{Title: "搜索笔记", Output: "keyword 为必填参数。"}, nil
	}
	if max <= 0 {
		max = 20
	}
	if max > 100 {
		max = 100
	}

	dir := NoteWorkspaceDir(tctx)

	// --- FTS5 keyword search ---
	ftsHits := noteFTSSearch(t.NoteStore, dir, keyword, max*2)

	// --- Vector semantic search (if embedder available) ---
	var vecHits []rankedNoteHit
	if t.Embedder != nil {
		emb, err := t.Embedder()
		if err == nil && emb != nil {
			ctx := context.Background()
			qVecs, err := emb.Embed(ctx, []string{keyword})
			if err == nil && len(qVecs) > 0 {
				vecHits = noteVectorSearch(ctx, t.NoteStore, emb, dir, qVecs[0], max*2)
			}
		}
	}

	// --- RRF merge ---
	hits := rrfMergeNoteHits(vecHits, ftsHits, max)

	if len(hits) == 0 {
		return Result{
			Title:  "搜索笔记",
			Output: "未找到匹配的笔记。",
		}, nil
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("找到 %d 条笔记：\n\n", len(hits)))
	for i, h := range hits {
		b.WriteString(fmt.Sprintf("%d. **%s** (id: `%s`, score: %.3f)\n", i+1, h.title, h.id, h.score))
	}

	return Result{
		Title:  "搜索笔记",
		Output: b.String(),
	}, nil
}

// --- helpers ---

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

const todolistQueryPrefix = "todolist:"

func todolistQueryKey(topic string) string {
	return todolistQueryPrefix + insightSlug(topic)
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

// formatInsightBodyFromTitle builds a note body using an existing title (e.g. "架构 · Agent 分层").
func formatInsightBodyFromTitle(title, content string) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(title)
	b.WriteString("\n\n")
	b.WriteString(normalizeInsightContent(content))
	return b.String()
}

// formatNoteTime formats a millisecond timestamp into a human-readable short form.
func formatNoteTime(ms int64) string {
	if ms == 0 {
		return "unknown"
	}
	t := time.UnixMilli(ms)
	return t.Format("2006-01-02 15:04")
}
