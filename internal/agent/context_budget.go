package agent

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"  // register gif decoder for decodeImageSize
	_ "image/jpeg" // register jpeg decoder for decodeImageSize
	_ "image/png"  // register png decoder for decodeImageSize
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// ModelContextProfile describes context limits for the active chat model.
type ModelContextProfile struct {
	ModelID              string
	ProviderID           string
	ContextWindowTokens  int
	ContextWindowSource  string
	ReservedOutputTokens int
	ReservedToolTokens   int
	SoftLimitTokens      int
	HardLimitTokens      int
	RecentBudgetTokens   int
	MaxSummaryChars      int
	MaxSummarySections   int
	UseLLMSummary        bool
	SummarizerModelID    string

	// Tiered thresholds are derived from ContextWindowTokens. For a 1M
	// window they resolve to 300K/500K/700K with a 200K force target.
	TierToolCompressTokens    int
	TierSummaryTokens         int
	TierForceCompressTokens   int
	ForceCompressTargetTokens int

	// Capacity-scaled tool / summary knobs.
	ToolKeepExchanges         int
	ToolReadKeepWindow        int
	ToolMaxUncompressedBytes  int
	ToolResultTokenBudget     int
	PruneProtectToolTokens    int
	PruneMinimumReclaimTokens int
	ProtectRecentUserTurns    int
}

// ensureTierDefaults derives tier thresholds from the declared model window.
// Small windows below MinManagedContextWindow use a tighter ratio ladder so
// proactive compaction still acts as a safety net (tool pruning + hard floor)
// instead of being disabled entirely.
func (p *ModelContextProfile) ensureTierDefaults() {
	window := p.ContextWindowTokens
	if window <= 0 {
		window = provider.DefaultContextWindowTokens
	}
	toolR, summaryR, forceR, targetR := tierRatiosForWindow(window)
	if p.TierToolCompressTokens == 0 {
		p.TierToolCompressTokens = int(float64(window) * toolR)
	}
	if p.TierSummaryTokens == 0 {
		p.TierSummaryTokens = int(float64(window) * summaryR)
	}
	if p.TierForceCompressTokens == 0 {
		p.TierForceCompressTokens = int(float64(window) * forceR)
	}
	if p.ForceCompressTargetTokens == 0 {
		p.ForceCompressTargetTokens = int(float64(window) * targetR)
	}
	applyCapacityDefaults(p, window)
}

