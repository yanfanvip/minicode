package bus

import (
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
)

type Event struct {
	// Seq is a global monotonically increasing sequence number assigned at
	// publish time. Clients deliver every event over both SSE and WebSocket;
	// the seq lets them deduplicate the mirrored copies and drop stale
	// out-of-order copies instead of trusting arrival timing.
	Seq        uint64          `json:"seq"`
	Type       string          `json:"type"`
	Properties json.RawMessage `json:"properties"`
}

type Bus struct {
	mu           sync.RWMutex
	subs         []chan Event
	closed       bool
	bufSize      int
	droppedCount int64 // number of events dropped due to full channels
	seq          uint64
}

func New(bufSize int) *Bus {
	if bufSize <= 0 {
		bufSize = 1024
	}
	return &Bus{bufSize: bufSize}
}

// DroppedCount returns the total number of events dropped due to full subscriber channels.
func (b *Bus) DroppedCount() int64 {
	return atomic.LoadInt64(&b.droppedCount)
}

func (b *Bus) Publish(eventType string, properties any) {
	data, err := json.Marshal(properties)
	if err != nil {
		return
	}
	evt := Event{Seq: atomic.AddUint64(&b.seq, 1), Type: eventType, Properties: data}
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return
	}
	for _, ch := range b.subs {
		select {
		case ch <- evt:
		default:
			atomic.AddInt64(&b.droppedCount, 1)
			slog.Warn("bus: dropped event due to full channel", "type", eventType)
		}
	}
	b.mu.RUnlock()
}

func (b *Bus) SubscribeAll() <-chan Event {
	ch := make(chan Event, b.bufSize)
	b.mu.Lock()
	b.subs = append(b.subs, ch)
	b.mu.Unlock()
	return ch
}

func (b *Bus) Unsubscribe(ch <-chan Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, s := range b.subs {
		if s == ch {
			b.subs = append(b.subs[:i], b.subs[i+1:]...)
			close(s)
			return
		}
	}
}

// Subscribers returns the number of active subscribers (for diagnostics).
func (b *Bus) Subscribers() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}

// Close drains all subscribers and prevents further Publish. Safe to call multiple times.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, ch := range b.subs {
		close(ch)
	}
	b.subs = nil
}
