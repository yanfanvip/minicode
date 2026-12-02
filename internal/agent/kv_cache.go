package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// StablePrefixSnapshot captures KV-cache-relevant prefix identity for one request.
type StablePrefixSnapshot struct {
	Hash               string
	StablePrefixTokens int
	CompactionEpoch    int
	PrefixHashChanged  bool
}

// ComputeStablePrefixSnapshot hashes L0 + immutable summary checkpoint + tools order.
// Message tail is intentionally excluded so ordinary append-only turns keep a stable hash.
// The per-turn memory block (Agentic Memory context with Last Question/Last Response)
// is also excluded: it is rebuilt every turn and is injected into the current turn's
// first user message, so hashing it would flip PrefixHashChanged on every turn and
// drown out real checkpoint changes. Token accounting still includes it.
func ComputeStablePrefixSnapshot(
	baseSystem string,
	sessionSummary string,
	tools []provider.ToolDefinition,
	epoch int,
	prevHash string,
) StablePrefixSnapshot {
	// Only the compaction checkpoint part of L1 is stable across turns.
	_, stableSummary := stripMemoryFromL1(sessionSummary)
	h := sha256.New()
	_, _ = h.Write([]byte(baseSystem))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(stableSummary))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(fmt.Sprintf("epoch=%d", epoch)))
	_, _ = h.Write([]byte{0})
	for _, t := range tools {
		_, _ = h.Write([]byte(t.Name))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(t.Description))
		_, _ = h.Write([]byte{0})
		if len(t.Parameters) > 0 {
			_, _ = h.Write(t.Parameters)
		}
		_, _ = h.Write([]byte{0})
	}
	hash := hex.EncodeToString(h.Sum(nil))[:16]
	tokens := EstimateCacheablePrefixTokens(baseSystem) + estimateTextTokens(sessionSummary) + estimateToolTokens(tools)
	changed := prevHash != "" && prevHash != hash
	return StablePrefixSnapshot{
		Hash:               hash,
		StablePrefixTokens: tokens,
		CompactionEpoch:    epoch,
		PrefixHashChanged:  changed,
	}
}

// SerializeToolCallIDs returns a stable signature of tool-call IDs in message order.
// Used by tests to assert small compaction preserves structure.
func SerializeToolCallIDs(messages []provider.ModelMessage) string {
	var b strings.Builder
	for _, m := range messages {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			type call struct {
				ID string `json:"id"`
			}
			var calls []call
			if json.Unmarshal(m.ToolCalls, &calls) == nil {
				for _, c := range calls {
					b.WriteString(c.ID)
					b.WriteByte(',')
				}
			}
		}
		if m.Role == "tool" {
			b.WriteString(m.ToolCallID)
			b.WriteByte(';')
		}
	}
	return b.String()
}
