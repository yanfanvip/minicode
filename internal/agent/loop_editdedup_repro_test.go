package agent

// 回归测试（原 P1 toolResultCache 缓存缺陷）：缓存曾对同参调用做参数级
// 去重，当同一 RunLoop 内出现「相同参数」的重复 edit 调用（例如第一次
// edit 后文件被外部 revert，模型重试同样的编辑）时，第二次调用直接返回
// 缓存的 "已替换" 结果而不重新执行 → 工具报告成功但磁盘内容未改变。
// 现缓存功能已整体删除，所有调用均真实执行；本测试保留作行为回归保护。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

type editDedupMockProvider struct {
	round int
	file  string
}

func (m *editDedupMockProvider) ID() string { return "mock" }

func (m *editDedupMockProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}

var editDedupInput = json.RawMessage(`{"path":"a.txt","old_string":"AAA","new_string":"BBB"}`)

func (m *editDedupMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	// 后台 handoff 摘要请求与主流程无关：不消耗 round，直接正常收尾。
	if isSummaryRequest(req) {
		ch := make(chan provider.StreamEvent, 2)
		go func() {
			defer close(ch)
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "ok"}
			stop := "stop"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &stop}
		}()
		return ch, nil
	}
	round := m.round
	m.round++
	ch := make(chan provider.StreamEvent, 16)
	go func() {
		defer close(ch)
		f := "tool_calls"
		switch round {
		case 0:
			// 第一次 edit：真实执行，磁盘应变为 BBB
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "c1", ToolName: "edit", ToolInput: editDedupInput}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "c1"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		case 1:
			// 模拟外部 revert（git checkout / 用户撤销）：文件回到 AAA
			_ = os.WriteFile(m.file, []byte("AAA\n"), 0o644)
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "c2", ToolName: "revert", ToolInput: json.RawMessage(`{}`)}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "c2"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		case 2:
			// 模型重试完全相同的 edit —— 应重新执行并再次把 AAA 换成 BBB
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "c3", ToolName: "edit", ToolInput: editDedupInput}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "c3"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		default:
			stop := "stop"
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "完成"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &stop}
		}
	}()
	return ch, nil
}

type editDedupFakeTool struct{}

func (editDedupFakeTool) ID() string                  { return "revert" }
func (editDedupFakeTool) Description() string         { return "fake revert tool" }
func (editDedupFakeTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (editDedupFakeTool) Execute(ctx context.Context, args json.RawMessage, tctx tool.Context) (tool.Result, error) {
	return tool.Result{Title: "revert", Output: "reverted"}, nil
}

func TestEditDedupCacheSwallowsRepeatedEdit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("AAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := session.NewStore(database)

	sessID := session.NewSessionID()
	if err := store.Create(&session.Session{
		ID:          sessID,
		ProjectID:   "proj",
		Directory:   dir,
		Title:       "edit-dedup",
		SessionType: "build",
	}); err != nil {
		t.Fatal(err)
	}
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
	}
	if err := store.CreateMessage(userMsg); err != nil {
		t.Fatal(err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "把 AAA 换成 BBB"})
	if err := store.CreatePart(&session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	mock := &editDedupMockProvider{file: file}
	reg := tool.NewRegistry()
	reg.Register(tool.EditTool{})
	reg.Register(editDedupFakeTool{})

	lr := &LoopRunner{
		Store:           store,
		Bus:             bus.New(64),
		Registry:        provider.NewRegistry(),
		DefaultProvider: mock,
		Tools:           reg,
		Dir:             dir,
		MaxSteps:        16,
	}

	if err := lr.RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	// 等后台 handoff 摘要 goroutine 写完临时库，再做断言与清理。
	waitHandoffDone(t, sessID)

	data, _ := os.ReadFile(file)
	t.Logf("最终磁盘内容: %q", string(data))
	if strings.TrimSpace(string(data)) != "BBB" {
		t.Errorf("回归失败：第三次 edit 未真正落盘，磁盘=%q 期望=%q", string(data), "BBB")
	}
}

// 场景二：read → edit → read（同参数）。缓存存在时第二次 read 会命中
// toolResultCache 返回编辑前的旧内容，让模型/用户误以为 edit
// 「已替换但磁盘未落盘」。现缓存已整体删除，read 永远真实执行。
type editDedupMockProvider2 struct {
	round int
	file  string
	reads []string
}

func (m *editDedupMockProvider2) ID() string { return "mock" }

func (m *editDedupMockProvider2) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}

