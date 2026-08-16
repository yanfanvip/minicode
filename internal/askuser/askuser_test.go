package askuser

import (
	"context"
	"testing"
	"time"
)

func TestWaitTimeoutUsesRecommended(t *testing.T) {
	m := NewManager()
	p, err := m.Begin(Request{
		SessionID:   "s1",
		CallID:      "c1",
		Question:    "pick",
		Options:     []Option{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
		Recommended: "b",
		Timeout:     20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	reply := m.Wait(nil, p)
	if reply.Source != "timeout" || reply.OptionID != "b" {
		t.Fatalf("got %#v", reply)
	}
}

func TestReplyUser(t *testing.T) {
	m := NewManager()
	p, err := m.Begin(Request{
		SessionID:   "s1",
		CallID:      "c2",
		Question:    "pick",
		Options:     []Option{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
		Recommended: "a",
		Timeout:     time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(10 * time.Millisecond)
		if !m.Reply("s1", "c2", Reply{OptionID: "b", Source: "user"}) {
			t.Error("reply failed")
		}
	}()
	reply := m.Wait(nil, p)
	if reply.Source != "user" || reply.OptionID != "b" {
		t.Fatalf("got %#v", reply)
	}
}

func TestWaitCtxDoneAfterTimeoutReturnsTimeout(t *testing.T) {
	m := NewManager()
	// 超时时间很短
	p, err := m.Begin(Request{
		SessionID:   "s1",
		CallID:      "c3",
		Question:    "pick",
		Options:     []Option{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
		Recommended: "b",
		Timeout:     50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 创建一个会在 100ms 后取消的 context（比超时时间长）
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	reply := m.Wait(ctx.Done(), p)
	// 即使 ctx.Done() 触发，如果已经超时，应该返回 timeout
	if reply.Source != "timeout" || reply.OptionID != "b" {
		t.Fatalf("expected timeout with recommended option, got %#v", reply)
	}
}

func TestWaitCtxDoneBeforeTimeoutReturnsRecommended(t *testing.T) {
	m := NewManager()
	// 超时时间很长
	p, err := m.Begin(Request{
		SessionID:   "s1",
		CallID:      "c4",
		Question:    "pick",
		Options:     []Option{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
		Recommended: "b",
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 创建一个会在 50ms 后取消的 context（比超时时间短）
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	reply := m.Wait(ctx.Done(), p)
	// ctx.Done() 触发时始终返回推荐项，而非 abort
	if reply.Source != "timeout" || reply.OptionID != "b" {
		t.Fatalf("expected timeout with recommended option, got %#v", reply)
	}
}
