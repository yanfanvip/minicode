package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func newTaskRunStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return NewStore(database)
}

func createTaskRunSession(t *testing.T, st *Store, sessionType string) SessionID {
	t.Helper()
	id := NewSessionID()
	now := Now()
	if err := st.Create(&Session{
		ID:          id,
		ProjectID:   "proj",
		Directory:   "/tmp/proj",
		Title:       "t",
		SessionType: sessionType,
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTaskRunCreateAndClose(t *testing.T) {
	st := newTaskRunStore(t)
	sid := createTaskRunSession(t, st, "build")

	run, err := st.CreateTaskRun(sid, "msg_start")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != TaskRunRunning {
		t.Fatalf("status = %s, want running", run.Status)
	}

	// loop 退出即关闭（无结束标记概念）。
	if ok, err := st.CloseTaskRun(run.ID, "msg_end"); err != nil || !ok {
		t.Fatalf("close: ok=%v err=%v", ok, err)
	}
	got, err := st.GetTaskRun(run.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Status != TaskRunClosed {
		t.Fatalf("status = %s, want closed", got.Status)
	}

	// 已关闭的 run 不重复关闭。
	if ok, err := st.CloseTaskRun(run.ID, ""); err != nil || ok {
		t.Fatalf("double close: ok=%v err=%v", ok, err)
	}
}

func TestCountTaskRuns(t *testing.T) {
	st := newTaskRunStore(t)
	sid := createTaskRunSession(t, st, "build")

	if n, err := st.CountTaskRuns(sid); err != nil || n != 0 {
		t.Fatalf("count = %d err=%v, want 0", n, err)
	}
	if _, err := st.CreateTaskRun(sid, "msg_a"); err != nil {
		t.Fatal(err)
	}
	if n, err := st.CountTaskRuns(sid); err != nil || n != 1 {
		t.Fatalf("count = %d err=%v, want 1 (first turn)", n, err)
	}
	if _, err := st.CreateTaskRun(sid, "msg_b"); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountTaskRuns(sid); n != 2 {
		t.Fatalf("count = %d, want 2", n)
	}
}

func TestPreviousSessionInDir(t *testing.T) {
	st := newTaskRunStore(t)
	sidA := createTaskRunSession(t, st, "build")
	sidB := createTaskRunSession(t, st, "build")
	createTaskRunSession(t, st, "note") // 内部会话类型不参与

	// B 是最新活动会话 → A 是「上一会话」。
	got, err := st.GetPreviousSessionInDir("/tmp/proj", sidB)
	if err != nil || got == nil {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if got.SessionID != sidA {
		t.Fatalf("session = %s, want %s", got.SessionID, sidA)
	}

	// 排除当前会话自己。
	if got, _ := st.GetPreviousSessionInDir("/tmp/proj", sidA); got != nil {
		if got.SessionID == sidA {
			t.Fatal("must exclude the current session")
		}
	}

	// 超过 3 天窗口 → 不总结。
	if err := st.Update(&Session{ID: sidA, ProjectID: "proj", Directory: "/tmp/proj",
		Title: "t", SessionType: "build", UpdatedAt: Now() - TaskRunSummaryWindowMs - 1000}); err != nil {
		t.Fatal(err)
	}
	// B 自己被排除，A 超窗 → 无上一会话。
	if got, err := st.GetPreviousSessionInDir("/tmp/proj", sidB); err != nil || got != nil {
		t.Fatalf("stale session should be skipped, got=%+v err=%v", got, err)
	}

	// 目录不匹配 → 无。
	if got, _ := st.GetPreviousSessionInDir("/tmp/other", sidB); got != nil {
		t.Fatalf("other directory should not match, got=%+v", got)
	}
}

func TestHandoffSummaryText(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"", "", false},
		{"   ", "", false},
		{"[auto] 任务未完成（abort）", "", false},
		{"做完 A，剩 B 未完成", "做完 A，剩 B 未完成", true},
		{"[handoff] 摘要素要", "摘要素要", true},
		{"[handoff]   ", "", true},
	}
	for _, c := range cases {
		got, ok := HandoffSummaryText(c.in)
		if got != c.want || ok != c.wantOK {
			t.Fatalf("HandoffSummaryText(%q) = (%q,%v), want (%q,%v)", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

func TestSetHandoffSummaryAndPreviousSession(t *testing.T) {
	st := newTaskRunStore(t)
	prev := createTaskRunSession(t, st, "build")
	cur := createTaskRunSession(t, st, "build")

	if err := st.SetHandoffSummary(prev, "上次做完登录"); err != nil {
		t.Fatal(err)
	}
	got, err := st.Get(prev)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.TaskSummary != HandoffSummaryPrefix+"上次做完登录" {
		t.Fatalf("task_summary = %q, want handoff-prefixed", got.TaskSummary)
	}
	// 空摘要不写入。
	if err := st.SetHandoffSummary(prev, "  "); err != nil {
		t.Fatal(err)
	}

	// 上一会话查询带上 task_summary，供新会话首轮直接注入。
	p, err := st.GetPreviousSessionInDir("/tmp/proj", cur)
	if err != nil || p == nil {
		t.Fatalf("previous session: %v", err)
	}
	if p.TaskSummary != HandoffSummaryPrefix+"上次做完登录" {
		t.Fatalf("previous task_summary = %q", p.TaskSummary)
	}

	// 历史任务摘要注入不含自动 handoff 摘要（它只走首轮注入路径）。
	recents, err := st.GetRecentTaskSummaries("/tmp/proj", cur, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recents {
		if r.ID == prev {
			t.Fatalf("handoff digest must not appear in recent task summaries: %q", r.TaskSummary)
		}
	}
}
