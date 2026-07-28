package agent

import (
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// ModelContextProfile describes context limits for the active chat model.
type ModelContextProfile struct {
	ModelID              string
	ProviderID           string
	ContextWindowTokens  int
	ReservedOutputTokens int
	ReservedToolTokens   int
	SoftLimitTokens      int
	HardLimitTokens      int
	RecentBudgetTokens   int
	MaxSummaryChars      int
	UseLLMSummary        bool
	SummarizerModelID    string

	// ── Tiered compression thresholds (absolute token counts) ──────────────
	// TierToolCompress: compress tool results only (300K default)
	// TierSummary:      tool compression + LLM summary + history truncation (500K default)
	// TierForceCompress: force compress to ForceCompressTarget (700K default)
	TierToolCompressTokens  int
	TierSummaryTokens       int
	TierForceCompressTokens int
	ForceCompressTargetTokens int
}

// ensureTierDefaults sets tier thresholds to sensible defaults if not already set.
func (p *ModelContextProfile) ensureTierDefaults() {
	if p.TierToolCompressTokens == 0 {
		p.TierToolCompressTokens = Tier1ToolCompressTokens
	}
	if p.TierSummaryTokens == 0 {
		p.TierSummaryTokens = Tier2SummaryTokens
	}
	if p.TierForceCompressTokens == 0 {
		p.TierForceCompressTokens = Tier3ForceCompressTokens
	}
	if p.ForceCompressTargetTokens == 0 {
		p.ForceCompressTargetTokens = ForceCompressTargetTokens
	}
}

// CompactionStrategy is derived from ModelContextProfile for a compaction pass.
type CompactionStrategy struct {
	RecentBudgetTokens int
	MaxSummaryChars    int
	UseLLMSummary      bool
	SummarizerModelID  string

	// ── Tiered compression thresholds ──────────────────────────────────────
	TierToolCompressTokens  int
	TierSummaryTokens       int
	TierForceCompressTokens int
	ForceCompressTargetTokens int
}

const (
	defaultContextWindow = 128000
	defaultOutputReserve = 8192
	defaultToolReserve   = 4096

	// ── Tiered compression thresholds (absolute token counts) ──────────────
	// Tier 1: 300K~500K — compress tool results only (keep recent N)
	// Tier 2: 500K~700K — tool compression + LLM summary + history truncation
	// Tier 3: >700K     — force compress to ~200K
	Tier1ToolCompressTokens = 300_000
	Tier2SummaryTokens      = 500_000
	Tier3ForceCompressTokens = 700_000
	ForceCompressTargetTokens = 200_000
)

// ResolveContextProfile returns token budgets for modelID using registry metadata
// and provider-aware heuristics when catalog data is missing.
func ResolveContextProfile(registry *provider.Registry, modelID string, p provider.Provider) *ModelContextProfile {
	profile := &ModelContextProfile{
		ModelID:              modelID,
		ContextWindowTokens:  defaultContextWindow,
		ReservedOutputTokens: defaultOutputReserve,
		ReservedToolTokens:   defaultToolReserve,
		UseLLMSummary:        true,
		MaxSummaryChars:      30000,
	}

	if p != nil {
		profile.ProviderID = p.ID()
		for _, m := range p.Models() {
			if m.ID == modelID {
				if m.ContextWindowTokens > 0 {
					profile.ContextWindowTokens = m.ContextWindowTokens
				}
				profile.ProviderID = m.ProviderID
				break
			}
		}
	}

	if profile.ContextWindowTokens == defaultContextWindow {
		profile.ContextWindowTokens = inferContextWindow(modelID, profile.ProviderID)
	}

	inputBudget := profile.ContextWindowTokens - profile.ReservedOutputTokens - profile.ReservedToolTokens
	if inputBudget < 4096 {
		inputBudget = 4096
	}

	profile.SoftLimitTokens = int(float64(inputBudget) * 0.75)
	profile.HardLimitTokens = int(float64(inputBudget) * 0.90)
	profile.RecentBudgetTokens = int(float64(inputBudget) * 0.35)
	if profile.RecentBudgetTokens < 2048 {
		profile.RecentBudgetTokens = 2048
	}

	// Set tiered compression thresholds (absolute token counts)
	profile.TierToolCompressTokens = Tier1ToolCompressTokens
	profile.TierSummaryTokens = Tier2SummaryTokens
	profile.TierForceCompressTokens = Tier3ForceCompressTokens
	profile.ForceCompressTargetTokens = ForceCompressTargetTokens

	profile.SummarizerModelID = selectSummarizerModel(profile.ProviderID, modelID)
	if profile.ContextWindowTokens <= 16000 {
		profile.UseLLMSummary = false
		profile.RecentBudgetTokens = inputBudget / 3
	}
	if profile.ProviderID == "ollama" {
		profile.SoftLimitTokens = int(float64(inputBudget) * 0.60)
		profile.HardLimitTokens = int(float64(inputBudget) * 0.78)
		profile.RecentBudgetTokens = int(float64(inputBudget) * 0.25)
		if profile.RecentBudgetTokens < 1536 {
			profile.RecentBudgetTokens = 1536
		}
		profile.MaxSummaryChars = 15000
		if profile.ContextWindowTokens <= 32000 {
			profile.UseLLMSummary = false
		}
		// For smaller context windows, adjust tier thresholds proportionally
		if profile.ContextWindowTokens <= 128000 {
			profile.TierToolCompressTokens = profile.ContextWindowTokens / 3
			profile.TierSummaryTokens = profile.ContextWindowTokens * 2 / 3
			profile.TierForceCompressTokens = int(float64(profile.ContextWindowTokens) * 0.85)
			profile.ForceCompressTargetTokens = profile.ContextWindowTokens / 4
		}
	}

	return profile
}

func (p *ModelContextProfile) Strategy() CompactionStrategy {
	return CompactionStrategy{
		RecentBudgetTokens: p.RecentBudgetTokens,
		MaxSummaryChars:    p.MaxSummaryChars,
		UseLLMSummary:      p.UseLLMSummary,
		SummarizerModelID:  p.SummarizerModelID,

		TierToolCompressTokens:    p.TierToolCompressTokens,
		TierSummaryTokens:         p.TierSummaryTokens,
		TierForceCompressTokens:   p.TierForceCompressTokens,
		ForceCompressTargetTokens: p.ForceCompressTargetTokens,
	}
}

func inferContextWindow(modelID, providerID string) int {
	id := strings.ToLower(modelID)
	switch {
	// ── Ollama (local models, provider-specific logic first) ────────────────
	case providerID == "ollama":
		if strings.Contains(id, "128k") {
			return 128000
		}
		if strings.Contains(id, "32k") {
			return 32000
		}
		return 32000
	// ── Anthropic ──────────────────────────────────────────────────────────
	case strings.Contains(id, "claude"):
		return 200000
	// ── OpenAI GPT-4.1 family (1M context) ────────────────────────────────
	case strings.Contains(id, "gpt-4.1"):
		return 1000000
	// ── OpenAI GPT-5 family ───────────────────────────────────────────────
	case strings.Contains(id, "gpt-5"):
		return 256000
	// ── OpenAI GPT-4o family ──────────────────────────────────────────────
	case strings.Contains(id, "gpt-4o"):
		return 128000
	// ── OpenAI reasoning models ────────────────────────────────────────────
	case strings.HasPrefix(id, "o4"):
		return 200000
	case strings.HasPrefix(id, "o3"):
		if strings.Contains(id, "mini") {
			return 128000
		}
		return 200000
	case strings.HasPrefix(id, "o1"):
		if strings.Contains(id, "mini") {
			return 128000
		}
		return 200000
	// ── Gemini (via OpenRouter/custom providers) ────────────────────────────
	case strings.Contains(id, "gemini"):
		return 1000000
	// ── DeepSeek ───────────────────────────────────────────────────────────
	case strings.Contains(id, "deepseek-v4"):
		return 1000000
	case strings.Contains(id, "deepseek"):
		return 128000
	// ── Qwen (阿里通义) ─────────────────────────────────────────────────
	// Qwen3.5 Plus / Flash = 1M; Qwen3.5 开源 (397B/122B/35B/27B) / Qwen3-Max / Coder = 256K
	case strings.Contains(id, "qwen3.5-plus") || strings.Contains(id, "qwen3.5-flash"):
		return 1000000
	case strings.Contains(id, "qwen3-max") || strings.Contains(id, "qwen3-coder"):
		return 256000
	case strings.Contains(id, "qwen"):
		return 128000
	// ── Kimi (月之暗面) ─────────────────────────────────────────────────
	case strings.Contains(id, "kimi"):
		return 256000
	// ── GLM (智谱) ─────────────────────────────────────────────────────
	// GLM-5.2 = 1M; GLM-5.1 = 198K; 其他 GLM = 198K
	case strings.Contains(id, "glm-5.2"):
		return 1000000
	case strings.Contains(id, "glm"):
		return 198000
	// ── MiniMax ─────────────────────────────────────────────────────────
	// M3 / M2.5 = 192K; M1 = 1M（历史旗舰）
	case strings.Contains(id, "minimax"):
		if strings.Contains(id, "m1") {
			return 1000000
		}
		return 192000
	// ── MiMo (小米) ────────────────────────────────────────────────────
	case strings.Contains(id, "mimo"):
		return 1000000
	// ── Doubao / 豆包 (字节) ───────────────────────────────────────────
	case strings.Contains(id, "doubao") || strings.Contains(id, "seed"):
		return 128000
	// ── ERNIE / 文心 (百度) ────────────────────────────────────────────
	case strings.Contains(id, "ernie"):
		return 192000
	// ── Hunyuan / 混元 (腾讯) ──────────────────────────────────────────
	case strings.Contains(id, "hunyuan"):
		return 128000
	// ── SenseNova (商汤) ───────────────────────────────────────────────
	case strings.Contains(id, "sensenova") || strings.Contains(id, "sense"):
		return 128000
	// ── InternLM (上海 AI Lab) ─────────────────────────────────────────
	case strings.Contains(id, "internlm"):
		return 200000
	// ── Yi (零一万物) ──────────────────────────────────────────────────
	case strings.Contains(id, "yi-large") || strings.Contains(id, "yi-large-vision"):
		return 200000
	// ── Baichuan / 百川 ────────────────────────────────────────────────
	case strings.Contains(id, "baichuan"):
		if strings.Contains(id, "turbo") {
			return 32000
		}
		return 192000
	// ── Pangu / 盘古 (华为) ────────────────────────────────────────────
	case strings.Contains(id, "pangu"):
		return 32000
	// ── Spark / 星火 (科大讯飞) ────────────────────────────────────────
	case strings.Contains(id, "spark"):
		return 64000
	// ── Grok ────────────────────────────────────────────────────────────
	case strings.Contains(id, "grok"):
		return 128000
	// ── Mistral ─────────────────────────────────────────────────────────
	case strings.Contains(id, "mistral"):
		return 128000
	// ── Llama ───────────────────────────────────────────────────────────
	case strings.Contains(id, "llama"):
		return 128000
	// ── StepFun (阶跃星辰) ─────────────────────────────────────────────
	case strings.Contains(id, "step"):
		return 128000
	default:
		return defaultContextWindow
	}
}

func selectSummarizerModel(providerID, chatModelID string) string {
	id := strings.ToLower(chatModelID)
	switch providerID {
	case "anthropic":
		if strings.Contains(id, "haiku") {
			return chatModelID
		}
		return "claude-haiku-4-5-20251001"
	case "openai", "openrouter", "openai_compat":
		if strings.Contains(id, "mini") || strings.Contains(id, "nano") {
			return chatModelID
		}
		return "gpt-4o-mini"
	default:
		if strings.Contains(id, "mini") || strings.Contains(id, "haiku") || strings.Contains(id, "nano") {
			return chatModelID
		}
		return chatModelID
	}
}

func estimateTextTokens(s string) int {
	if s == "" {
		return 0
	}
	// 改进估算: 中文约1.5 token/字,英文约0.25 token/字,混合取平均值
	// 使用字符数而不是字节数,更准确
	runeCount := len([]rune(s))
	if runeCount == 0 {
		return 1
	}
	// 对于中文为主的文本,使用 runeCount * 1.2
	// 对于英文为主的文本,使用 runeCount * 0.3
	// 这里取折中值 runeCount * 0.7 以适应混合文本
	return int(float64(runeCount) * 0.7) + 1
}

func estimateMessageTokens(m provider.ModelMessage) int {
	tokens := estimateTextTokens(m.Role) + estimateTextTokens(m.Name) + estimateTextTokens(m.ToolCallID)
	if m.Content != nil {
		tokens += estimateTextTokens(string(m.Content))
	}
	if m.ToolCalls != nil {
		tokens += estimateTextTokens(string(m.ToolCalls))
	}
	for _, img := range m.Images {
		tokens += len(img.Data)/4 + 85
	}
	return tokens
}

func estimateToolTokens(tools []provider.ToolDefinition) int {
	total := 0
	for _, t := range tools {
		total += estimateTextTokens(t.Name) + estimateTextTokens(t.Description) + estimateTextTokens(string(t.Parameters))
	}
	return total
}

// estimateRequestTokens approximates input tokens for a stream request.
func estimateRequestTokens(req provider.StreamRequest) int {
	total := 0
	if req.BaseSystem != "" {
		total += estimateTextTokens(req.BaseSystem)
	} else {
		for _, s := range req.System {
			total += estimateTextTokens(s)
		}
	}
	total += estimateTextTokens(req.SessionSummary)
	for _, m := range req.Messages {
		total += estimateMessageTokens(m)
	}
	total += estimateToolTokens(req.Tools)
	return total
}

// estimateRequestSize is a byte-based fallback kept for logging compatibility.
func estimateRequestSize(req provider.StreamRequest) int {
	size := 0
	if req.BaseSystem != "" {
		size += len(req.BaseSystem)
	} else {
		for _, s := range req.System {
			size += len(s)
		}
	}
	size += len(req.SessionSummary)
	for _, m := range req.Messages {
		size += len(m.Role)
		if m.Content != nil {
			size += len(m.Content)
		}
		if m.ToolCalls != nil {
			size += len(m.ToolCalls)
		}
		size += len(m.ToolCallID) + len(m.Name)
		for _, img := range m.Images {
			size += len(img.Data)
		}
	}
	for _, t := range req.Tools {
		size += len(t.Name) + len(t.Description) + len(t.Parameters)
	}
	return size
}

func buildStreamRequestForEstimate(baseSystem, sessionSummary string, messages []provider.ModelMessage, tools []provider.ToolDefinition) provider.StreamRequest {
	return provider.StreamRequest{
		BaseSystem:     baseSystem,
		SessionSummary: sessionSummary,
		Messages:       messages,
		Tools:          tools,
	}
}

// estimateFixedOverhead returns non-message input tokens (L0 + L1 + tools).
func estimateFixedOverhead(baseSystem, sessionSummary string, tools []provider.ToolDefinition) int {
	return estimateTextTokens(baseSystem) + estimateTextTokens(sessionSummary) + estimateToolTokens(tools)
}

// adjustCompactionStrategy shrinks the recent message budget so message tokens plus
// fixed overhead stay under the model soft limit.
func adjustCompactionStrategy(profile *ModelContextProfile, baseSystem, sessionSummary string, tools []provider.ToolDefinition) CompactionStrategy {
	if profile == nil {
		return CompactionStrategy{}
	}
	profile.ensureTierDefaults()
	strategy := profile.Strategy()
	overhead := estimateFixedOverhead(baseSystem, sessionSummary, tools)
	remaining := profile.SoftLimitTokens - overhead
	if remaining < 2048 {
		remaining = 2048
	}
	if strategy.RecentBudgetTokens > remaining {
		strategy.RecentBudgetTokens = remaining
	}
	recentCap := int(float64(remaining) * 0.55)
	if strategy.RecentBudgetTokens > recentCap {
		strategy.RecentBudgetTokens = recentCap
	}
	if strategy.RecentBudgetTokens < 1536 {
		strategy.RecentBudgetTokens = 1536
	}
	if strategy.MaxSummaryChars > MaxSessionSummaryChars {
		strategy.MaxSummaryChars = MaxSessionSummaryChars
	}

	// Adjust tier thresholds by subtracting fixed overhead so the comparison
	// is against message-only tokens (consistent with how tokensAfterPreCompress
	// is computed in PlanContext).
	if overhead > 0 {
		strategy.TierToolCompressTokens = max(0, strategy.TierToolCompressTokens-overhead)
		strategy.TierSummaryTokens = max(0, strategy.TierSummaryTokens-overhead)
		strategy.TierForceCompressTokens = max(0, strategy.TierForceCompressTokens-overhead)
		strategy.ForceCompressTargetTokens = max(0, strategy.ForceCompressTargetTokens-overhead)
	}

	return strategy
}

// EstimateCacheablePrefixTokens returns tokens eligible for provider prompt cache (L0 only).
// L1 SessionSummary, tools, and conversation messages are not marked cache_control.
func EstimateCacheablePrefixTokens(baseSystem string) int {
	return estimateTextTokens(baseSystem)
}

// EstimateCompactionRatio returns approximate message and token reduction ratios (0-1).
func EstimateCompactionRatio(before, after int) float64 {
	if before <= 0 || after >= before {
		return 0
	}
	return float64(before-after) / float64(before)
}