// applyCapacityDefaults fills Tool/L1 knobs from the context window size.
func applyCapacityDefaults(p *ModelContextProfile, window int) {
	if p.ProtectRecentUserTurns == 0 {
		p.ProtectRecentUserTurns = 2
	}
	switch {
	case window > 1_000_000:
		if p.ToolKeepExchanges == 0 {
			p.ToolKeepExchanges = 12
		}
		if p.ToolReadKeepWindow == 0 {
			p.ToolReadKeepWindow = 12
		}
		if p.ToolResultTokenBudget == 0 {
			p.ToolResultTokenBudget = 240_000
		}
		if p.MaxSummaryChars == 0 {
			p.MaxSummaryChars = 48_000
		}
		if p.ToolMaxUncompressedBytes == 0 {
			p.ToolMaxUncompressedBytes = 24 * 1024
		}
		if p.PruneProtectToolTokens == 0 {
			p.PruneProtectToolTokens = 80_000
		}
		if p.PruneMinimumReclaimTokens == 0 {
			p.PruneMinimumReclaimTokens = 20_000
		}
	case window >= 1_000_000:
		if p.ToolKeepExchanges == 0 {
			p.ToolKeepExchanges = 8
		}
		if p.ToolReadKeepWindow == 0 {
			p.ToolReadKeepWindow = 8
		}
		if p.ToolResultTokenBudget == 0 {
			p.ToolResultTokenBudget = 160_000
		}
		if p.MaxSummaryChars == 0 {
			p.MaxSummaryChars = 40_000
		}
		if p.ToolMaxUncompressedBytes == 0 {
			p.ToolMaxUncompressedBytes = 20 * 1024
		}
		if p.PruneProtectToolTokens == 0 {
			p.PruneProtectToolTokens = 60_000
		}
		if p.PruneMinimumReclaimTokens == 0 {
			p.PruneMinimumReclaimTokens = 20_000
		}
	case window >= 512_000:
		if p.ToolKeepExchanges == 0 {
			p.ToolKeepExchanges = 6
		}
		if p.ToolReadKeepWindow == 0 {
			p.ToolReadKeepWindow = 6
		}
		if p.ToolResultTokenBudget == 0 {
			p.ToolResultTokenBudget = 80_000
		}
		if p.MaxSummaryChars == 0 {
			p.MaxSummaryChars = 24_000
		}
		if p.ToolMaxUncompressedBytes == 0 {
			p.ToolMaxUncompressedBytes = 16 * 1024
		}
		if p.PruneProtectToolTokens == 0 {
			p.PruneProtectToolTokens = 40_000
		}
		if p.PruneMinimumReclaimTokens == 0 {
			p.PruneMinimumReclaimTokens = 15_000
		}
	case window >= 256_000:
		if p.ToolKeepExchanges == 0 {
			p.ToolKeepExchanges = 5
		}
		if p.ToolReadKeepWindow == 0 {
			p.ToolReadKeepWindow = 5
		}
		if p.ToolResultTokenBudget == 0 {
			p.ToolResultTokenBudget = 40_000
		}
		if p.MaxSummaryChars == 0 {
			p.MaxSummaryChars = 16_000
		}
		if p.ToolMaxUncompressedBytes == 0 {
			p.ToolMaxUncompressedBytes = 14 * 1024
		}
		if p.PruneProtectToolTokens == 0 {
			p.PruneProtectToolTokens = 30_000
		}
		if p.PruneMinimumReclaimTokens == 0 {
			p.PruneMinimumReclaimTokens = 12_000
		}
	case window >= 128_000:
		if p.ToolKeepExchanges == 0 {
			p.ToolKeepExchanges = 4
		}
		if p.ToolReadKeepWindow == 0 {
			p.ToolReadKeepWindow = 4
		}
		if p.ToolResultTokenBudget == 0 {
			p.ToolResultTokenBudget = 20_000
		}
		if p.MaxSummaryChars == 0 {
			p.MaxSummaryChars = 10_000
		}
		if p.ToolMaxUncompressedBytes == 0 {
			p.ToolMaxUncompressedBytes = 12 * 1024
		}
		if p.PruneProtectToolTokens == 0 {
			p.PruneProtectToolTokens = 20_000
		}
		if p.PruneMinimumReclaimTokens == 0 {
			p.PruneMinimumReclaimTokens = 10_000
		}
	default: // 64K and nearby
		if p.ToolKeepExchanges == 0 {
			p.ToolKeepExchanges = 3
		}
		if p.ToolReadKeepWindow == 0 {
			p.ToolReadKeepWindow = 3
		}
		if p.ToolResultTokenBudget == 0 {
			p.ToolResultTokenBudget = 8_000
		}
		if p.MaxSummaryChars == 0 {
			p.MaxSummaryChars = 6_000
		}
		if p.ToolMaxUncompressedBytes == 0 {
			p.ToolMaxUncompressedBytes = 8 * 1024
		}
		if p.PruneProtectToolTokens == 0 {
			p.PruneProtectToolTokens = 12_000
		}
		if p.PruneMinimumReclaimTokens == 0 {
			p.PruneMinimumReclaimTokens = 6_000
		}
	}
	if p.MaxSummarySections == 0 {
		p.MaxSummarySections = MaxSummarySections
	}
}

