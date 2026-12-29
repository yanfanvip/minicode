package provider

import "strings"

// ProviderPreset describes a built-in LLM endpoint preset.
type ProviderPreset struct {
	ID       string
	Label    string
	BaseURL  string
	WireType string // openai_compat
}

var providerPresets = map[string]ProviderPreset{
	// 云大厂
	"bailian": {
		ID: "bailian", Label: "阿里云百炼",
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", WireType: "openai_compat",
	},
	"tencent": {
		ID: "tencent", Label: "腾讯云",
		BaseURL: "https://api.hunyuan.cloud.tencent.com/v1", WireType: "openai_compat",
	},
	"huawei": {
		ID: "huawei", Label: "华为云",
		BaseURL: "https://api.modelarts-maas.com/openai/v1", WireType: "openai_compat",
	},
	"volcengine": {
		ID: "volcengine", Label: "字节方舟",
		BaseURL: "https://ark.cn-beijing.volces.com/api/v3", WireType: "openai_compat",
	},
	"qianfan": {
		ID: "qianfan", Label: "百度千帆",
		BaseURL: "https://qianfan.baidubce.com/v2", WireType: "openai_compat",
	},
	// 模型原厂
	"minimax": {
		ID: "minimax", Label: "MiniMax",
		BaseURL: "https://api.minimax.io/v1", WireType: "openai_compat",
	},
	"zhipu": {
		ID: "zhipu", Label: "智谱",
		BaseURL: "https://open.bigmodel.cn/api/paas/v4/", WireType: "openai_compat",
	},
	"mimo": {
		ID: "mimo", Label: "小米 MiMo",
		BaseURL: "https://api.xiaomimimo.com/v1", WireType: "openai_compat",
	},
	"stepfun": {
		ID: "stepfun", Label: "阶跃星辰",
		BaseURL: "https://api.stepfun.com/v1", WireType: "openai_compat",
	},
	"deepseek": {
		ID: "deepseek", Label: "DeepSeek",
		BaseURL: "https://api.deepseek.com", WireType: "openai_compat",
	},
	"moonshot": {
		ID: "moonshot", Label: "月之暗面 Kimi",
		BaseURL: "https://api.moonshot.cn/v1", WireType: "openai_compat",
	},
	"baichuan": {
		ID: "baichuan", Label: "百川智能",
		BaseURL: "https://api.baichuan-ai.com/v1", WireType: "openai_compat",
	},
	"longcat": {
		ID: "longcat", Label: "美团 LongCat",
		BaseURL: "https://api.longcat.chat/openai/v1", WireType: "openai_compat",
	},
	"agnes": {
		ID: "agnes", Label: "Agnes AI",
		BaseURL: "https://api.agnes-ai.cn/v1", WireType: "openai_compat",
	},
	"modelbest": {
		ID: "modelbest", Label: "面壁智能 MiniCPM",
		BaseURL: "https://api.modelbest.cn/v1", WireType: "openai_compat",
	},
	"antling": {
		ID: "antling", Label: "蚂蚁百灵 InclusionAI",
		BaseURL: "https://api.ant-ling.com/v1", WireType: "openai_compat",
	},
	"ai360": {
		ID: "ai360", Label: "360 智脑",
		BaseURL: "https://api.360.cn/v1", WireType: "openai_compat",
	},
	// 多模态原厂
	"sensenova": {
		ID: "sensenova", Label: "商汤 SenseNova",
		BaseURL: "https://token.sensenova.cn/v1", WireType: "openai_compat",
	},
	"iflytek": {
		ID: "iflytek", Label: "讯飞星辰",
		BaseURL: "https://maas-api.cn-huabei-1.xf-yun.com/v2", WireType: "openai_compat",
	},
	// 运营商
	"ctyun": {
		ID: "ctyun", Label: "天翼云",
		BaseURL: "https://wishub-x1.ctyun.cn/v1", WireType: "openai_compat",
	},
	"chinamobile": {
		ID: "chinamobile", Label: "中国移动",
		BaseURL: "https://jiutian.10086.cn/largemodel/moma/api/v3", WireType: "openai_compat",
	},
	"unicom": {
		ID: "unicom", Label: "中国联通",
		BaseURL: "https://maas.ai-yuanjing.com/openapi/compatible-mode/v1", WireType: "openai_compat",
	},
	// 基础软件
	"datacanvas": {
		ID: "datacanvas", Label: "九章云极",
		BaseURL: "https://codingplan.alayanew.com/v1", WireType: "openai_compat",
	},
	// 模型聚合 / 推理服务
	"siliconflow": {
		ID: "siliconflow", Label: "硅基流动",
		BaseURL: "https://api.siliconflow.cn/v1", WireType: "openai_compat",
	},
	"groq": {
		ID: "groq", Label: "Groq",
		BaseURL: "https://api.groq.com/openai/v1", WireType: "openai_compat",
	},
	"together": {
		ID: "together", Label: "Together AI",
		BaseURL: "https://api.together.xyz/v1", WireType: "openai_compat",
	},
	"fireworks": {
		ID: "fireworks", Label: "Fireworks AI",
		BaseURL: "https://api.fireworks.ai/inference/v1", WireType: "openai_compat",
	},
	"deepinfra": {
		ID: "deepinfra", Label: "DeepInfra",
		BaseURL: "https://api.deepinfra.com/v1/openai", WireType: "openai_compat",
	},
	"cerebras": {
		ID: "cerebras", Label: "Cerebras",
		BaseURL: "https://api.cerebras.ai/v1", WireType: "openai_compat",
	},
	"ppio": {
		ID: "ppio", Label: "PPIO 派欧云",
		BaseURL: "https://api.ppinfra.com/v3/openai", WireType: "openai_compat",
	},
	"qiniu": {
		ID: "qiniu", Label: "七牛云 Token Plan",
		BaseURL: "https://api.qiniu.com/ai/v1", WireType: "openai_compat",
	},
	"scnet": {
		ID: "scnet", Label: "国家超算中心",
		BaseURL: "https://api.scnet.cn/api/llm/v1", WireType: "openai_compat",
	},
	// 海外模型原厂
	"gemini": {
		ID: "gemini", Label: "Google Gemini",
		BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", WireType: "openai_compat",
	},
	"xai": {
		ID: "xai", Label: "xAI Grok",
		BaseURL: "https://api.x.ai/v1", WireType: "openai_compat",
	},
	"mistral": {
		ID: "mistral", Label: "Mistral AI",
		BaseURL: "https://api.mistral.ai/v1", WireType: "openai_compat",
	},
	"perplexity": {
		ID: "perplexity", Label: "Perplexity",
		BaseURL: "https://api.perplexity.ai", WireType: "openai_compat",
	},
	"cohere": {
		ID: "cohere", Label: "Cohere",
		BaseURL: "https://api.cohere.ai/compatibility/v1", WireType: "openai_compat",
	},
	// 海外推理服务
	"nvidia": {
		ID: "nvidia", Label: "NVIDIA",
		BaseURL: "https://integrate.api.nvidia.com/v1", WireType: "openai_compat",
	},
	// OpenCode（模型聚合）：按量付费与 Go 订阅同商双端点。
	// Go 端点强制要求 x-opencode-session 会话头（见 setOpenCodeHeaders）。
	"opencode": {
		ID: "opencode", Label: "OpenCode",
		BaseURL: "https://opencode.ai/inference/openai/v1", WireType: "openai_compat",
	},
	"opencodego": {
		ID: "opencodego", Label: "OpenCode Go",
		BaseURL: "https://opencode.ai/inference/go/openai/v1", WireType: "openai_compat",
	},
	// 本地推理
	"llamacpp": {
		ID: "llamacpp", Label: "llama.cpp（本地）",
		BaseURL: "http://localhost:8080/v1", WireType: "openai_compat",
	},
	// 旧版预设（兼容已保存配置）
	"qwen": {
		ID: "qwen", Label: "通义千问",
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", WireType: "openai_compat",
	},
}

