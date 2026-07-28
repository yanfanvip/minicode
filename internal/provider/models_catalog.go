package provider

import "strings"

// =============================================================================
// MODEL CATALOG
// =============================================================================
//
// This file is the single place to add, remove, or update models for Anthropic
// and OpenAI. No other file needs to change.
//
// HOW TO ADD A MODEL
//   1. Find the right provider section below (AnthropicModels / OpenAIModels).
//   2. Append a CatalogModel entry.
//   3. Set ActiveByDefault: true only for broadly-useful, stable models.
//      Keep the active-by-default list small — users can enable others in settings.
//   4. For cross-provider / OpenRouter / 国产云 API IDs, also add an entry to
//      WellKnownModels in well_known_models.go so context windows resolve when
//      switching models without live Provider metadata.
//
// HOW TO RETIRE A MODEL
//   Remove or comment out the entry. Existing user preferences referencing the
//   old ID are ignored gracefully (the model simply won't appear in the list).
//
// FIELDS
//   ID              — exact model ID sent to the API
//   Name            — human-readable label shown in the UI
//   ActiveByDefault — whether the model is enabled without any user action
//   InputPricePerM  — USD per 1M input tokens (0 = unknown/free)
//   OutputPricePerM — USD per 1M output tokens (0 = unknown/free)
//
// =============================================================================

// CatalogModel is a statically-known model for a provider that does not expose
// a live /v1/models discovery endpoint.
type CatalogModel struct {
	ID                  string
	Name                string
	ActiveByDefault     bool
	InputPricePerM      float64 // USD per 1M input tokens (0 = unknown)
	OutputPricePerM     float64 // USD per 1M output tokens (0 = unknown)
	SupportsImages      bool    // whether the model accepts image input
	ContextWindowTokens int     // model context window (0 = infer at runtime)
}

