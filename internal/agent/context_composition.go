package agent

import "sync"

// ContextBlock is one injected context chunk with its estimated token cost.
type ContextBlock struct {
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
}

// ContextComposition describes what the latest request for a session carried:
// each L1 disclosure block plus the current turn, against the model window.
// It exists so "why is context full / where did this text come from" is
// answerable from the UI instead of by reading loop.go.
type ContextComposition struct {
	SessionID string         `json:"sessionId"`
	Window    int            `json:"windowTokens"`
	Total     int            `json:"totalTokens"`
	Blocks    []ContextBlock `json:"blocks"`
	At        int64          `json:"at"`
}

// compositionsMu guards lazy construction of LoopRunner.compositions. A
// package-level mutex (not a struct field) keeps LoopRunner copyable: child
// loops copy the struct by value and only the *sync.Map pointer is shared.
var compositionsMu sync.Mutex

// compositionsMap returns the per-session composition cache, creating it on
// first use. Zero-value LoopRunner literals (tests, child loops) need this;
// constructing at a single call site would be fragile. All field accesses go
// through the lock, so a concurrent first use cannot race on the pointer.
func (lr *LoopRunner) compositionsMap() *sync.Map {
	compositionsMu.Lock()
	defer compositionsMu.Unlock()
	if lr.compositions == nil {
		lr.compositions = &sync.Map{}
	}
	return lr.compositions
}

// LastContextComposition returns the most recent composition for a session
// (nil when the loop has not published one yet in this process).
func (lr *LoopRunner) LastContextComposition(sessionID string) *ContextComposition {
	if lr == nil {
		return nil
	}
	if v, ok := lr.compositionsMap().Load(sessionID); ok {
		if c, ok := v.(ContextComposition); ok {
			return &c
		}
	}
	return nil
}

// recordComposition stores the snapshot and publishes it on the bus.
func (lr *LoopRunner) recordComposition(c ContextComposition) {
	if lr == nil {
		return
	}
	lr.compositionsMap().Store(c.SessionID, c)
	if lr.Bus != nil {
		blocks := make([]map[string]any, 0, len(c.Blocks))
		for _, b := range c.Blocks {
			blocks = append(blocks, map[string]any{"name": b.Name, "tokens": b.Tokens})
		}
		lr.Bus.Publish("context.composition", map[string]any{
			"sessionId":    c.SessionID,
			"windowTokens": c.Window,
			"totalTokens":  c.Total,
			"blocks":       blocks,
			"at":           c.At,
		})
	}
}
