package agent

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bus"
)

func TestContextCompositionRoundtrip(t *testing.T) {
	lr := &LoopRunner{}
	if got := lr.LastContextComposition("sess_none"); got != nil {
		t.Fatalf("expected nil before any record, got %+v", got)
	}

	lr.recordComposition(ContextComposition{
		SessionID: "sess_1",
		Window:    128000,
		Total:     9000,
		Blocks:    []ContextBlock{{Name: "L0", Tokens: 7000}, {Name: "当前轮消息", Tokens: 2000}},
		At:        42,
	})
	got := lr.LastContextComposition("sess_1")
	if got == nil {
		t.Fatal("expected composition after record")
	}
	if got.Window != 128000 || got.Total != 9000 || got.At != 42 {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
	if len(got.Blocks) != 2 || got.Blocks[0].Name != "L0" || got.Blocks[1].Tokens != 2000 {
		t.Fatalf("unexpected blocks: %+v", got.Blocks)
	}

	// A newer record for the same session replaces the previous snapshot.
	lr.recordComposition(ContextComposition{SessionID: "sess_1", Total: 100})
	got2 := lr.LastContextComposition("sess_1")
	if got2 == nil || got2.Total != 100 || got2.Window != 0 {
		t.Fatalf("expected replaced snapshot, got %+v", got2)
	}
}

func TestContextCompositionNilSafe(t *testing.T) {
	var lr *LoopRunner
	if got := lr.LastContextComposition("sess_1"); got != nil {
		t.Fatalf("nil runner must return nil, got %+v", got)
	}
	lr.recordComposition(ContextComposition{SessionID: "sess_1"}) // must not panic
}

func TestContextCompositionBusPublish(t *testing.T) {
	b := bus.New(8)
	defer b.Close()
	ch := b.SubscribeAll()
	defer b.Unsubscribe(ch)

	lr := &LoopRunner{Bus: b}
	lr.recordComposition(ContextComposition{
		SessionID: "sess_bus",
		Window:    64000,
		Total:     1234,
		Blocks:    []ContextBlock{{Name: "L0", Tokens: 1234}},
		At:        7,
	})

	evt := <-ch
	if evt.Type != "context.composition" {
		t.Fatalf("unexpected event type %q", evt.Type)
	}
	var payload struct {
		SessionID    string           `json:"sessionId"`
		WindowTokens int              `json:"windowTokens"`
		TotalTokens  int              `json:"totalTokens"`
		Blocks       []map[string]any `json:"blocks"`
		At           int64            `json:"at"`
	}
	if err := json.Unmarshal(evt.Properties, &payload); err != nil {
		t.Fatalf("unmarshal event: %v", err)
	}
	if payload.SessionID != "sess_bus" || payload.WindowTokens != 64000 || payload.TotalTokens != 1234 {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	if len(payload.Blocks) != 1 || payload.Blocks[0]["name"] != "L0" {
		t.Fatalf("unexpected blocks payload: %+v", payload.Blocks)
	}
}