// CompactionStrategy is derived from ModelContextProfile for a compaction pass.
type CompactionStrategy struct {
	RecentBudgetTokens int
	MaxSummaryChars    int
	MaxSummarySections int
	UseLLMSummary      bool
	SummarizerModelID  string

	TierToolCompressTokens    int
	TierSummaryTokens         int
	TierForceCompressTokens   int
	ForceCompressTargetTokens int

	ToolKeepExchanges         int
	ToolReadKeepWindow        int
	ToolMaxUncompressedBytes  int
	ToolResultTokenBudget     int
	PruneProtectToolTokens    int
	PruneMinimumReclaimTokens int
	ProtectRecentUserTurns    int
}

const (
	defaultOutputReserve = 8192
	defaultToolReserve   = 4096

	// Default tier ratios for ≥512K windows (and 64K band).
	TierToolCompressRatio    = 0.30
	TierSummaryRatio         = 0.50
	TierForceCompressRatio   = 0.70
	ForceCompressTargetRatio = 0.20

	// Elevated ratios for 128K / 256K: trigger later so mid-size windows
	// keep more working context before proactive compaction, and cut deeper
	// per pass (smaller recent budget / force target) so the growth interval
	// between two compactions is roughly doubled — fewer compaction events
	// and fewer KV cache resets per session.
	tierToolCompressRatioMid    = 0.60
	tierSummaryRatioMid         = 0.70
	tierForceCompressRatioMid   = 0.85
	forceCompressTargetRatioMid = 0.20

	// Share of input budget kept verbatim after a compaction pass.
	recentBudgetRatioDefault = 0.35
	recentBudgetRatioMid     = 0.28

	// Small-window ladder (< MinManagedContextWindow): pruning starts early
	// and the hard floor sits close to the window so long turns degrade
	// gracefully (tool pruning, then hard truncation) instead of hitting a
	// wall with no proactive compaction at all.
	tierToolCompressRatioSmall    = 0.55
	tierSummaryRatioSmall         = 0.80
	tierForceCompressRatioSmall   = 0.92
	forceCompressTargetRatioSmall = 0.50
)

// tierRatiosForWindow returns tool/summary/force/target ratios for W.
// 128K–511K use elevated mid-window ratios (trigger later, cut deeper);
// ≥512K (and 64K–127K) use defaults; below MinManagedContextWindow the
// small-window ladder applies.
func tierRatiosForWindow(window int) (tool, summary, force, target float64) {
	switch {
	case window < provider.MinManagedContextWindow:
		return tierToolCompressRatioSmall, tierSummaryRatioSmall, tierForceCompressRatioSmall, forceCompressTargetRatioSmall
	case window >= 128_000 && window < 512_000:
		return tierToolCompressRatioMid, tierSummaryRatioMid, tierForceCompressRatioMid, forceCompressTargetRatioMid
	default:
		return TierToolCompressRatio, TierSummaryRatio, TierForceCompressRatio, ForceCompressTargetRatio
	}
}

// recentBudgetRatioForWindow returns the share of input budget kept verbatim
// after compaction. The 128K–511K band cuts deeper so the next compaction is
// pushed further out.
func recentBudgetRatioForWindow(window int) float64 {
	if window >= 128_000 && window < 512_000 {
		return recentBudgetRatioMid
	}
	return recentBudgetRatioDefault
}

// MinManagedContextWindow re-exports the provider constant for agent callers.
const MinManagedContextWindow = provider.MinManagedContextWindow

// ResolveContextProfile returns token budgets for modelID using registry metadata
// and provider-aware heuristics when catalog data is missing.
func ResolveContextProfile(registry *provider.Registry, modelID string, p provider.Provider) *ModelContextProfile {
	return ResolveContextProfileWithOverride(registry, modelID, p, 0)
}

