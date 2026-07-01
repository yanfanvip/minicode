package terminal

import (
	"os"
	"testing"
)

func TestManagerCreateClose(t *testing.T) {
	if os.Getenv("MINICODE_TERMINAL_INTEGRATION") != "1" {
		t.Skip("set MINICODE_TERMINAL_INTEGRATION=1 to run interactive PTY integration test")
	}
	cwd := t.TempDir()
	mgr := NewManager()
	sess, err := mgr.Create(cwd, 80, 24)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if sess.ID == "" {
		t.Fatal("expected session id")
	}
	mgr.Close(sess.ID)
	mgr.CloseAll()
}
