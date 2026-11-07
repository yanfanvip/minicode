package bus

import (
	"testing"
	"time"
)

func TestPublish_AssignsMonotonicSeq(t *testing.T) {
	b := New(16)
	defer b.Close()
	ch := b.SubscribeAll()

	const n = 5
	for i := 0; i < n; i++ {
		b.Publish("test.event", map[string]int{"i": i})
	}

	var last uint64
	for i := 0; i < n; i++ {
		select {
		case evt := <-ch:
			if evt.Seq == 0 {
				t.Fatalf("event %d: seq must be assigned", i)
			}
			if evt.Seq <= last {
				t.Fatalf("event %d: seq not monotonic: %d after %d", i, evt.Seq, last)
			}
			last = evt.Seq
		case <-time.After(time.Second):
			t.Fatalf("event %d: timed out", i)
		}
	}
}

func TestPublish_MirroredDeliverySharesSeq(t *testing.T) {
	// SSE and WebSocket each subscribe separately; both copies of the same
	// logical event must carry the same seq so clients can deduplicate them.
	b := New(16)
	defer b.Close()
	ch1 := b.SubscribeAll()
	ch2 := b.SubscribeAll()

	b.Publish("test.event", "payload")

	e1 := <-ch1
	e2 := <-ch2
	if e1.Seq != e2.Seq {
		t.Fatalf("mirrored copies got different seq: %d vs %d", e1.Seq, e2.Seq)
	}
}