// Wire protocol types (non-preset).
const (
	WireOpenAICompat = "openai_compat"
)

// GetPreset returns a built-in preset by provider_type, or nil for manual wire types.
func GetPreset(providerType string) *ProviderPreset {
	if p, ok := providerPresets[providerType]; ok {
		return &p
	}
	return nil
}

// IsPresetType reports whether providerType is a built-in preset id.
func IsPresetType(providerType string) bool {
	_, ok := providerPresets[providerType]
	return ok
}

// ValidProviderTypes returns all allowed provider_type values for create/update.
func ValidProviderTypes() []string {
	out := make([]string, 0, len(providerPresets)+1)
	for id := range providerPresets {
		out = append(out, id)
	}
	out = append(out, WireOpenAICompat)
	return out
}

// IsValidProviderType reports whether t is a known preset or wire type.
func IsValidProviderType(t string) bool {
	if t == "" {
		return false
	}
	if IsPresetType(t) {
		return true
	}
	switch t {
	case WireOpenAICompat:
		return true
	default:
		return false
	}
}

// ResolveProviderConfig fills base URL, display name, and wire type from preset when needed.
func ResolveProviderConfig(providerType, baseURL, displayName string) (wireType, resolvedURL, resolvedName string) {
	if preset := GetPreset(providerType); preset != nil {
		wireType = preset.WireType
		resolvedURL = strings.TrimSpace(baseURL)
		if resolvedURL == "" {
			resolvedURL = preset.BaseURL
		}
		resolvedName = strings.TrimSpace(displayName)
		if resolvedName == "" {
			resolvedName = preset.Label
		}
		return wireType, resolvedURL, resolvedName
	}
	if providerType == "" {
		providerType = WireOpenAICompat
	}
	return providerType, strings.TrimSpace(baseURL), strings.TrimSpace(displayName)
}

// WireTypeFor returns the HTTP wire protocol for a stored provider_type.
func WireTypeFor(providerType string) string {
	if preset := GetPreset(providerType); preset != nil {
		return preset.WireType
	}
	if providerType == "" {
		return WireOpenAICompat
	}
	return providerType
}