var editDedupEditInput = json.RawMessage(`{"path":"a.txt","old_string":"AAA","new_string":"BBB"}`)
var editDedupReadInput = json.RawMessage(`{"path":"a.txt"}`)

func (m *editDedupMockProvider2) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	// 后台 handoff 摘要请求与主流程无关：不消耗 round，直接正常收尾。
	if isSummaryRequest(req) {
		ch := make(chan provider.StreamEvent, 2)
		go func() {
			defer close(ch)
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "ok"}
			stop := "stop"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &stop}
		}()
		return ch, nil
	}
	round := m.round
	m.round++
	ch := make(chan provider.StreamEvent, 16)
	go func() {
		defer close(ch)
		f := "tool_calls"
		switch round {
		case 0: // 第一次 read：看到 AAA
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "r1", ToolName: "read", ToolInput: editDedupReadInput}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "r1"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		case 1: // edit AAA→BBB
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "e1", ToolName: "edit", ToolInput: editDedupEditInput}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "e1"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		case 2: // 验证 read（同参数）—— 应看到 BBB
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "r2", ToolName: "read", ToolInput: editDedupReadInput}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "r2"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		default:
			stop := "stop"
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "完成"}
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &stop}
		}
	}()
	return ch, nil
}

func TestReadAfterEditReturnsStaleCachedContent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("AAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := session.NewStore(database)

	sessID := session.NewSessionID()
	if err := store.Create(&session.Session{
		ID:          sessID,
		ProjectID:   "proj",
		Directory:   dir,
		Title:       "edit-stale-read",
		SessionType: "build",
	}); err != nil {
		t.Fatal(err)
	}
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
	}
	if err := store.CreateMessage(userMsg); err != nil {
		t.Fatal(err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "改并验证"})
	if err := store.CreatePart(&session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	mock := &editDedupMockProvider2{file: file}
	reg := tool.NewRegistry()
	reg.Register(tool.EditTool{})
	reg.Register(tool.ReadTool{})

	lr := &LoopRunner{
		Store:           store,
		Bus:             bus.New(64),
		Registry:        provider.NewRegistry(),
		DefaultProvider: mock,
		Tools:           reg,
		Dir:             dir,
		MaxSteps:        16,
	}

	if err := lr.RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	// 等后台 handoff 摘要 goroutine 写完临时库，再做断言与清理。
	waitHandoffDone(t, sessID)

	data, _ := os.ReadFile(file)
	t.Logf("磁盘内容: %q", string(data))
	if strings.TrimSpace(string(data)) != "BBB" {
		t.Fatalf("前置条件失败：edit 本身没落盘，磁盘=%q", string(data))
	}

	// 从会话存储取第二次 read 的输出，检查是否为编辑前旧内容
	stale := false
	msgs, _ := store.GetMessages(sessID, "", 50)
	for _, m := range msgs {
		for _, p := range m.Parts {
			var td session.ToolPartData
			toolJSON := json.Unmarshal(p.Data, &td) == nil && td.Tool != ""
			t.Logf("part type=%s toolJSON=%v tool=%s callID=%s", p.Type, toolJSON, td.Tool, td.CallID)
			if !toolJSON || td.Tool != "read" || td.State.Output == nil {
				continue
			}
			t.Logf("read(%s) 输出: %q", td.CallID, *td.State.Output)
			if td.CallID == "r2" && strings.Contains(*td.State.Output, "AAA") && !strings.Contains(*td.State.Output, "BBB") {
				stale = true
			}
		}
	}
	if stale {
		t.Errorf("回归失败：edit 落盘后，read(同参数) 命中缓存返回编辑前旧内容（AAA），造成「已替换但未落盘」假象")
	}
}