// ResolveContextProfileWithOverride applies an optional user override window.
func ResolveContextProfileWithOverride(registry *provider.Registry, modelID string, p provider.Provider, overrideTokens int) *ModelContextProfile {
	profile := &ModelContextProfile{
		ModelID:              modelID,
		ReservedOutputTokens: defaultOutputReserve,
		ReservedToolTokens:   defaultToolReserve,
		UseLLMSummary:        true,
	}

	providerMeta := 0
	catalogExact := provider.CatalogExactContextWindow(modelID)
	if p != nil {
		profile.ProviderID = p.ID()
		for _, m := range p.Models() {
			if m.ID == modelID {
				if m.ContextWindowTokens > 0 {
					providerMeta = m.ContextWindowTokens
					if m.ContextWindowSource != "" {
						profile.ContextWindowSource = m.ContextWindowSource
					}
				}
				profile.ProviderID = m.ProviderID
				break
			}
		}
	}

	res := provider.ResolveContextWindow(provider.ResolveContextWindowInput{
		ModelID:      modelID,
		ProviderID:   profile.ProviderID,
		Override:     overrideTokens,
		ProviderMeta: providerMeta,
		CatalogExact: catalogExact,
	})
	profile.ContextWindowTokens = res.Tokens
	if overrideTokens > 0 {
		profile.ContextWindowSource = provider.ContextWindowSourceOverride
	} else if profile.ContextWindowSource == "" {
		profile.ContextWindowSource = res.Source
	}

	inputBudget := profile.ContextWindowTokens - profile.ReservedOutputTokens - profile.ReservedToolTokens
	if inputBudget < 4096 {
		inputBudget = 4096
	}

	profile.SoftLimitTokens = int(float64(inputBudget) * 0.75)
	profile.HardLimitTokens = int(float64(inputBudget) * 0.90)
	profile.RecentBudgetTokens = int(float64(inputBudget) * recentBudgetRatioForWindow(profile.ContextWindowTokens))
	if profile.RecentBudgetTokens < 2048 {
		profile.RecentBudgetTokens = 2048
	}

	profile.ensureTierDefaults()

	profile.SummarizerModelID = selectSummarizerModel(profile.ProviderID, modelID)
	// Fall back to the chat model if the selected summarizer cannot be resolved
	// (prevents silent downgrade to hard truncation for non-OpenAI openai_compat providers).
	if profile.SummarizerModelID != modelID {
		if registry == nil || registry.ResolveProvider(profile.SummarizerModelID) == nil {
			profile.SummarizerModelID = modelID
		}
	}
	if profile.ContextWindowTokens <= 16000 {
		profile.UseLLMSummary = false
		profile.RecentBudgetTokens = inputBudget / 3
	}

	return profile
}

func (p *ModelContextProfile) Strategy() CompactionStrategy {
	p.ensureTierDefaults()
	return CompactionStrategy{
		RecentBudgetTokens: p.RecentBudgetTokens,
		MaxSummaryChars:    p.MaxSummaryChars,
		MaxSummarySections: p.MaxSummarySections,
		UseLLMSummary:      p.UseLLMSummary,
		SummarizerModelID:  p.SummarizerModelID,

		TierToolCompressTokens:    p.TierToolCompressTokens,
		TierSummaryTokens:         p.TierSummaryTokens,
		TierForceCompressTokens:   p.TierForceCompressTokens,
		ForceCompressTargetTokens: p.ForceCompressTargetTokens,

		ToolKeepExchanges:         p.ToolKeepExchanges,
		ToolReadKeepWindow:        p.ToolReadKeepWindow,
		ToolMaxUncompressedBytes:  p.ToolMaxUncompressedBytes,
		ToolResultTokenBudget:     p.ToolResultTokenBudget,
		PruneProtectToolTokens:    p.PruneProtectToolTokens,
		PruneMinimumReclaimTokens: p.PruneMinimumReclaimTokens,
		ProtectRecentUserTurns:    p.ProtectRecentUserTurns,
	}
}