// DefaultContextWindowForModel returns a conservative context window for a catalog model ID.
func DefaultContextWindowForModel(modelID string) int {
	id := strings.ToLower(modelID)
	// Prefer exact/normalized well-known entries before family heuristics.
	if n := LookupWellKnownContextWindow(id); n > 0 {
		return n
	}
	// Embedded size hints in the ID (e.g. moonshot-v1-128k, foo-1m).
	if n := parseEmbeddedContextHint(id); n > 0 {
		return n
	}
	switch {
	// ── Anthropic ──────────────────────────────────────────────────────────
	case strings.Contains(id, "claude"):
		if strings.Contains(id, "1m") || strings.Contains(id, "1000k") {
			return 1000000
		}
		return 200000
	// ── OpenAI GPT-4.1 family (1M context) ────────────────────────────────
	case strings.Contains(id, "gpt-4.1"):
		return 1000000
	// ── OpenAI GPT-5 family ───────────────────────────────────────────────
	case strings.Contains(id, "gpt-5"):
		return 256000
	// ── OpenAI GPT-4o / GPT-4 Turbo ───────────────────────────────────────
	case strings.Contains(id, "gpt-4o"), strings.Contains(id, "gpt-4-turbo"):
		return 128000
	// ── OpenAI reasoning models ────────────────────────────────────────────
	case strings.HasPrefix(id, "o4") || strings.Contains(id, "/o4"):
		return 200000
	case strings.HasPrefix(id, "o3") || strings.Contains(id, "/o3"):
		if strings.Contains(id, "mini") {
			return 128000
		}
		return 200000
	case strings.HasPrefix(id, "o1") || strings.Contains(id, "/o1"):
		if strings.Contains(id, "mini") {
			return 128000
		}
		return 200000
	// ── Google Gemini ─────────────────────────────────────────────────────
	case strings.Contains(id, "gemini-1.5-pro"):
		return 2000000
	case strings.Contains(id, "gemini"):
		return 1000000
	// ── xAI Grok ──────────────────────────────────────────────────────────
	case strings.Contains(id, "grok-4-fast"):
		return 2000000
	case strings.Contains(id, "grok-4"):
		return 256000
	case strings.Contains(id, "grok-3"):
		return 131072
	case strings.Contains(id, "grok"):
		return 128000
	// ── DeepSeek ───────────────────────────────────────────────────────────
	case strings.Contains(id, "deepseek-v4"):
		return 1000000
	case strings.Contains(id, "deepseek"):
		return 128000
	// ── Qwen (阿里通义) ─────────────────────────────────────────────────
	case strings.Contains(id, "qwen3.5-plus") || strings.Contains(id, "qwen3.5-flash") || strings.Contains(id, "qwen-long"):
		return 1000000
	case strings.Contains(id, "qwen3-max") || strings.Contains(id, "qwen3-coder"):
		return 256000
	case strings.Contains(id, "qwen"):
		return 128000
	// ── Kimi / Moonshot ─────────────────────────────────────────────────
	case strings.Contains(id, "kimi") || strings.Contains(id, "moonshot"):
		return 256000
	// ── GLM (智谱) ─────────────────────────────────────────────────────
	case strings.Contains(id, "glm-5.2"):
		return 1000000
	case strings.Contains(id, "glm-5"):
		return 198000
	case strings.Contains(id, "glm"):
		return 128000
	// ── MiniMax ─────────────────────────────────────────────────────────
	case strings.Contains(id, "minimax") || strings.Contains(id, "abab"):
		if strings.Contains(id, "m1") {
			return 1000000
		}
		return 192000
	// ── MiMo (小米) ────────────────────────────────────────────────────
	case strings.Contains(id, "mimo"):
		return 1000000
	// ── Doubao / Seed (字节) ───────────────────────────────────────────
	case strings.Contains(id, "doubao") || strings.Contains(id, "seed"):
		if strings.Contains(id, "256k") {
			return 256000
		}
		if strings.Contains(id, "32k") {
			return 32000
		}
		return 256000
	// ── ERNIE / 文心 (百度) ────────────────────────────────────────────
	case strings.Contains(id, "ernie"):
		if strings.Contains(id, "5") {
			return 256000
		}
		return 128000
	// ── Hunyuan / 混元 (腾讯) ──────────────────────────────────────────
	case strings.Contains(id, "hunyuan"):
		if strings.Contains(id, "long") || strings.Contains(id, "256") {
			return 256000
		}
		return 128000
	// ── SenseNova (商汤) ───────────────────────────────────────────────
	case strings.Contains(id, "sensenova") || strings.Contains(id, "sensechat") || strings.Contains(id, "sense"):
		return 128000
	// ── InternLM ───────────────────────────────────────────────────────
	case strings.Contains(id, "internlm2.5-20b"):
		return 1000000
	case strings.Contains(id, "internlm"):
		return 32000
	// ── Yi (零一万物) ──────────────────────────────────────────────────
	case strings.Contains(id, "yi-large") || strings.Contains(id, "yi-lightning"):
		return 32000
	case strings.Contains(id, "yi-"):
		return 16000
	// ── Baichuan / 百川 ────────────────────────────────────────────────
	case strings.Contains(id, "baichuan"):
		return 32000
	// ── Pangu / 盘古 (华为) ────────────────────────────────────────────
	case strings.Contains(id, "pangu"):
		return 32000
	// ── Spark / 星火 (科大讯飞) ────────────────────────────────────────
	case strings.Contains(id, "spark") || strings.Contains(id, "generalv"):
		return 128000
	// ── Meta Llama ────────────────────────────────────────────────────────
	case strings.Contains(id, "llama-4-scout") || strings.Contains(id, "llama4-scout"):
		return 10000000
	case strings.Contains(id, "llama-4-maverick") || strings.Contains(id, "llama4-maverick"):
		return 1000000
	case strings.Contains(id, "llama"):
		return 128000
	// ── Mistral ───────────────────────────────────────────────────────────
	case strings.Contains(id, "mistral-large-3"):
		return 256000
	case strings.Contains(id, "mistral-large") || strings.Contains(id, "pixtral") || strings.Contains(id, "mistral-medium"):
		return 128000
	case strings.Contains(id, "codestral") || strings.Contains(id, "mistral"):
		return 32000
	// ── Cohere ────────────────────────────────────────────────────────────
	case strings.Contains(id, "command-a"):
		return 256000
	case strings.Contains(id, "command-r"):
		return 128000
	// ── Amazon Nova ───────────────────────────────────────────────────────
	case strings.Contains(id, "nova-pro") || strings.Contains(id, "nova-lite"):
		return 300000
	case strings.Contains(id, "nova-micro"):
		return 128000
	// ── StepFun ───────────────────────────────────────────────────────────
	case strings.Contains(id, "step-1-256k"):
		return 256000
	case strings.Contains(id, "step-1-128k"):
		return 128000
	case strings.Contains(id, "step"):
		return 128000
	default:
		return 128000
	}
}

