# 知名模型上下文窗口目录

- 日期：2026-07-28
- 代码：`internal/provider/well_known_models.go`、`models_catalog.go`、`context_window.go`

## 目的

切换模型时解析有效上下文窗口，供 Agent 分级压缩与设置页展示。  
优先级仍为：`用户覆盖 > Provider 实时元数据 > 精确目录 > 家族启发式 > 128K 默认`。

## 目录覆盖

| 来源 | 内容 |
|------|------|
| `AnthropicModels` / `OpenAIModels` | 官方静态列表（带窗口） |
| `WellKnownModels` | 跨厂商知名 ID（含 OpenRouter `vendor/model`） |
| `DefaultContextWindowForModel` | 家族启发式兜底 |

已覆盖家族示例：Claude、GPT-5/4.1/4o、o 系列、Gemini、Grok、DeepSeek、Qwen、Kimi、GLM、MiniMax、MiMo、Doubao、ERNIE、Hunyuan、StepFun、Llama 4、Mistral、Cohere、Nova、SenseNova、Spark、Yi、Baichuan、InternLM。

## 维护

新增常用 API 模型 ID 时，在 `WellKnownModels` 追加 `ID + ContextWindowTokens`；  
有明确官方窗口的 OpenAI/Anthropic 模型同时写入对应静态列表。
