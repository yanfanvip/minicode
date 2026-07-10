# KV Cache 机制

<cite>
**本文引用的文件**   
- [internal/provider/provider.go](file://internal/provider/provider.go)
- [internal/provider/openai.go](file://internal/provider/openai.go)
- [internal/provider/anthropic.go](file://internal/provider/anthropic.go)
- [internal/provider/cache_log.go](file://internal/provider/cache_log.go)
- [internal/agent/loop.go](file://internal/agent/loop.go)
- [internal/server/cache_stats_routes.go](file://internal/server/cache_stats_routes.go)
- [documents/KV_Cache_Optimization_Plan.md](file://documents/KV_Cache_Optimization_Plan.md)
- [documents/Code_Retrieval_Memory_KV_Cache_Optimization.md](file://documents/Code_Retrieval_Memory_KV_Cache_Optimization.md)
- [documents/KV_Cache_Implementation_Progress.md](file://documents/KV_Cache_Implementation_Progress.md)
- [documents/Cache_Monitoring_Guide.md](file://documents/Cache_Monitoring_Guide.md)
</cite>

## 目录
1. [引言](#引言)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与优化](#性能与优化)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录](#附录)

## 引言
本文件系统性阐述 MiniCode 的 KV Cache（键值缓存）机制，覆盖工作原理、缓存策略、实现细节、命中率监控、性能指标收集、配置优化建议以及与主流 LLM 提供商的集成方式。文档基于仓库中的实际代码与文档进行提炼，确保可落地、可验证。

## 项目结构
KV Cache 相关能力横跨“Agent 层 → Provider 层 → HTTP 请求层”，并在服务端提供统计接口：
- Agent 层负责构建稳定 System Prompt、注入会话标识与缓存控制参数
- Provider 层将缓存控制映射为各厂商 API 的具体字段（如 OpenAI 的 metadata/session_id、cache_control；Anthropic 的 system blocks cache_control）
- 服务端暴露缓存统计接口，用于前端可视化与运营分析

```mermaid
graph TB
A["Agent Loop<br/>构造请求"] --> B["Provider 抽象<br/>StreamRequest + CacheControl"]
B --> C["OpenAI Provider<br/>metadata.session_id + tools/message cache_control"]
B --> D["Anthropic Provider<br/>system blocks cache_control"]
C --> E["HTTP 请求<br/>/chat/completions"]
D --> F["HTTP 请求<br/>/v1/messages"]
G["Server 缓存统计接口<br/>/api/cache-stats/*"] --> H["前端页面<br/>缓存监控"]
```

图表来源
- [internal/agent/loop.go:1964-2000](file://internal/agent/loop.go#L1964-L2000)
- [internal/provider/provider.go:74-109](file://internal/provider/provider.go#L74-L109)
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

章节来源
- [internal/provider/provider.go:74-109](file://internal/provider/provider.go#L74-L109)
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/agent/loop.go:1964-2000](file://internal/agent/loop.go#L1964-L2000)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

## 核心组件
- StreamRequest 与 CacheControl
  - StreamRequest 新增 SessionID 与 CacheControl 字段，用于会话关联与缓存控制
  - CacheControl 当前包含 Enabled 开关，后续可扩展更细粒度策略
- Provider 适配
  - OpenAI：通过 metadata.session_id 传递会话上下文；对工具定义或消息附加 cache_control
  - Anthropic：使用 system blocks 数组，为系统提示块添加 cache_control
- 日志与状态描述
  - DescribeKVCacheStatus 输出可读的 KV Cache 状态，便于调试
- 统计接口
  - 提供会话级与整体级别的缓存命中统计、Token 用量、成本估算等

章节来源
- [internal/provider/provider.go:74-109](file://internal/provider/provider.go#L74-L109)
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/provider/cache_log.go:1-18](file://internal/provider/cache_log.go#L1-L18)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

## 架构总览
下图展示一次带 KV Cache 的请求从 Agent 到 Provider 再到远端 API 的完整流程，以及缓存命中数据的回传路径。

```mermaid
sequenceDiagram
participant Agent as "Agent Loop"
participant Prov as "Provider(OpenAI/Anthropic)"
participant API as "LLM 提供商API"
participant Srv as "Server 统计接口"
Agent->>Prov : 构建 StreamRequest(SessionID, CacheControl)
Prov->>API : 发送请求(携带 session_id / cache_control)
API-->>Prov : 返回流式事件(含 usage : cache_read/write)
Prov-->>Agent : 转发事件并聚合 TokenUsage
Agent->>Srv : 记录/查询缓存统计(可选)
Srv-->>Agent : 返回命中率、Token 用量、成本等
```

图表来源
- [internal/agent/loop.go:1964-2000](file://internal/agent/loop.go#L1964-L2000)
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

## 详细组件分析

### 组件一：缓存控制与请求结构
- StreamRequest 扩展
  - 新增 SessionID 用于会话关联
  - 新增 CacheControl 用于启用缓存控制
- 设计要点
  - 向后兼容：未设置时不影响现有行为
  - 可扩展：未来可增加 CacheHistoryCount、AnchorMessageIDs 等字段

```mermaid
classDiagram
class StreamRequest {
+string Model
+[]string System
+[]ModelMessage Messages
+[]ToolDefinition Tools
+float64 Temperature
+int MaxTokens
+context.Context Abort
+string SessionID
+string ReasoningMode
+*CacheControl CacheControl
+float64 FrequencyPenalty
+float64 PresencePenalty
}
class CacheControl {
+bool Enabled
}
```

图表来源
- [internal/provider/provider.go:74-109](file://internal/provider/provider.go#L74-L109)

章节来源
- [internal/provider/provider.go:74-109](file://internal/provider/provider.go#L74-L109)

### 组件二：OpenAI Provider 集成
- 会话关联
  - 当 provider 非 Ollama 且开启缓存控制时，在请求体中写入 metadata.session_id
- 缓存标记
  - 对最后一个 tool 定义或消息附加 cache_control（ephemeral），以支持系统/工具定义的缓存
- 兼容性处理
  - 排除不支持 stream_options 的旧版 Ollama
  - 仅在支持的 provider 上启用 cache_control

```mermaid
flowchart TD
Start(["进入 StreamChat"]) --> BuildBody["构建请求体"]
BuildBody --> CheckCC{"CacheControl.Enabled ?"}
CheckCC --> |否| SkipCC["不附加 cache_control"]
CheckCC --> |是| ApplyCC["为最后一条工具/消息附加 cache_control"]
ApplyCC --> MetaCheck{"provider 是否支持 metadata?"}
MetaCheck --> |是| AddMeta["写入 metadata.session_id"]
MetaCheck --> |否| NoMeta["跳过 session_id"]
SkipCC --> SendReq["发送 HTTP 请求"]
AddMeta --> SendReq
NoMeta --> SendReq
SendReq --> End(["完成"])
```

图表来源
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)

章节来源
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)

### 组件三：Anthropic Provider 集成
- 系统提示块化
  - 将 BaseSystem/System 合并为 blocks 数组，首个 block 可附加 cache_control
  - SessionSummary 作为动态部分，不参与缓存
- 工具定义缓存
  - 最后一个 tool 定义可附加 cache_control
- 兼容性处理
  - 仅对支持 cache_control 的场景启用

```mermaid
flowchart TD
StartA(["进入 Anthropic StreamChat"]) --> SysBuild["构建 system blocks"]
SysBuild --> CCEnabled{"CacheControl.Enabled ?"}
CCEnabled --> |是| MarkSys["为第一个 system block 附加 cache_control"]
CCEnabled --> |否| KeepSys["保持字符串形式"]
MarkSys --> ToolMark["为最后一个 tool 附加 cache_control"]
KeepSys --> ToolMark
ToolMark --> SendA["发送 HTTP 请求"]
SendA --> EndA(["完成"])
```

图表来源
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)

章节来源
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)

### 组件四：Agent 层稳定性与日期注入
- P0 修复：移除 System Prompt 中的动态时间戳，保证多次请求的 System 内容一致，从而提升 KV Cache 命中率
- 日期信息注入：在首个 user message 中注入当前日期，避免影响 System 稳定性
- 结果：System 完全稳定，用户侧仍可获得日期信息

```mermaid
flowchart TD
S(["构建 System Prompt"]) --> Stable["移除动态时间戳"]
Stable --> InjectDate["在首个 user message 注入日期"]
InjectDate --> BuildMsgs["转换为 Provider 消息"]
BuildMsgs --> Next(["进入 Provider 层"])
```

图表来源
- [internal/agent/loop.go:1964-2000](file://internal/agent/loop.go#L1964-L2000)
- [internal/agent/loop.go:1840-1949](file://internal/agent/loop.go#L1840-L1949)

章节来源
- [internal/agent/loop.go:1964-2000](file://internal/agent/loop.go#L1964-L2000)
- [internal/agent/loop.go:1840-1949](file://internal/agent/loop.go#L1840-L1949)

### 组件五：缓存状态日志与诊断
- DescribeKVCacheStatus 输出人类可读的状态，区分 disabled、skipped、enabled 等场景
- 便于快速定位为何某些 provider 未生效

章节来源
- [internal/provider/cache_log.go:1-18](file://internal/provider/cache_log.go#L1-L18)

### 组件六：缓存统计与监控
- 接口
  - 会话级统计：按会话汇总输入/输出 token、缓存读写、命中率、成本
  - 整体统计：跨会话聚合，支持按时间范围过滤
- 计算
  - 命中率 = cacheRead / inputTokens（单条消息）
  - 平均命中率 = 所有请求命中率均值
- 用途
  - 前端可视化、趋势分析、模型对比、成本评估

章节来源
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)
- [documents/Cache_Monitoring_Guide.md:1-52](file://documents/Cache_Monitoring_Guide.md#L1-L52)

## 依赖关系分析
- Agent 层依赖 Provider 抽象，统一封装缓存控制与会话关联
- Provider 层分别对接 OpenAI 与 Anthropic 的 API 特性
- Server 层读取会话消息中的 TokenUsage 进行统计聚合

```mermaid
graph LR
Agent["Agent Loop"] --> ProvIF["Provider 接口"]
ProvIF --> OA["OpenAI Provider"]
ProvIF --> AN["Anthropic Provider"]
OA --> HTTP1["HTTP /chat/completions"]
AN --> HTTP2["HTTP /v1/messages"]
Stats["Server 统计接口"] --> DB["会话存储(消息+TokenUsage)"]
```

图表来源
- [internal/provider/provider.go:123-127](file://internal/provider/provider.go#L123-L127)
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

章节来源
- [internal/provider/provider.go:123-127](file://internal/provider/provider.go#L123-L127)
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

## 性能与优化

### 缓存命中率与收益
- 预期效果
  - P0+P1 完成后，OpenAI 场景下命中率可从 <10% 提升至 50-60%，响应时间降低 30-40%，Token 成本减少 30-40%
- 关键因素
  - System Prompt 稳定性（P0）
  - 会话关联（SessionID）
  - 精确缓存标记（cache_control）

章节来源
- [documents/KV_Cache_Implementation_Progress.md:1-405](file://documents/KV_Cache_Implementation_Progress.md#L1-L405)

### 不同场景下的调优建议
- 使用原生 OpenAI 以获得最佳 KV Cache 效果
- 对于不支持 cache_control 的 provider，依赖上下文压缩（compaction）来管理 token
- 关注日志中的 kv_cache 状态，确认是否真正启用

章节来源
- [documents/Code_Retrieval_Memory_KV_Cache_Optimization.md:1-231](file://documents/Code_Retrieval_Memory_KV_Cache_Optimization.md#L1-L231)

### 监控指标与数据源
- 指标
  - 总请求数、平均缓存命中率、总 Token 用量、总成本、缓存节省估算
- 数据来源
  - 每条 assistant 消息的 TokenUsage（input/output/cache_read/cache_write）
  - 会话元数据（model、title、session_type）

章节来源
- [documents/Cache_Monitoring_Guide.md:1-52](file://documents/Cache_Monitoring_Guide.md#L1-L52)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)

## 故障排查指南
- 现象：某些 provider 出现 400 错误或不生效
  - 检查 DescribeKVCacheStatus 日志，确认是否为“skipped (provider unsupported)”
  - 确认 provider 是否支持 cache_control 与 metadata.session_id
- 现象：命中率低
  - 确认 System Prompt 是否稳定（无动态时间戳）
  - 确认首个 user message 是否注入了日期，而非放入 System
  - 确认 SessionID 是否正确传递到 Provider
- 现象：无法查看统计
  - 确认接口调用参数（range、sessionID）正确
  - 确认消息中存在 TokenUsage 数据

章节来源
- [internal/provider/cache_log.go:1-18](file://internal/provider/cache_log.go#L1-L18)
- [internal/server/cache_stats_routes.go:112-160](file://internal/server/cache_stats_routes.go#L112-L160)
- [documents/Code_Retrieval_Memory_KV_Cache_Optimization.md:1-231](file://documents/Code_Retrieval_Memory_KV_Cache_Optimization.md#L1-L231)

## 结论
MiniCode 的 KV Cache 机制通过“稳定的 System Prompt + 会话关联 + 精确缓存标记”的组合，显著提升了缓存命中率与响应速度，同时降低了 Token 成本。配合完善的监控接口与日志诊断，可在多 provider 环境下获得一致的体验与可观测性。后续可按计划引入模型感知的智能压缩策略与更细粒度的缓存锚点，进一步提升长期会话的缓存效率。

## 附录

### 与 LLM 提供商的集成与兼容性
- OpenAI
  - 支持 metadata.session_id 与 cache_control（tools/messages）
  - 默认启用 stream_options.include_usage（旧版 Ollama 除外）
- Anthropic
  - 支持 system blocks 的 cache_control
  - 工具定义支持 cache_control
- Ollama 与其他兼容端点
  - 若不支持 cache_control，则自动跳过，避免 400 错误

章节来源
- [internal/provider/openai.go:640-694](file://internal/provider/openai.go#L640-L694)
- [internal/provider/anthropic.go:331-383](file://internal/provider/anthropic.go#L331-L383)
- [internal/provider/cache_log.go:1-18](file://internal/provider/cache_log.go#L1-L18)

### 缓存键生成与失效机制（概念说明）
- 键生成
  - 由提供商根据请求体（含 System、Messages、Tools、Metadata）计算哈希，形成 KV Cache 键
- 失效条件
  - System Prompt 变化（如动态时间戳）会导致键变化，缓存失效
  - 会话切换（SessionID 变化）会建立新的缓存空间
- 建议
  - 保持 System 稳定
  - 合理划分动态与静态内容（BaseSystem vs SessionSummary）

[本节为概念性说明，无需源码引用]

### 内存管理与生命周期（概念说明）
- 服务端侧
  - 缓存统计基于会话消息持久化，按时间范围聚合
- 提供商侧
  - ephemeral 类型缓存通常随会话生命周期存在，具体由提供商管理
- 建议
  - 定期清理长期未活跃会话的统计与索引
  - 关注提供商的缓存过期策略

[本节为概念性说明，无需源码引用]