// AnthropicModels is the authoritative list of Anthropic models.
// Maintained by contributors — see file header for instructions.
// All listed Claude models are multimodal and accept image input.
var AnthropicModels = []CatalogModel{
	// ── Claude 4 family ──────────────────────────────────────────────────────
	{ID: "claude-opus-4-7", Name: "Claude Opus 4.7", ActiveByDefault: true, InputPricePerM: 15, OutputPricePerM: 75, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "claude-opus-4-6", Name: "Claude Opus 4.6", ActiveByDefault: true, InputPricePerM: 15, OutputPricePerM: 75, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6", ActiveByDefault: true, InputPricePerM: 3, OutputPricePerM: 15, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "claude-haiku-4-5-20251001", Name: "Claude Haiku 4.5", ActiveByDefault: true, InputPricePerM: 0.80, OutputPricePerM: 4, SupportsImages: true, ContextWindowTokens: 200000},

	// ── Claude 4 intermediate releases ───────────────────────────────────────
	{ID: "claude-opus-4-5-20251101", Name: "Claude Opus 4.5", ActiveByDefault: false, InputPricePerM: 15, OutputPricePerM: 75, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "claude-opus-4-1-20250805", Name: "Claude Opus 4.1", ActiveByDefault: false, InputPricePerM: 15, OutputPricePerM: 75, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "claude-sonnet-4-5-20250929", Name: "Claude Sonnet 4.5", ActiveByDefault: false, InputPricePerM: 3, OutputPricePerM: 15, SupportsImages: true, ContextWindowTokens: 200000},

	// ── Claude 4 (older releases) ────────────────────────────────────────────
	{ID: "claude-opus-4-20250514", Name: "Claude Opus 4", ActiveByDefault: false, InputPricePerM: 15, OutputPricePerM: 75, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "claude-sonnet-4-20250514", Name: "Claude Sonnet 4", ActiveByDefault: false, InputPricePerM: 3, OutputPricePerM: 15, SupportsImages: true, ContextWindowTokens: 200000},
}

// OpenAIModels is the authoritative list of OpenAI models.
// Maintained by contributors — see file header for instructions.
// SupportsImages marks multimodal models. The o*-mini reasoning models are
// text-only; the GPT-4o/4.1/5 families and o1/o3/o4-mini accept images.
var OpenAIModels = []CatalogModel{
	// ── GPT-5 family (256K context) ───────────────────────────────────────
	{ID: "gpt-5", Name: "GPT-5", ActiveByDefault: true, InputPricePerM: 10, OutputPricePerM: 30, SupportsImages: true, ContextWindowTokens: 256000},
	{ID: "gpt-5-mini", Name: "GPT-5 Mini", ActiveByDefault: true, InputPricePerM: 1.50, OutputPricePerM: 6, SupportsImages: true, ContextWindowTokens: 256000},
	{ID: "gpt-5-nano", Name: "GPT-5 Nano", ActiveByDefault: false, InputPricePerM: 0.10, OutputPricePerM: 0.40, SupportsImages: true, ContextWindowTokens: 256000},

	// ── GPT-4.1 family (1M context) ───────────────────────────────────────
	{ID: "gpt-4.1", Name: "GPT-4.1", ActiveByDefault: true, InputPricePerM: 2, OutputPricePerM: 8, SupportsImages: true, ContextWindowTokens: 1000000},
	{ID: "gpt-4.1-mini", Name: "GPT-4.1 Mini", ActiveByDefault: true, InputPricePerM: 0.40, OutputPricePerM: 1.60, SupportsImages: true, ContextWindowTokens: 1000000},
	{ID: "gpt-4.1-nano", Name: "GPT-4.1 Nano", ActiveByDefault: false, InputPricePerM: 0.10, OutputPricePerM: 0.40, SupportsImages: true, ContextWindowTokens: 1000000},

	// ── GPT-4o family (128K context) ─────────────────────────────────────
	{ID: "gpt-4o", Name: "GPT-4o", ActiveByDefault: false, InputPricePerM: 2.50, OutputPricePerM: 10, SupportsImages: true, ContextWindowTokens: 128000},
	{ID: "gpt-4o-mini", Name: "GPT-4o Mini", ActiveByDefault: false, InputPricePerM: 0.15, OutputPricePerM: 0.60, SupportsImages: true, ContextWindowTokens: 128000},

	// ── Reasoning ────────────────────────────────────────────────────────────
	{ID: "o4-mini", Name: "o4 Mini", ActiveByDefault: true, InputPricePerM: 1.10, OutputPricePerM: 4.40, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "o3", Name: "o3", ActiveByDefault: true, InputPricePerM: 10, OutputPricePerM: 40, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "o3-mini", Name: "o3 Mini", ActiveByDefault: false, InputPricePerM: 1.10, OutputPricePerM: 4.40, ContextWindowTokens: 128000},
	{ID: "o1", Name: "o1", ActiveByDefault: false, InputPricePerM: 15, OutputPricePerM: 60, SupportsImages: true, ContextWindowTokens: 200000},
	{ID: "o1-mini", Name: "o1 Mini", ActiveByDefault: false, InputPricePerM: 1.50, OutputPricePerM: 6, ContextWindowTokens: 128000},
}
