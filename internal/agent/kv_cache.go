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
	stableSummary := stripEphemeralL1Blocks(sessionSummary)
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

// hashSendPayloadPrefix 计算 system + 消息序列的逐条 hash 链（P1：每 step
// 发送载荷前缀可观测）。同 turn 内多 step 的公共前缀必须字节一致，否则
// provider 侧前缀 KV cache 会失效。只在 debug 日志开启时调用。
func hashSendPayloadPrefix(baseSystem string, msgs []provider.ModelMessage) []string {
	out := make([]string, 0, len(msgs)+1)
	h := sha256.New()
	_, _ = h.Write([]byte(baseSystem))
	out = append(out, hex.EncodeToString(h.Sum(nil))[:16])
	for _, m := range msgs {
		h.Reset()
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s",
			m.Role, m.Content, m.Reasoning, m.ToolCalls, m.ToolCallID)
		if len(m.Images) > 0 {
			_, _ = fmt.Fprintf(h, "\x00images=%d", len(m.Images))
		}
		out = append(out, hex.EncodeToString(h.Sum(nil))[:16])
	}
	return out
}

// commonPrefixLen 返回两条 hash 链的公共前缀长度（按条计）。
func commonPrefixLen(a, b []string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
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
