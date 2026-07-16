package askuser

import (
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