// ToolCompressionConfigForProfile builds tool compression knobs from profile.
func ToolCompressionConfigForProfile(profile *ModelContextProfile) ToolCompressionConfig {
	if profile == nil {
		return MemoryToolCompressionConfig()
	}
	profile.ensureTierDefaults()
	cfg := ToolCompressionConfig{
		WriteToolCompress:          true,
		ReadKeepWindow:             profile.ToolReadKeepWindow,
		MaxUncompressedReadBytes:   profile.ToolMaxUncompressedBytes,
		TotalToolResultTokenBudget: profile.ToolResultTokenBudget,
		WriteToolSummaryMaxBytes:   200,
		ToolWindowKeep:             profile.ToolReadKeepWindow,
	}
	return applyToolCompressionEnv(cfg)
}

func selectSummarizerModel(providerID, chatModelID string) string {
	id := strings.ToLower(chatModelID)
	switch providerID {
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

// summarizerModelOverride returns the summarizer model explicitly chosen in
// settings (empty string = automatic). The chosen model must be resolvable by
// the registry; otherwise it is ignored and callers fall back to the heuristic
// selectSummarizerModel.
func (lr *LoopRunner) summarizerModelOverride() string {
	if lr.GlobalDB == nil {
		return ""
	}
	cfg, err := session.GetSummarizerConfig(lr.GlobalDB)
	if err != nil || cfg == nil {
		return ""
	}
	id := strings.TrimSpace(cfg.ModelID)
	if id == "" {
		return ""
	}
	if lr.Registry == nil || lr.Registry.ResolveProvider(id) == nil {
		return ""
	}
	return id
}

// estimateTextTokens approximates input tokens for a string using a
// per-script character heuristic (no BPE vocabulary embedded). It deliberately
// avoids tokenizer dependencies: estimation must never block or fail a turn,
// and GlobalTokenCalibrator absorbs the residual bias against real usage.
func estimateTextTokens(s string) int {
	if s == "" {
		return 0
	}
	ascii := 0
	cjk := 0
	other := 0
	for _, r := range s {
		switch {
		case r <= unicode.MaxASCII:
			ascii++
		case unicode.Is(unicode.Han, r) ||
			unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) ||
			unicode.Is(unicode.Hangul, r):
			cjk++
		default:
			other++
		}
	}
	return (ascii+3)/4 + int(float64(cjk)*1.2) + int(float64(other)*0.8) + 1
}

func estimateMessageTokens(m provider.ModelMessage) int {
	tokens := estimateTextTokens(m.Role) + estimateTextTokens(m.Name) + estimateTextTokens(m.ToolCallID)
	if m.Content != nil {
		tokens += estimateTextTokens(string(m.Content))
	}
	if m.ToolCalls != nil {
		tokens += estimateTextTokens(string(m.ToolCalls))
	}
	if m.Reasoning != "" {
		tokens += estimateTextTokens(m.Reasoning)
	}
	for _, img := range m.Images {
		tokens += estimateImageTokens(img.Data)
	}
	return tokens
}

// Image token estimation follows the common vision pricing shape (OpenAI
// high-detail style): a flat per-image overhead plus roughly one token per
// 750 pixels. The old heuristic divided the base64 payload length by 4 as if
// it were text — a 3 MB photo scored ~750k "tokens" against real billing of a
// few thousand, poisoning the tier ladder (compaction fired every step) and
// the GlobalTokenCalibrator (clamped to its floor). Size is read from the
// image header; unreadable payloads fall back to a conservative constant.
const (
	estimateImageBaseTokens   = 85
	estimateImagePixelsPerTok = 750
	estimateImageFallback     = 1024
)

// estimateImageTokens approximates provider input tokens for one image
// carried as base64 (provider.MessageImage.Data / session.FilePartData.Data).
func estimateImageTokens(base64Data string) int {
	w, h := decodeImageSize(base64Data)
	if w <= 0 || h <= 0 {
		return estimateImageBaseTokens + estimateImageFallback
	}
	return estimateImageBaseTokens + (w*h+estimateImagePixelsPerTok-1)/estimateImagePixelsPerTok
}

// decodeImageSize reads width/height from a base64-encoded image header
// without decoding pixel data. Returns 0,0 for anything unparseable.
func decodeImageSize(base64Data string) (int, int) {
	if base64Data == "" {
		return 0, 0
	}
	// Only the first few KB can hold a header; cap the decode work so huge
	// payloads stay O(1) here. Truncation makes DecodeString return the
	// partial bytes together with a corrupt-input error — the prefix is all
	// we need, so partial output is fine as long as it is non-empty.
	in := base64Data
	if len(in) > 16*1024 {
		in = in[:16*1024]
	}
	raw, _ := base64.StdEncoding.DecodeString(in)
	if len(raw) == 0 {
		return 0, 0
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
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
	maxSummary := MaxSessionSummaryChars
	if profile.MaxSummaryChars > 0 && profile.MaxSummaryChars < maxSummary {
		maxSummary = profile.MaxSummaryChars
	}
	if strategy.MaxSummaryChars > maxSummary {
		strategy.MaxSummaryChars = maxSummary
	}

	return strategy
}

// EstimateCacheablePrefixTokens returns tokens eligible for provider prompt cache (L0 only).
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

// DetectCompactionTier returns which tier the full-request token count falls into.
// 0 = none, 1 = tool prune, 2 = summary, 3 = force.
func DetectCompactionTier(tokens int, strategy CompactionStrategy) int {
	switch {
	case tokens < strategy.TierToolCompressTokens:
		return 0
	case tokens < strategy.TierSummaryTokens:
		return 1
	case tokens < strategy.TierForceCompressTokens:
		return 2
	default:
		return 3
	}
}

// Context-length overflow error markers seen across OpenAI-compatible
// gateways (OpenAI, Anthropic-style, vLLM, llama.cpp, …).
var ctxLenErrMarkers = []string{
	"context_length_exceeded",
	"maximum context length",
	"context length exceeded",
	"context window",
	"prompt is too long",
	"input is too long",
	"request too large",
	"too many tokens",
	"please reduce the length",
}

// ctxLenLimitRe pulls the provider-declared window limit out of the error
// text (e.g. "maximum context length is 32768 tokens"). It only matches
// numbers near "context"/"maximum" so the "your messages resulted in N
// tokens" figure is never mistaken for the limit.
var ctxLenLimitRe = regexp.MustCompile(`(?:maximum|context)[^\d]{0,40}?(\d{4,9})`)

// MatchContextLengthError reports whether errText indicates the request
// exceeded the model's context window. When the provider states its limit it
// is returned as well; limit == 0 means the overflow is known but the limit
// was not parseable (or looked implausible).
func MatchContextLengthError(errText string) (limit int, ok bool) {
	lower := strings.ToLower(errText)
	matched := false
	for _, m := range ctxLenErrMarkers {
		if strings.Contains(lower, m) {
			matched = true
			break
		}
	}
	if !matched {
		return 0, false
	}
	if loc := ctxLenLimitRe.FindStringSubmatch(lower); len(loc) == 2 {
		if n, err := strconv.Atoi(loc[1]); err == nil && n >= 4096 && n <= 10_000_000 {
			return n, true
		}
	}
	return 0, true
}

// learnedWindowStore remembers provider-reported context-window limits
// observed from 400 overflow errors so later loops shrink before sending.
// The smallest observed limit wins; callers still honor smaller user
// preference overrides.
type learnedWindowStore struct {
	mu sync.Mutex
	m  map[string]int
}

// LearnedContextLimits is the process-wide store of observed hard limits.
var LearnedContextLimits = &learnedWindowStore{m: map[string]int{}}

// Observe records a hard upper bound for modelID (ignores non-positive).
func (s *learnedWindowStore) Observe(modelID string, limit int) {
	if s == nil || modelID == "" || limit <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.m[modelID]; !ok || limit < old {
		s.m[modelID] = limit
	}
}

// Get returns the smallest observed limit for modelID, or 0 when none.
func (s *learnedWindowStore) Get(modelID string) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[modelID]
}
