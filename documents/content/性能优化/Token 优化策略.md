# Token 优化策略

<cite>
**本文引用的文件**   
- [internal/agent/token_opt.go](file://internal/agent/token_opt.go)
- [internal/agent/context_budget.go](file://internal/agent/context_budget.go)
- [internal/provider/output_limit.go](file://internal/provider/output_limit.go)
- [internal/tool/output_limit.go](file://internal/tool/output_limit.go)
- [internal/tool/doc_search.go](file://internal/tool/doc_search.go)
- [internal/tool/project_index.go](file://internal/tool/project_index.go)
- [internal/tool/read.go](file://internal/tool/read.go)
- [internal/websearch/pipeline.go](file://internal/websearch/pipeline.go)
- [internal/provider/models_catalog.go](file://internal/provider/models_catalog.go)
- [internal/server/pricing_routes.go](file://internal/server/pricing_routes.go)
- [web/src/components/token-pill.tsx](file://web/src/components/token-pill.tsx)
- [documents/Search_Tool_Token_Optimization.md](file://documents/Search_Tool_Token_Optimization.md)
- [documents/TokenOptimization_20260708.md](file://documents/TokenOptimization_20260708.md)
</cite>

## 目录
1. [引言](#引言)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与成本考量](#性能与成本考量)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录](#附录)

## 引言
本指南围绕 MiniCode 的 Token 优化策略，系统化梳理 Token 估算算法、请求构建优化、提示词工程最佳实践、工具调用优化、搜索结果精简、不同模型的成本对比、使用模式优化建议与预算控制策略。同时给出 Token 统计监控、成本分析工具、优化效果评估方法，并解释与提供商计费系统的集成和实时成本计算路径。

## 项目结构
MiniCode 在 Agent 层提供上下文预算与压缩策略；在 Provider 层输出 token 预算与模型目录；在 Tool 层对工具输出进行分级限流；在前端提供 Token 用量展示与成本估算；在服务端暴露定价接口以获取实时价格。文档侧沉淀了搜索工具优化与落地清单。

```mermaid
graph TB
subgraph "Agent 层"
A1["token_opt.go<br/>会话摘要/工具结果压缩/日期注入"]
A2["context_budget.go<br/>上下文预算/估算/压缩策略"]
end
subgraph "Provider 层"
P1["output_limit.go<br/>最大输出 token 预算"]
P2["models_catalog.go<br/>模型目录与默认上下文窗口"]
end
subgraph "Tool 层"
T1["output_limit.go<br/>工具输出字节上限"]
T2["doc_search.go<br/>语义搜索结果限制"]
T3["project_index.go<br/>代码库树深度/每目录文件数"]
T4["read.go<br/>默认读取行数"]
T5["pipeline.go<br/>网络搜索抓取与截断"]
end
subgraph "服务端"
S1["pricing_routes.go<br/>OpenRouter 实时定价"]
end
subgraph "前端"
W1["token-pill.tsx<br/>Token 用量与成本估算"]
end
A1 --> A2
A2 --> P1
A2 --> P2
A1 --> T1
T1 --> T2
T1 --> T3
T1 --> T4
T1 --> T5
W1 --> S1
W1 --> P2
```

图表来源
- [internal/agent/token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [internal/agent/context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/websearch/pipeline.go:1-113](file://internal/websearch/pipeline.go#L1-L113)
- [internal/server/pricing_routes.go:1-130](file://internal/server/pricing_routes.go#L1-L130)
- [web/src/components/token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

章节来源
- [internal/agent/token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [internal/agent/context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/websearch/pipeline.go:1-113](file://internal/websearch/pipeline.go#L1-L113)
- [internal/server/pricing_routes.go:1-130](file://internal/server/pricing_routes.go#L1-L130)
- [web/src/components/token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

## 核心组件
- Token 估算与上下文预算
  - 文本 Token 估算：基于字符（rune）数量与语言混合系数，避免字节估测偏差。
  - 消息/工具定义 Token 估算：角色、名称、内容、工具调用、图片等逐项累加。
  - 请求级估算：BaseSystem/System、SessionSummary、Messages、Tools 合计。
  - 上下文软/硬阈值与近期保留预算：按模型上下文窗口与预留输出/工具空间动态计算。
  - Ollama 特殊策略：更激进的软/硬阈值与最近保留比例，降低总结成本。
- 会话摘要与 L1 压缩
  - 会话摘要长度上限与分段裁剪；同 turn 内工具结果滑动窗口保留；短轮次跳过摘要。
  - 记忆上下文与压缩摘要组合与分离，避免重复注入日期，提升 KV 缓存命中。
- 工具输出分级限流
  - 针对 read/grep/glob、bash、codebase_map、doc_search、doc_retrieve、callgraph、project_overview 分别设置上限。
  - 通过“截断+续读提示”引导 Agent 使用参数化分页或缩小范围。
- 模型目录与输出预算
  - 模型目录包含输入/输出单价、是否支持图像、默认上下文窗口推断。
  - 根据推理模式与 Agent 类型选择输出 token 预算上限。
- 实时定价与成本估算
  - 服务端拉取 OpenRouter 模型定价，缓存一小时；前端优先使用动态价格，回退到目录静态价格。
- 前端 Token 用量与成本展示
  - 聚合会话消息中的 input/output/reasoning/cacheRead/cacheWrite，计算总计并显示。
  - 结合动态/静态价格估算美元成本。

章节来源
- [internal/agent/context_budget.go:157-298](file://internal/agent/context_budget.go#L157-L298)
- [internal/agent/token_opt.go:104-122](file://internal/agent/token_opt.go#L104-L122)
- [internal/tool/output_limit.go:8-66](file://internal/tool/output_limit.go#L8-L66)
- [internal/provider/output_limit.go:1-44](file://internal/provider/output_limit.go#L1-L44)
- [internal/provider/models_catalog.go:31-116](file://internal/provider/models_catalog.go#L31-L116)
- [internal/server/pricing_routes.go:41-130](file://internal/server/pricing_routes.go#L41-L130)
- [web/src/components/token-pill.tsx:21-94](file://web/src/components/token-pill.tsx#L21-L94)

## 架构总览
下图展示了从 Agent 构建请求、工具输出限流、Provider 输出预算、到前端用量与成本展示的端到端流程。

```mermaid
sequenceDiagram
participant U as "用户"
participant AG as "Agent(token_opt/context_budget)"
participant TL as "工具(output_limit/doc_search/project_index/read)"
participant PR as "Provider(output_limit/models_catalog)"
participant SV as "服务端(pricing_routes)"
participant UI as "前端(token-pill)"
U->>AG : 发起对话/任务
AG->>AG : 估算请求Token/决定压缩策略
AG->>TL : 调用工具(受分级限流)
TL-->>AG : 返回受限输出
AG->>PR : 组装请求(含系统/会话摘要/消息/工具)
PR-->>AG : 应用输出预算(推理/非推理)
AG-->>U : 流式响应
UI->>SV : 查询实时定价(provider=openrouter)
SV-->>UI : 返回模型定价(缓存1小时)
UI->>UI : 聚合input/output/reasoning/cache*并估算成本
```

图表来源
- [internal/agent/token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [internal/agent/context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)
- [internal/server/pricing_routes.go:1-130](file://internal/server/pricing_routes.go#L1-L130)
- [web/src/components/token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

## 详细组件分析

### 组件A：Token 估算与上下文预算
- 估算函数族
  - estimateTextTokens：基于 rune 计数与混合系数，适配中英文混合场景。
  - estimateMessageTokens：累加角色、名称、内容、工具调用、图片等。
  - estimateToolTokens：工具名/描述/参数 JSON 的文本 Token 累加。
  - estimateRequestTokens：BaseSystem/System + SessionSummary + Messages + Tools。
- 上下文预算
  - ResolveContextProfile：按 provider 与模型 ID 推断上下文窗口，计算软/硬阈值与近期保留预算；Ollama 分支采用更激进策略。
  - adjustCompactionStrategy：根据固定开销（系统/摘要/工具）调整近期消息预算，确保不超过软限制。
- 压缩与摘要
  - capCompactionSummaryText/limitSummarySections：对 L1 摘要进行段落裁剪与长度封顶。
  - shouldSkipTurnSummary：短轮次跳过摘要，减少不必要消耗。
  - stripMemoryFromL1/composeL1Summary：将记忆上下文与压缩摘要组合，避免重复注入日期，利于 KV 缓存。

```mermaid
flowchart TD
Start(["进入估算"]) --> CalcText["estimateTextTokens(rune×系数)"]
CalcText --> CalcMsg["estimateMessageTokens(角色/内容/工具/图片)"]
CalcMsg --> CalcTools["estimateToolTokens(工具定义)"]
CalcTools --> SumReq["estimateRequestTokens(系统/摘要/消息/工具)"]
SumReq --> Budget["ResolveContextProfile(软/硬/近期预算)"]
Budget --> Adjust["adjustCompactionStrategy(按固定开销调整)"]
Adjust --> Decide{"是否超过软限制?"}
Decide -- 否 --> End(["结束"])
Decide -- 是 --> Compress["cap/limit 摘要与工具结果"]
Compress --> End
```

图表来源
- [internal/agent/context_budget.go:157-298](file://internal/agent/context_budget.go#L157-L298)
- [internal/agent/token_opt.go:104-122](file://internal/agent/token_opt.go#L104-L122)

章节来源
- [internal/agent/context_budget.go:157-298](file://internal/agent/context_budget.go#L157-L298)
- [internal/agent/token_opt.go:104-122](file://internal/agent/token_opt.go#L104-L122)

### 组件B：工具输出分级限流与搜索优化
- 分级限流
  - Read/Grep/Glob：6KB
  - Bash：6KB
  - Codebase Map：8KB
  - Doc Search：4KB
  - Doc Retrieve：6KB
  - Callgraph：6KB
  - Project Overview：4KB
- 搜索与索引优化
  - doc_search：默认 top_k=5，摘要行限制，最终经 LimitToolOutputForTool("doc_search") 截断。
  - project_index：默认 max_depth=2，每目录最多 15 个文件，超出时提示使用 subdir。
  - read：默认读取行数降至较低值，配合 offset/limit 分页。
  - websearch pipeline：抓取页面文本后统一截断，避免单次过大输出。

```mermaid
classDiagram
class OutputLimit {
+TruncateToolOutput(s, maxBytes) string
+LimitToolOutput(s) string
+LimitToolOutputForTool(toolName, s) string
}
class DocSearchTool {
+Execute(args) Result
}
class ProjectIndexTool {
+Execute(args) Result
}
class ReadTool {
+Execute(args) Result
}
class WebSearchPipeline {
+SearchResearch(query) string
}
DocSearchTool --> OutputLimit : "调用"
ProjectIndexTool --> OutputLimit : "调用"
ReadTool --> OutputLimit : "调用"
WebSearchPipeline --> OutputLimit : "间接影响输出大小"
```

图表来源
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/websearch/pipeline.go:1-113](file://internal/websearch/pipeline.go#L1-L113)

章节来源
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/websearch/pipeline.go:1-113](file://internal/websearch/pipeline.go#L1-L113)
- [documents/Search_Tool_Token_Optimization.md:1-177](file://documents/Search_Tool_Token_Optimization.md#L1-L177)

### 组件C：Provider 输出预算与模型目录
- 输出预算
  - ResolveMaxOutputTokens：推理模式下提高总预算；非推理模式使用默认预算。
  - ResolveMaxOutputTokensForAgent：按 Agent 类型进一步收紧预算（如 plan/breakdown/chat/note/index）。
- 模型目录
  - Anthropic/OpenAI 模型列表包含输入/输出单价、是否支持图像、默认上下文窗口推断。
  - DefaultContextWindowForModel/inferContextWindow：按模型 ID 与 provider 推断上下文窗口。

```mermaid
classDiagram
class ProviderOutputLimit {
+ResolveMaxOutputTokens(reasoningMode) int
+ResolveMaxOutputTokensForAgent(agentName, reasoningMode) int
}
class ModelsCatalog {
+AnthropicModels []CatalogModel
+OpenAIModels []CatalogModel
+DefaultContextWindowForModel(modelID) int
}
ProviderOutputLimit --> ModelsCatalog : "参考模型信息"
```

图表来源
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)

章节来源
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)

### 组件D：实时定价与成本估算
- 服务端定价接口
  - handleGetPricing：仅 openrouter 支持实时定价；本地 Ollama 无公开 API，返回空映射。
  - fetchOpenRouterPrices：拉取 https://openrouter.ai/api/v1/models，解析 prompt 单价并转换为每百万 token 美元价；结果缓存一小时。
- 前端成本估算
  - token-pill：聚合 input/output/reasoning/cacheRead/cacheWrite，计算 total；优先使用动态价格，否则回退到目录静态价格。

```mermaid
sequenceDiagram
participant FE as "前端(token-pill)"
participant SRV as "服务端(pricing_routes)"
participant OR as "OpenRouter API"
FE->>SRV : GET /pricing?provider=openrouter
SRV->>SRV : 检查缓存(≤1h)
alt 未命中
SRV->>OR : GET /api/v1/models
OR-->>SRV : 模型定价(JSON)
SRV->>SRV : 缓存结果
end
SRV-->>FE : 返回{modelID : pricePer1M}
FE->>FE : 估算成本 = tokens/1e6 × price
```

图表来源
- [internal/server/pricing_routes.go:41-130](file://internal/server/pricing_routes.go#L41-L130)
- [web/src/components/token-pill.tsx:21-94](file://web/src/components/token-pill.tsx#L21-L94)

章节来源
- [internal/server/pricing_routes.go:41-130](file://internal/server/pricing_routes.go#L41-L130)
- [web/src/components/token-pill.tsx:21-94](file://web/src/components/token-pill.tsx#L21-L94)

### 组件E：提示词工程与工具调用优化
- 提示词工程最佳实践
  - 仅在会话首条注入日期，避免每轮重复导致 KV 前缀漂移。
  - 将长计划草稿关键章节节选入 System，完整草稿锁定于 draft_content，减少冗余。
  - 工具描述使用紧凑版本，稳定排序以提升 KV 缓存命中率。
- 工具调用优化
  - 同 turn 内只保留最近若干条工具结果为完整内容，其余替换为简短摘要。
  - 排除无关工具定义，减少工具定义 Token 开销。
  - 搜索结果与目录树输出严格限流，引导使用参数化分页与子目录限定。

章节来源
- [internal/agent/token_opt.go:124-143](file://internal/agent/token_opt.go#L124-L143)
- [internal/agent/token_opt.go:145-185](file://internal/agent/token_opt.go#L145-L185)
- [internal/agent/token_opt.go:273-306](file://internal/agent/token_opt.go#L273-L306)
- [internal/tool/doc_search.go:31-54](file://internal/tool/doc_search.go#L31-L54)
- [internal/tool/project_index.go:32-50](file://internal/tool/project_index.go#L32-L50)
- [documents/TokenOptimization_20260708.md:1-36](file://documents/TokenOptimization_20260708.md#L1-L36)

## 依赖关系分析
- Agent 层依赖 Provider 的模型信息与输出预算；依赖 Tool 的输出限流策略。
- Tool 层通过统一的输出限流器约束各工具返回大小，避免上下文爆炸。
- 前端依赖服务端定价接口与模型目录，实现实时成本估算。

```mermaid
graph LR
AG["Agent(token_opt/context_budget)"] --> PR["Provider(output_limit/models_catalog)"]
AG --> TL["Tool(output_limit/doc_search/project_index/read)"]
UI["前端(token-pill)"] --> SRV["服务端(pricing_routes)"]
UI --> PR
```

图表来源
- [internal/agent/token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [internal/agent/context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/server/pricing_routes.go:1-130](file://internal/server/pricing_routes.go#L1-L130)
- [web/src/components/token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

章节来源
- [internal/agent/token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [internal/agent/context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [internal/provider/output_limit.go:1-76](file://internal/provider/output_limit.go#L1-L76)
- [internal/provider/models_catalog.go:1-116](file://internal/provider/models_catalog.go#L1-L116)
- [internal/tool/output_limit.go:1-66](file://internal/tool/output_limit.go#L1-L66)
- [internal/tool/doc_search.go:1-164](file://internal/tool/doc_search.go#L1-L164)
- [internal/tool/project_index.go:1-353](file://internal/tool/project_index.go#L1-L353)
- [internal/tool/read.go:1-100](file://internal/tool/read.go#L1-L100)
- [internal/server/pricing_routes.go:1-130](file://internal/server/pricing_routes.go#L1-L130)
- [web/src/components/token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

## 性能与成本考量
- 估算准确性
  - 使用 rune 计数与混合系数，较字节估测更贴近真实 Token 分布，减少误判导致的过早/过晚压缩。
- 上下文利用率
  - 软/硬阈值与近期保留预算按比例分配，Ollama 分支更保守，兼顾速度与稳定性。
- 工具输出控制
  - 分级限流显著降低单次工具调用的 Token 峰值，鼓励参数化分页与子目录限定，提升整体效率。
- 成本优化
  - 推理模式按需启用；按 Agent 类型收紧输出预算；优先使用低价模型做摘要与检索。
- 缓存友好
  - 固定 viewport、避免每轮重复注入日期、稳定工具定义顺序，提升 KV 缓存命中率。

[本节为通用指导，不直接分析具体文件]

## 故障排查指南
- 实时定价不可用
  - 现象：/pricing 返回错误或不支持 provider。
  - 排查：确认 provider 是否为 openrouter；检查 OPENROUTER_API_KEY 或数据库配置；查看缓存是否过期。
- 工具输出被截断
  - 现象：工具返回提示“已截断”。
  - 处理：使用 read 的 offset/limit、codebase_map 的 subdir/max_depth、doc_search 的 top_k 与更精确 query。
- 上下文超限
  - 现象：触发压缩或拒绝请求。
  - 处理：检查 estimateRequestTokens 与 Soft/Hard 阈值；缩短系统提示或减少工具定义；启用更激进的 Ollama 策略。
- 成本估算异常
  - 现象：前端成本为空或偏低。
  - 处理：确认动态价格可用；若不可用，回退到目录静态价格；检查模型 ID 匹配逻辑。

章节来源
- [internal/server/pricing_routes.go:41-130](file://internal/server/pricing_routes.go#L41-L130)
- [internal/tool/output_limit.go:31-66](file://internal/tool/output_limit.go#L31-L66)
- [internal/agent/context_budget.go:38-98](file://internal/agent/context_budget.go#L38-L98)
- [web/src/components/token-pill.tsx:21-94](file://web/src/components/token-pill.tsx#L21-L94)

## 结论
MiniCode 的 Token 优化策略贯穿“估算—预算—压缩—限流—缓存—成本”全链路：以准确的 Token 估算为基础，结合模型感知的上下文预算与分级限流，辅以提示词工程与工具调用优化，显著提升上下文利用率与 KV 缓存命中率，并通过实时定价与前端成本估算形成闭环监控。建议在复杂任务中优先使用低成本模型完成摘要与检索，按需开启推理模式，并结合参数化分页与子目录限定控制输出规模。

[本节为总结性内容，不直接分析具体文件]

## 附录
- 落地清单与测试要点
  - 日期仅首条注入、L1 硬顶、同 turn 工具滑动窗口、Agent 工具裁剪、分级 tool output cap、grep 条数限制、短轮次跳过摘要、memory 批量写、按 Agent output 预算、Reasoning 默认 off、Plan 聊天去重、Breakdown 精简、viewport 固定、Ollama 激进压缩。
  - 相关测试覆盖 token_opt_test、breakdown_test、provider/output_limit_test。

章节来源
- [documents/TokenOptimization_20260708.md:1-36](file://documents/TokenOptimization_20260708.md#L1-L36)