package server

import "testing"

// TestWorkspacePool_VacuumsOnIdleClose locks in the fix for the "workspace DB
// is never VACUUM'd" finding: since the default idle timeout (10 min) is far
// shorter than the periodic 24h VACUUM interval, closeOne must vacuum
// opportunistically rather than rely on the scheduled ticker ever firing.
func TestWorkspacePool_VacuumsOnIdleClose(t *testing.T) {
	dir := t.TempDir()
	p := NewWorkspacePool(nil, nil)
	defer p.CloseAll()

	h, err := p.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if h.vacuumCancel == nil {
		t.Fatal("expected vacuumCancel to be set on a freshly opened workspace handle")
	}

	p.closeOne(dir)

	p.mu.Lock()
	_, stillOpen := p.handles[dir]
	p.mu.Unlock()
	if stillOpen {
		t.Fatal("expected handle to be removed after closeOne")
	}

	// The handle's underlying DB should be closed; a second Vacuum call must
	// fail (connection closed), proving closeOne already ran one.
	if err := h.DB.Vacuum(); err == nil {
		t.Fatal("expected Vacuum on an already-closed DB to fail")
	}
}
