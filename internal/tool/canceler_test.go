package tool

import (
	"context"
	"testing"
)

func TestCallCanceler_CancelSingleCall(t *testing.T) {
	c := NewCallCanceler()
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()

	unreg1 := c.Register("s1", "call1", cancel1)
	defer unreg1()
	c.Register("s1", "call2", cancel2)

	if !c.Cancel("s1", "call1") {
		t.Fatal("Cancel(call1) should report success")
	}
	if ctx1.Err() == nil {
		t.Fatal("call1 context should be cancelled")
	}
	if ctx2.Err() != nil {
		t.Fatal("call2 context must not be affected by cancelling call1")
	}
	// Second cancel of the same call still finds it (until unregister).
	if !c.Cancel("s1", "call1") {
		t.Fatal("Cancel(call1) before unregister should still find the entry")
	}

	unreg1()
	if c.Cancel("s1", "call1") {
		t.Fatal("Cancel(call1) after unregister should report not found")
	}
}

func TestCallCanceler_CancelSession(t *testing.T) {
	c := NewCallCanceler()
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	ctxOther, cancelOther := context.WithCancel(context.Background())
	defer cancelOther()

	c.Register("s1", "call1", cancel1)
	c.Register("s1", "call2", cancel2)
	c.Register("s2", "callX", cancelOther)

	if n := c.CancelSession("s1"); n != 2 {
		t.Fatalf("CancelSession(s1) should trigger 2, got %d", n)
	}
	if ctx1.Err() == nil || ctx2.Err() == nil {
		t.Fatal("all s1 calls should be cancelled")
	}
	if ctxOther.Err() != nil {
		t.Fatal("other session's calls must not be affected")
	}
}

func TestCallCanceler_NilSafe(t *testing.T) {
	var c *CallCanceler
	if c.Cancel("s", "x") {
		t.Fatal("nil CallCanceler.Cancel should return false")
	}
	if n := c.CancelSession("s"); n != 0 {
		t.Fatal("nil CallCanceler.CancelSession should return 0")
	}
	unreg := c.Register("s", "x", func() {})
	unreg() // must not panic
}
