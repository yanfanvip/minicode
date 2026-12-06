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
	if err := st.Create(&Session{
		ID:          id,
		ProjectID:   "proj",
		Directory:   "/tmp/proj",
		Title:       "t",
		SessionType: sessionType,
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTaskRunFinishAndClose(t *testing.T) {
	st := newTaskRunStore(t)
	sid := createTaskRunSession(t, st, "build")

	run, err := st.CreateTaskRun(sid, "msg_start")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != TaskRunRunning {
		t.Fatalf("status = %s, want running", run.Status)
	}

	// 未写结束标记时 close = unfinished。
	if ok, err := st.CloseTaskRun(run.ID, "msg_end"); err != nil || !ok {
		t.Fatalf("close: ok=%v err=%v", ok, err)
	}
	got, err := st.GetTaskRun(run.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Status != TaskRunUnfinished {
		t.Fatalf("status = %s, want unfinished", got.Status)
	}
}

func TestTaskRunFinishMarksDone(t *testing.T) {
	st := newTaskRunStore(t)
	sid := createTaskRunSession(t, st, "build")
	run, _ := st.CreateTaskRun(sid, "msg_start")

	ok, err := st.FinishLatestTaskRun(sid, "msg_end")
	if err != nil || !ok {
		t.Fatalf("finish: ok=%v err=%v", ok, err)
	}
	got, _ := st.GetTaskRun(run.ID)
	if got.Status != TaskRunDone {
		t.Fatalf("status = %s, want done", got.Status)
	}

	// 已 done 的 run 不被 close 覆盖。
	if closed, err := st.CloseTaskRun(run.ID, ""); err != nil || closed {
		t.Fatalf("close done run: closed=%v err=%v", closed, err)
	}
	if got, _ := st.GetTaskRun(run.ID); got.Status != TaskRunDone {
		t.Fatalf("status = %s, want done", got.Status)
	}

	// 没有进行中的 run 时 finish 报无。
	if ok, _ := st.FinishLatestTaskRun(sid, "msg_x"); ok {
		t.Fatal("finish without open run should report false")
	}
}

func TestPreviousUnfinishedTaskRunWindow(t *testing.T) {
	st := newTaskRunStore(t)
	sid := createTaskRunSession(t, st, "build")
	prev, _ := st.CreateTaskRun(sid, "msg_a")
	cur, _ := st.CreateTaskRun(sid, "msg_b")

	// 上一 run 未完成 → 可续接（排除当前 run）。
	got, err := st.GetPreviousUnfinishedTaskRun(sid, cur.ID)
	if err != nil || got == nil || got.ID != prev.ID {
		t.Fatalf("got=%+v err=%v", got, err)
	}

	// 超过 3 天窗口 → 不再总结续接。
	if _, err := st.db.Exec(`UPDATE task_run SET time_updated = ? WHERE id = ?`,
		Now()-TaskRunResumeWindowMs-1000, prev.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetPreviousUnfinishedTaskRun(sid, cur.ID); err != nil || got != nil {
		t.Fatalf("stale run should be skipped, got=%+v err=%v", got, err)
	}

	// done 的 run 不算中断。
	if _, err := st.db.Exec(`UPDATE task_run SET status = ?, time_updated = ? WHERE id = ?`,
		TaskRunDone, Now(), prev.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetPreviousUnfinishedTaskRun(sid, cur.ID); got != nil {
		t.Fatalf("done run should be skipped, got=%+v", got)
	}
}

func TestUnfinishedTaskRunInDir(t *testing.T) {
	st := newTaskRunStore(t)
	sidA := createTaskRunSession(t, st, "build")
	sidB := createTaskRunSession(t, st, "build")
	other := createTaskRunSession(t, st, "note") // 内部会话类型不参与
	if _, err := st.CreateTaskRun(sidA, "msg_a"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskRun(other, "msg_o"); err != nil {
		t.Fatal(err)
	}

	// 会话 B 启动时能发现会话 A 的中断 run。
	got, err := st.GetUnfinishedTaskRunInDir("/tmp/proj", sidB)
	if err != nil || got == nil {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if got.SessionID != sidA {
		t.Fatalf("session = %s, want %s", got.SessionID, sidA)
	}

	// A 写完结束标记后不再续接。
	if _, err := st.FinishLatestTaskRun(sidA, "msg_end"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetUnfinishedTaskRunInDir("/tmp/proj", sidB); got != nil {
		t.Fatalf("done run should be skipped, got=%+v", got)
	}
}
