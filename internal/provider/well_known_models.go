package provider

import "strings"

// WellKnownModels is a cross-provider catalog of popular model IDs and their
// advertised context windows. Used when Provider live metadata is missing so
// model switching still resolves a usable window (source=catalog).
//
// IDs are stored in lowercase-normalized form (see normalizeModelCatalogID).
// Include both bare API IDs and common OpenRouter-style "vendor/model" IDs.
// Values are conservative advertised maxima; prefer Provider/override when available.
var WellKnownModels = []CatalogModel{
	// ── Anthropic (standard API = 200K; 1M is a separate tier/variant) ─────
	{ID: "claude-opus-4-7", Name: "Claude Opus 4.7", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "claude-opus-4-6", Name: "Claude Opus 4.6", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "claude-haiku-4-5", Name: "Claude Haiku 4.5", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "claude-haiku-4-5-20251001", Name: "Claude Haiku 4.5", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "anthropic/claude-sonnet-4.6", Name: "Claude Sonnet 4.6", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "anthropic/claude-opus-4.6", Name: "Claude Opus 4.6", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "anthropic/claude-opus-4.7", Name: "Claude Opus 4.7", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "anthropic/claude-haiku-4.5", Name: "Claude Haiku 4.5", ContextWindowTokens: 200000, SupportsImages: true},

	// ── OpenAI ────────────────────────────────────────────────────────────
	{ID: "gpt-5", Name: "GPT-5", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "gpt-5-mini", Name: "GPT-5 Mini", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "gpt-5-nano", Name: "GPT-5 Nano", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "gpt-5.1", Name: "GPT-5.1", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "gpt-5.2", Name: "GPT-5.2", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "gpt-4.1", Name: "GPT-4.1", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gpt-4.1-mini", Name: "GPT-4.1 Mini", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gpt-4.1-nano", Name: "GPT-4.1 Nano", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gpt-4o", Name: "GPT-4o", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "gpt-4o-mini", Name: "GPT-4o Mini", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "gpt-4-turbo", Name: "GPT-4 Turbo", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "o4-mini", Name: "o4 Mini", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "o3", Name: "o3", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "o3-mini", Name: "o3 Mini", ContextWindowTokens: 128000},
	{ID: "o1", Name: "o1", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "o1-mini", Name: "o1 Mini", ContextWindowTokens: 128000},
	{ID: "o1-pro", Name: "o1 Pro", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "openai/gpt-4o", Name: "GPT-4o", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "openai/gpt-4.1", Name: "GPT-4.1", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "openai/gpt-5", Name: "GPT-5", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "openai/o4-mini", Name: "o4 Mini", ContextWindowTokens: 200000, SupportsImages: true},
	{ID: "openai/o3", Name: "o3", ContextWindowTokens: 200000, SupportsImages: true},

	// ── Google Gemini ─────────────────────────────────────────────────────
	{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gemini-2.5-flash-lite", Name: "Gemini 2.5 Flash Lite", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gemini-2.0-pro", Name: "Gemini 2.0 Pro", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "gemini-1.5-pro", Name: "Gemini 1.5 Pro", ContextWindowTokens: 2000000, SupportsImages: true},
	{ID: "gemini-1.5-flash", Name: "Gemini 1.5 Flash", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "google/gemini-2.5-pro", Name: "Gemini 2.5 Pro", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "google/gemini-2.5-flash", Name: "Gemini 2.5 Flash", ContextWindowTokens: 1000000, SupportsImages: true},
	{ID: "google/gemini-2.0-flash-001", Name: "Gemini 2.0 Flash", ContextWindowTokens: 1000000, SupportsImages: true},

	// ── xAI Grok ──────────────────────────────────────────────────────────
	{ID: "grok-4", Name: "Grok 4", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "grok-4-fast", Name: "Grok 4 Fast", ContextWindowTokens: 2000000},
	{ID: "grok-3", Name: "Grok 3", ContextWindowTokens: 131072},
	{ID: "grok-3-mini", Name: "Grok 3 Mini", ContextWindowTokens: 131072},
	{ID: "grok-2", Name: "Grok 2", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "grok-2-vision", Name: "Grok 2 Vision", ContextWindowTokens: 32768, SupportsImages: true},
	{ID: "x-ai/grok-4", Name: "Grok 4", ContextWindowTokens: 256000, SupportsImages: true},
	{ID: "x-ai/grok-3", Name: "Grok 3", ContextWindowTokens: 131072},

	// ── DeepSeek ──────────────────────────────────────────────────────────
	{ID: "deepseek-chat", Name: "DeepSeek Chat", ContextWindowTokens: 128000},
	{ID: "deepseek-reasoner", Name: "DeepSeek Reasoner", ContextWindowTokens: 128000},
	{ID: "deepseek-coder", Name: "DeepSeek Coder", ContextWindowTokens: 128000},
	{ID: "deepseek-v3", Name: "DeepSeek V3", ContextWindowTokens: 128000},
	{ID: "deepseek-v3.1", Name: "DeepSeek V3.1", ContextWindowTokens: 128000},
	{ID: "deepseek-v3.2", Name: "DeepSeek V3.2", ContextWindowTokens: 128000},
	{ID: "deepseek-r1", Name: "DeepSeek R1", ContextWindowTokens: 128000},
	{ID: "deepseek-r1-0528", Name: "DeepSeek R1", ContextWindowTokens: 128000},
	{ID: "deepseek-v4-flash", Name: "DeepSeek V4 Flash", ContextWindowTokens: 1000000},
	{ID: "deepseek-v4-pro", Name: "DeepSeek V4 Pro", ContextWindowTokens: 1000000},
	{ID: "deepseek/deepseek-chat", Name: "DeepSeek Chat", ContextWindowTokens: 128000},
	{ID: "deepseek/deepseek-r1", Name: "DeepSeek R1", ContextWindowTokens: 128000},
	{ID: "deepseek/deepseek-v3", Name: "DeepSeek V3", ContextWindowTokens: 128000},

	// ── Alibaba Qwen / 通义 ───────────────────────────────────────────────
	{ID: "qwen-max", Name: "Qwen Max", ContextWindowTokens: 128000},
	{ID: "qwen-plus", Name: "Qwen Plus", ContextWindowTokens: 128000},
	{ID: "qwen-turbo", Name: "Qwen Turbo", ContextWindowTokens: 128000},
	{ID: "qwen-long", Name: "Qwen Long", ContextWindowTokens: 1000000},
	{ID: "qwen2.5-72b-instruct", Name: "Qwen2.5 72B", ContextWindowTokens: 131072},
	{ID: "qwen2.5-coder-32b-instruct", Name: "Qwen2.5 Coder 32B", ContextWindowTokens: 131072},
	{ID: "qwen2.5-32b-instruct", Name: "Qwen2.5 32B", ContextWindowTokens: 131072},
	{ID: "qwen2.5-14b-instruct", Name: "Qwen2.5 14B", ContextWindowTokens: 131072},
	{ID: "qwen2.5-7b-instruct", Name: "Qwen2.5 7B", ContextWindowTokens: 131072},
	{ID: "qwen3-max", Name: "Qwen3 Max", ContextWindowTokens: 256000},
	{ID: "qwen3-coder", Name: "Qwen3 Coder", ContextWindowTokens: 256000},
	{ID: "qwen3-coder-plus", Name: "Qwen3 Coder Plus", ContextWindowTokens: 256000},
	{ID: "qwen3-coder-next", Name: "Qwen3 Coder Next", ContextWindowTokens: 256000},
	{ID: "qwen3-235b-a22b", Name: "Qwen3 235B", ContextWindowTokens: 128000},
	{ID: "qwen3-32b", Name: "Qwen3 32B", ContextWindowTokens: 128000},
	{ID: "qwen3-14b", Name: "Qwen3 14B", ContextWindowTokens: 128000},
	{ID: "qwen3-8b", Name: "Qwen3 8B", ContextWindowTokens: 128000},
	{ID: "qwen3.5", Name: "Qwen3.5", ContextWindowTokens: 128000},
	{ID: "qwen3.5-plus", Name: "Qwen3.5 Plus", ContextWindowTokens: 1000000},
	{ID: "qwen3.5-flash", Name: "Qwen3.5 Flash", ContextWindowTokens: 1000000},
	{ID: "qwen/qwen3-max", Name: "Qwen3 Max", ContextWindowTokens: 256000},
	{ID: "qwen/qwen3.5-plus", Name: "Qwen3.5 Plus", ContextWindowTokens: 1000000},
	{ID: "qwen-qwq-32b", Name: "QwQ 32B", ContextWindowTokens: 131072},
	{ID: "qwq-32b", Name: "QwQ 32B", ContextWindowTokens: 131072},
	{ID: "qwen-vl-max", Name: "Qwen VL Max", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "qwen-vl-plus", Name: "Qwen VL Plus", ContextWindowTokens: 128000, SupportsImages: true},

	// ── Moonshot Kimi ─────────────────────────────────────────────────────
	{ID: "moonshot-v1-8k", Name: "Moonshot v1 8K", ContextWindowTokens: 8000},
	{ID: "moonshot-v1-32k", Name: "Moonshot v1 32K", ContextWindowTokens: 32000},
	{ID: "moonshot-v1-128k", Name: "Moonshot v1 128K", ContextWindowTokens: 128000},
	{ID: "kimi-latest", Name: "Kimi Latest", ContextWindowTokens: 256000},
	{ID: "kimi-k2", Name: "Kimi K2", ContextWindowTokens: 256000},
	{ID: "kimi-k2.5", Name: "Kimi K2.5", ContextWindowTokens: 256000},
	{ID: "kimi-k2.6", Name: "Kimi K2.6", ContextWindowTokens: 256000},
	{ID: "moonshotai/kimi-k2", Name: "Kimi K2", ContextWindowTokens: 256000},

	// ── Zhipu GLM ─────────────────────────────────────────────────────────
	{ID: "glm-4", Name: "GLM-4", ContextWindowTokens: 128000},
	{ID: "glm-4-plus", Name: "GLM-4 Plus", ContextWindowTokens: 128000},
	{ID: "glm-4-air", Name: "GLM-4 Air", ContextWindowTokens: 128000},
	{ID: "glm-4-flash", Name: "GLM-4 Flash", ContextWindowTokens: 128000},
	{ID: "glm-4.5", Name: "GLM-4.5", ContextWindowTokens: 128000},
	{ID: "glm-4.6", Name: "GLM-4.6", ContextWindowTokens: 200000},
	{ID: "glm-4v", Name: "GLM-4V", ContextWindowTokens: 64000, SupportsImages: true},
	{ID: "glm-5", Name: "GLM-5", ContextWindowTokens: 198000},
	{ID: "glm-5.1", Name: "GLM-5.1", ContextWindowTokens: 198000},
	{ID: "glm-5.2", Name: "GLM-5.2", ContextWindowTokens: 1000000},
	{ID: "glm-z1", Name: "GLM-Z1", ContextWindowTokens: 128000},

	// ── MiniMax ───────────────────────────────────────────────────────────
	{ID: "MiniMax-M1", Name: "MiniMax M1", ContextWindowTokens: 1000000},
	{ID: "MiniMax-M2", Name: "MiniMax M2", ContextWindowTokens: 192000},
	{ID: "MiniMax-M2.5", Name: "MiniMax M2.5", ContextWindowTokens: 192000},
	{ID: "MiniMax-M3", Name: "MiniMax M3", ContextWindowTokens: 192000},
	{ID: "minimax-m1", Name: "MiniMax M1", ContextWindowTokens: 1000000},
	{ID: "minimax-m2.5", Name: "MiniMax M2.5", ContextWindowTokens: 192000},
	{ID: "abab6.5s-chat", Name: "ABAB 6.5s", ContextWindowTokens: 245760},
	{ID: "abab6.5-chat", Name: "ABAB 6.5", ContextWindowTokens: 8192},

	// ── Xiaomi MiMo ───────────────────────────────────────────────────────
	{ID: "mimo-v2", Name: "MiMo V2", ContextWindowTokens: 1000000},
	{ID: "mimo-v2-flash", Name: "MiMo V2 Flash", ContextWindowTokens: 1000000},
	{ID: "mimo", Name: "MiMo", ContextWindowTokens: 1000000},

	// ── ByteDance Doubao / Seed ───────────────────────────────────────────
	{ID: "doubao-pro-32k", Name: "Doubao Pro 32K", ContextWindowTokens: 32000},
	{ID: "doubao-pro-128k", Name: "Doubao Pro 128K", ContextWindowTokens: 128000},
	{ID: "doubao-pro-256k", Name: "Doubao Pro 256K", ContextWindowTokens: 256000},
	{ID: "doubao-lite-32k", Name: "Doubao Lite 32K", ContextWindowTokens: 32000},
	{ID: "doubao-lite-128k", Name: "Doubao Lite 128K", ContextWindowTokens: 128000},
	{ID: "doubao-1.5-pro", Name: "Doubao 1.5 Pro", ContextWindowTokens: 256000},
	{ID: "doubao-1.5-lite", Name: "Doubao 1.5 Lite", ContextWindowTokens: 256000},
	{ID: "doubao-seed-1.6", Name: "Doubao Seed 1.6", ContextWindowTokens: 256000},
	{ID: "seed-1.6", Name: "Seed 1.6", ContextWindowTokens: 256000},

	// ── Baidu ERNIE ───────────────────────────────────────────────────────
	{ID: "ernie-4.0", Name: "ERNIE 4.0", ContextWindowTokens: 8192},
	{ID: "ernie-4.0-turbo", Name: "ERNIE 4.0 Turbo", ContextWindowTokens: 128000},
	{ID: "ernie-4.5", Name: "ERNIE 4.5", ContextWindowTokens: 128000},
	{ID: "ernie-5.0", Name: "ERNIE 5.0", ContextWindowTokens: 256000},
	{ID: "ernie-5.1", Name: "ERNIE 5.1", ContextWindowTokens: 256000},
	{ID: "ernie-speed", Name: "ERNIE Speed", ContextWindowTokens: 128000},
	{ID: "ernie-speed-pro", Name: "ERNIE Speed Pro", ContextWindowTokens: 128000},
	{ID: "ernie-lite", Name: "ERNIE Lite", ContextWindowTokens: 8192},

	// ── Tencent Hunyuan ───────────────────────────────────────────────────
	{ID: "hunyuan-pro", Name: "Hunyuan Pro", ContextWindowTokens: 32000},
	{ID: "hunyuan-standard", Name: "Hunyuan Standard", ContextWindowTokens: 32000},
	{ID: "hunyuan-lite", Name: "Hunyuan Lite", ContextWindowTokens: 256000},
	{ID: "hunyuan-turbo", Name: "Hunyuan Turbo", ContextWindowTokens: 128000},
	{ID: "hunyuan-turbos", Name: "Hunyuan TurboS", ContextWindowTokens: 128000},
	{ID: "hunyuan-large", Name: "Hunyuan Large", ContextWindowTokens: 128000},
	{ID: "hunyuan-large-longcontext", Name: "Hunyuan Large Long", ContextWindowTokens: 256000},

	// ── StepFun 阶跃 ──────────────────────────────────────────────────────
	{ID: "step-1-8k", Name: "Step-1 8K", ContextWindowTokens: 8000},
	{ID: "step-1-32k", Name: "Step-1 32K", ContextWindowTokens: 32000},
	{ID: "step-1-128k", Name: "Step-1 128K", ContextWindowTokens: 128000},
	{ID: "step-1-256k", Name: "Step-1 256K", ContextWindowTokens: 256000},
	{ID: "step-1v", Name: "Step-1V", ContextWindowTokens: 32000, SupportsImages: true},
	{ID: "step-2", Name: "Step-2", ContextWindowTokens: 16000},
	{ID: "step-2-16k", Name: "Step-2 16K", ContextWindowTokens: 16000},
	{ID: "step-2-mini", Name: "Step-2 Mini", ContextWindowTokens: 128000},

	// ── Meta Llama ────────────────────────────────────────────────────────
	{ID: "llama-3.1-405b-instruct", Name: "Llama 3.1 405B", ContextWindowTokens: 128000},
	{ID: "llama-3.1-70b-instruct", Name: "Llama 3.1 70B", ContextWindowTokens: 128000},
	{ID: "llama-3.1-8b-instruct", Name: "Llama 3.1 8B", ContextWindowTokens: 128000},
	{ID: "llama-3.3-70b-instruct", Name: "Llama 3.3 70B", ContextWindowTokens: 128000},
	{ID: "meta-llama/llama-3.3-70b-instruct", Name: "Llama 3.3 70B", ContextWindowTokens: 128000},
	{ID: "meta-llama/llama-3.1-405b-instruct", Name: "Llama 3.1 405B", ContextWindowTokens: 128000},
	{ID: "llama-4-scout", Name: "Llama 4 Scout", ContextWindowTokens: 10000000},
	{ID: "llama-4-maverick", Name: "Llama 4 Maverick", ContextWindowTokens: 1000000},
	{ID: "meta-llama/llama-4-scout", Name: "Llama 4 Scout", ContextWindowTokens: 10000000},
	{ID: "meta-llama/llama-4-maverick", Name: "Llama 4 Maverick", ContextWindowTokens: 1000000},

	// ── Mistral ───────────────────────────────────────────────────────────
	{ID: "mistral-large", Name: "Mistral Large", ContextWindowTokens: 128000},
	{ID: "mistral-large-latest", Name: "Mistral Large", ContextWindowTokens: 128000},
	{ID: "mistral-large-2411", Name: "Mistral Large", ContextWindowTokens: 128000},
	{ID: "mistral-large-3", Name: "Mistral Large 3", ContextWindowTokens: 256000},
	{ID: "mistral-medium", Name: "Mistral Medium", ContextWindowTokens: 128000},
	{ID: "mistral-medium-3", Name: "Mistral Medium 3", ContextWindowTokens: 128000},
	{ID: "mistral-small", Name: "Mistral Small", ContextWindowTokens: 32000},
	{ID: "mistral-small-latest", Name: "Mistral Small", ContextWindowTokens: 32000},
	{ID: "codestral", Name: "Codestral", ContextWindowTokens: 32000},
	{ID: "codestral-latest", Name: "Codestral", ContextWindowTokens: 32000},
	{ID: "pixtral-large", Name: "Pixtral Large", ContextWindowTokens: 128000, SupportsImages: true},
	{ID: "mistralai/mistral-large", Name: "Mistral Large", ContextWindowTokens: 128000},
	{ID: "mistralai/mistral-large-2411", Name: "Mistral Large", ContextWindowTokens: 128000},

	// ── Cohere ────────────────────────────────────────────────────────────
	{ID: "command-r", Name: "Command R", ContextWindowTokens: 128000},
	{ID: "command-r-plus", Name: "Command R+", ContextWindowTokens: 128000},
	{ID: "command-a", Name: "Command A", ContextWindowTokens: 256000},
	{ID: "cohere/command-r-plus", Name: "Command R+", ContextWindowTokens: 128000},

	// ── SenseNova / Spark / Yi / Baichuan / InternLM ──────────────────────
	{ID: "SenseChat", Name: "SenseChat", ContextWindowTokens: 128000},
	{ID: "SenseChat-5", Name: "SenseChat 5", ContextWindowTokens: 128000},
	{ID: "SenseChat-Turbo", Name: "SenseChat Turbo", ContextWindowTokens: 32000},
	{ID: "spark-x1", Name: "Spark X1", ContextWindowTokens: 128000},
	{ID: "spark-4.0-ultra", Name: "Spark 4.0 Ultra", ContextWindowTokens: 128000},
	{ID: "generalv3.5", Name: "Spark V3.5", ContextWindowTokens: 8000},
	{ID: "yi-lightning", Name: "Yi Lightning", ContextWindowTokens: 16000},
	{ID: "yi-large", Name: "Yi Large", ContextWindowTokens: 32000},
	{ID: "yi-large-rag", Name: "Yi Large RAG", ContextWindowTokens: 16000},
	{ID: "yi-large-fc", Name: "Yi Large FC", ContextWindowTokens: 32000},
	{ID: "yi-large-turbo", Name: "Yi Large Turbo", ContextWindowTokens: 16000},
	{ID: "yi-vision", Name: "Yi Vision", ContextWindowTokens: 16000, SupportsImages: true},
	{ID: "Baichuan4", Name: "Baichuan 4", ContextWindowTokens: 32000},
	{ID: "Baichuan4-Turbo", Name: "Baichuan 4 Turbo", ContextWindowTokens: 32000},
	{ID: "Baichuan4-Air", Name: "Baichuan 4 Air", ContextWindowTokens: 32000},
	{ID: "internlm2.5-20b-chat", Name: "InternLM2.5 20B", ContextWindowTokens: 1000000},
	{ID: "internlm3-8b-instruct", Name: "InternLM3 8B", ContextWindowTokens: 32000},

	// ── Amazon Nova (Bedrock / OpenRouter) ────────────────────────────────
	{ID: "amazon.nova-pro-v1:0", Name: "Amazon Nova Pro", ContextWindowTokens: 300000, SupportsImages: true},
	{ID: "amazon.nova-lite-v1:0", Name: "Amazon Nova Lite", ContextWindowTokens: 300000, SupportsImages: true},
	{ID: "amazon.nova-micro-v1:0", Name: "Amazon Nova Micro", ContextWindowTokens: 128000},
	{ID: "amazon/nova-pro-v1", Name: "Amazon Nova Pro", ContextWindowTokens: 300000, SupportsImages: true},
}

var wellKnownContextByID map[string]int

func init() {
	wellKnownContextByID = make(map[string]int, len(AnthropicModels)+len(OpenAIModels)+len(WellKnownModels)+64)
	registerCatalogWindows(AnthropicModels)
	registerCatalogWindows(OpenAIModels)
	registerCatalogWindows(WellKnownModels)
}

func registerCatalogWindows(models []CatalogModel) {
	for _, m := range models {
		if m.ContextWindowTokens <= 0 || m.ID == "" {
			continue
		}
		registerWellKnownContextID(m.ID, m.ContextWindowTokens)
	}
}

func registerWellKnownContextID(id string, tokens int) {
	key := normalizeModelCatalogID(id)
	if key == "" || tokens <= 0 {
		return
	}
	// First registration wins so Anthropic/OpenAI authoritative lists keep priority.
	if _, exists := wellKnownContextByID[key]; !exists {
		wellKnownContextByID[key] = tokens
	}
	if i := strings.LastIndex(key, "/"); i >= 0 && i+1 < len(key) {
		bare := key[i+1:]
		if _, exists := wellKnownContextByID[bare]; !exists {
			wellKnownContextByID[bare] = tokens
		}
	}
}

func normalizeModelCatalogID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.ReplaceAll(id, "_", "-")
	return id
}

// LookupWellKnownContextWindow returns an exact/normalized catalog window, or 0.
func LookupWellKnownContextWindow(modelID string) int {
	key := normalizeModelCatalogID(modelID)
	if key == "" {
		return 0
	}
	if n, ok := wellKnownContextByID[key]; ok {
		return n
	}
	if i := strings.LastIndex(key, "/"); i >= 0 && i+1 < len(key) {
		if n, ok := wellKnownContextByID[key[i+1:]]; ok {
			return n
		}
	}
	// Tolerate OpenRouter-style dots vs dashes in Claude IDs: claude-sonnet-4.6
	alt := strings.ReplaceAll(key, ".", "-")
	if alt != key {
		if n, ok := wellKnownContextByID[alt]; ok {
			return n
		}
		if i := strings.LastIndex(alt, "/"); i >= 0 && i+1 < len(alt) {
			if n, ok := wellKnownContextByID[alt[i+1:]]; ok {
				return n
			}
		}
	}
	return 0
}
