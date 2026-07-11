# AI 提供商集成

<cite>
**本文引用的文件**
- [internal/provider/provider.go](file://internal/provider/provider.go)
- [internal/provider/openai.go](file://internal/provider/openai.go)
- [internal/provider/anthropic.go](file://internal/provider/anthropic.go)
- [internal/provider/local.go](file://internal/provider/local.go)
- [internal/provider/custom.go](file://internal/provider/custom.go)
- [internal/provider/presets.go](file://internal/provider/presets.go)
- [internal/provider/models_catalog.go](file://internal/provider/models_catalog.go)
- [internal/provider/probe.go](file://internal/provider/probe.go)
- [internal/provider/cache_log.go](file://internal/provider/cache_log.go)
- [internal/provider/output_limit.go](file://internal/provider/output_limit.go)
- [internal/provider/reasoning.go](file://internal/provider/reasoning.go)
- [internal/provider/embedder.go](file://internal/provider/embedder.go)
- [internal/server/provider_routes.go](file://internal/server/provider_routes.go)
- [internal/server/pricing_routes.go](file://internal/server/pricing_routes.go)
- [internal/session/model_store.go](file://internal/session/model_store.go)
- [internal/db/023_model_capability.sql](file://internal/db/023_model_capability.sql)
- [documents/Cache_Monitoring_Guide.md](file://documents/Cache_Monitoring_Guide.md)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与缓存优化](#性能与缓存优化)
8. [故障排除指南](#故障排除指南)
9. [结论](#结论)
10. [附录：配置示例与最佳实践](#附录配置示例与最佳实践)

## 简介
本文件面向“AI 提供商集成”主题，系统性阐述统一 Provider 接口设计与抽象机制，覆盖已支持的 OpenAI 兼容、Anthropic Claude、Ollama 本地模型以及国内主流云厂商预设。文档同时提供自定义提供商开发指南（接口实现要求、认证方式、错误处理）、配置示例与最佳实践，并解释模型能力检测、价格监控、缓存优化等关键功能，最后给出故障排除与性能调优建议。

## 项目结构
围绕 provider 子系统的关键文件组织如下：
- 统一接口与注册表：定义 Provider 接口、流式事件、模型信息、注册表与路由解析
- 具体提供商实现：OpenAI 兼容（含 Ollama/OpenRouter）、Anthropic 兼容、本地嵌入器
- 预设与目录：内置国内云厂商预设、模型目录与默认上下文窗口
- 能力探测与校验：图像能力探测、凭据校验
- 输出限制与推理模式：按提供商差异化注入请求字段
- 服务端集成：提供商配置 API、价格查询 API
- 会话与数据库：模型能力持久化、KV Cache 监控文档

```mermaid
graph TB
subgraph "Provider 核心"
PIF["Provider 接口<br/>StreamRequest/ModelInfo"]
REG["Registry 注册表"]
PRESET["预设与协议类型"]
CATALOG["模型目录与默认上下文窗口"]
end
subgraph "提供商实现"
OAI["OpenAI 兼容实现<br/>OpenAI/Ollama/OpenRouter"]
ANTH["Anthropic 兼容实现"]
LOCAL["本地嵌入器(无网络)"]
CUSTOM["自定义端点构建器"]
end
subgraph "能力与策略"
PROBE["图像能力探测"]
REASON["推理模式适配"]
LIMIT["输出长度限制"]
CACHELOG["KV Cache 状态描述"]
end
subgraph "服务端集成"
SRV_PRV["提供商配置路由"]
SRV_PRICE["价格查询路由"]
DB_CAP["模型能力持久化"]
end
PIF --> REG
PRESET --> CUSTOM
PRESET --> OAI
PRESET --> ANTH
CATALOG --> OAI
CATALOG --> ANTH
CUSTOM --> OAI
CUSTOM --> ANTH
PROBE --> REG
REASON --> OAI
REASON --> ANTH
LIMIT --> OAI
CACHELOG --> OAI
SRV_PRV --> CUSTOM
SRV_PRV --> REG
SRV_PRICE --> OAI
DB_CAP --> PROBE
```

图表来源
- [internal/provider/provider.go:123-141](file://internal/provider/provider.go#L123-L141)
- [internal/provider/openai.go:18-32](file://internal/provider/openai.go#L18-L32)
- [internal/provider/anthropic.go:18-29](file://internal/provider/anthropic.go#L18-L29)
- [internal/provider/local.go:26-49](file://internal/provider/local.go#L26-L49)
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/provider/models_catalog.go:70-116](file://internal/provider/models_catalog.go#L70-L116)
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/provider/reasoning.go:35-63](file://internal/provider/reasoning.go#L35-L63)
- [internal/provider/output_limit.go:46-76](file://internal/provider/output_limit.go#L46-L76)
- [internal/provider/cache_log.go:5-18](file://internal/provider/cache_log.go#L5-L18)
- [internal/server/provider_routes.go:131-163](file://internal/server/provider_routes.go#L131-L163)
- [internal/server/pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)
- [internal/session/model_store.go:84-108](file://internal/session/model_store.go#L84-L108)

章节来源
- [internal/provider/provider.go:123-141](file://internal/provider/provider.go#L123-L141)
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/provider/models_catalog.go:70-116](file://internal/provider/models_catalog.go#L70-L116)

## 核心组件
- 统一 Provider 接口
  - ID(): 提供商标识
  - Models(): 返回可用模型清单（含价格、是否支持图片、上下文窗口）
  - StreamChat(ctx, req): 流式对话，返回事件通道
  - Embedder 可选接口：Embed() 文本向量；EmbedModel() 嵌入模型ID
  - ModelRefresher 可选接口：RefreshModels() 刷新模型列表
- 注册表 Registry
  - 注册/获取/列出 Provider
  - 模型路由：优先自定义映射，其次内置模型，最后回退到首个 Provider
  - 默认选择：基于优先级顺序
- 流式事件与请求体
  - StreamEvent：文本增量、工具调用开始/增量/结束、推理、完成、用量、错误
  - StreamRequest：模型、系统提示、会话摘要、消息、工具、温度、最大输出、中止上下文、会话ID、推理模式、缓存控制、频率/存在惩罚等
- 模型信息与目录
  - ModelInfo：包含输入/输出单价、是否支持图片、上下文窗口等
  - 目录 AnthropicModels/OpenAIModels：权威静态目录，用于 UI 展示与能力推断
- 预设与协议类型
  - 内置国内云厂商预设（阿里云百炼、腾讯云、华为云、字节方舟、百度千帆、MiniMax、智谱、小米 MiMo、阶跃星辰、商汤 SenseNova、讯飞星辰、天翼云、中国移动、中国联通、九章云极等）
  - Wire 协议类型：ollama、openai_compat、anthropic_compat
- 自定义端点
  - BuildCustomProviders：从数据库读取 custom/* 配置并构建 Provider
  - NewCustomProvider：根据协议类型创建对应实现
- 能力探测与校验
  - ProbeImageSupport：发送最小图片探测多模态能力
  - ValidateCredentials：最小请求验证凭据有效性
- 输出限制与推理模式
  - ResolveMaxOutputTokens/ForAgent：按代理与推理模式计算预算
  - applyOpenAIReasoning/applyAnthropicReasoning：按提供商注入 thinking/reasoning 字段
- KV Cache 状态描述
  - DescribeKVCacheStatus：生成可读的 KV Cache 状态日志

章节来源
- [internal/provider/provider.go:123-141](file://internal/provider/provider.go#L123-L141)
- [internal/provider/provider.go:143-252](file://internal/provider/provider.go#L143-L252)
- [internal/provider/provider.go:254-294](file://internal/provider/provider.go#L254-L294)
- [internal/provider/provider.go:318-345](file://internal/provider/provider.go#L318-L345)
- [internal/provider/models_catalog.go:31-68](file://internal/provider/models_catalog.go#L31-L68)
- [internal/provider/models_catalog.go:70-116](file://internal/provider/models_catalog.go#L70-L116)
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/provider/presets.go:145-175](file://internal/provider/presets.go#L145-L175)
- [internal/provider/custom.go:1-36](file://internal/provider/custom.go#L1-L36)
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/provider/output_limit.go:15-44](file://internal/provider/output_limit.go#L15-L44)
- [internal/provider/reasoning.go:35-63](file://internal/provider/reasoning.go#L35-L63)
- [internal/provider/cache_log.go:5-18](file://internal/provider/cache_log.go#L5-L18)

## 架构总览
下图展示了从上层服务到各提供商实现的调用路径，以及能力探测、定价与缓存状态的交互。

```mermaid
sequenceDiagram
participant Client as "客户端/设置页"
participant Server as "服务端路由"
participant Reg as "Provider 注册表"
participant Impl as "具体提供商实现"
participant DB as "数据库(能力/配置)"
participant Price as "价格查询"
Client->>Server : 获取提供商配置/模型列表
Server->>Reg : List()/ListModels()
Reg-->>Server : []Provider / []ModelInfo
Server-->>Client : 配置/模型数据
Client->>Server : 测试凭据/创建自定义端点
Server->>Impl : ValidateCredentials()/NewCustomProvider()
Impl-->>Server : 成功/错误
Client->>Server : 发起聊天(流式)
Server->>Reg : ResolveProvider(modelID)
Reg-->>Server : Provider
Server->>Impl : StreamChat(req)
Impl-->>Server : 事件流(text/tool/reasoning/usage/finish/error)
Server-->>Client : 转发事件
Note over Impl,DB : 能力探测与持久化
Server->>DB : Get/Set/Delete 模型能力
Note over Server,Price : 价格监控
Server->>Price : 拉取 OpenRouter 定价
Price-->>Server : 模型→单价映射
```

图表来源
- [internal/server/provider_routes.go:131-163](file://internal/server/provider_routes.go#L131-L163)
- [internal/provider/provider.go:228-252](file://internal/provider/provider.go#L228-L252)
- [internal/provider/openai.go:540-781](file://internal/provider/openai.go#L540-L781)
- [internal/provider/anthropic.go:212-424](file://internal/provider/anthropic.go#L212-L424)
- [internal/session/model_store.go:84-108](file://internal/session/model_store.go#L84-L108)
- [internal/server/pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

## 详细组件分析

### 统一 Provider 接口与注册表
- 接口设计要点
  - 通过 Provider 接口屏蔽不同后端差异，统一使用 StreamRequest/StreamEvent 进行通信
  - Embedder 可选接口使同一注册表可承载嵌入能力
  - ModelRefresher 可选接口支持动态刷新模型列表
- 注册表行为
  - 线程安全读写锁保护
  - 自定义模型路由优先于内置模型
  - Default() 按固定优先级选择默认提供商
- 典型用法
  - 新建自定义端点：NewProviderWithConfig/NewCustomProvider
  - 刷新模型：RefreshModels()
  - 判断图片支持：ModelSupportsImages()

```mermaid
classDiagram
class Provider {
+ID() string
+Models() []ModelInfo
+StreamChat(ctx, req) (<-chan StreamEvent, error)
}
class Embedder {
+Embed(ctx, inputs) [][]float32
+EmbedModel() string
}
class ModelRefresher {
+RefreshModels() void
}
class Registry {
-providers map[string]Provider
-customModels map[string]string
+Register(p)
+Get(id) Provider
+List() []string
+ListModels() []ModelInfo
+ResolveProvider(modelID) Provider
+Default() Provider
+RefreshModels()
+ModelSupportsImages(modelID) bool
}
Provider <|.. OpenAIProvider
Provider <|.. AnthropicProvider
Provider <|.. LocalEmbedder
Embedder <|.. OpenAIProvider
Embedder <|.. LocalEmbedder
ModelRefresher <|.. OpenAIProvider
ModelRefresher <|.. AnthropicProvider
Registry --> Provider : "管理"
```

图表来源
- [internal/provider/provider.go:123-141](file://internal/provider/provider.go#L123-L141)
- [internal/provider/provider.go:143-252](file://internal/provider/provider.go#L143-L252)
- [internal/provider/provider.go:308-316](file://internal/provider/provider.go#L308-L316)
- [internal/provider/openai.go:18-32](file://internal/provider/openai.go#L18-L32)
- [internal/provider/anthropic.go:18-29](file://internal/provider/anthropic.go#L18-L29)
- [internal/provider/local.go:26-49](file://internal/provider/local.go#L26-L49)

章节来源
- [internal/provider/provider.go:123-141](file://internal/provider/provider.go#L123-L141)
- [internal/provider/provider.go:143-252](file://internal/provider/provider.go#L143-L252)
- [internal/provider/provider.go:308-316](file://internal/provider/provider.go#L308-L316)

### OpenAI 兼容提供商（含 Ollama/OpenRouter）
- 特点
  - 统一使用 Chat Completions 风格接口
  - 支持流式响应、工具调用、图片输入、推理模式、输出限制
  - 模型列表：云端动态拉取 /v1/models，本地回退静态目录
  - 重试与限流：对 429 与特定 400 错误进行指数退避重试
  - 兼容细节：Ollama 旧版本不支持 stream_options/name 字段时自动降级
- 关键流程
  - StreamChat：组装消息、工具、缓存控制、推理模式、输出限制，建立长连接并分片消费事件
  - Models：按提供商分支处理（OpenRouter 活跃默认集、Ollama 本地/云端回退、兼容端点动态拉取）
  - Embed：调用 /embeddings，支持环境变量覆盖嵌入模型

```mermaid
flowchart TD
Start(["进入 StreamChat"]) --> BuildReq["组装请求体<br/>messages/tools/cacheControl/reasoning/maxTokens"]
BuildReq --> SendHTTP["POST /chat/completions<br/>带鉴权头"]
SendHTTP --> Retry{"需要重试?"}
Retry --> |是| Backoff["等待退避时间"] --> Rebuild["重建请求并重试"] --> Retry
Retry --> |否| Stream["SSE 流式读取"]
Stream --> Events{"事件类型"}
Events --> |text_delta| EmitText["推送文本增量"]
Events --> |tool_call_*| EmitTool["推送工具调用事件"]
Events --> |reasoning| EmitThink["推送推理内容"]
Events --> |usage| EmitUsage["推送用量统计"]
Events --> |finish| EmitFinish["推送完成事件"]
Events --> |error| EmitError["推送错误事件"]
EmitText --> End(["结束"])
EmitTool --> End
EmitThink --> End
EmitUsage --> End
EmitFinish --> End
EmitError --> End
```

图表来源
- [internal/provider/openai.go:540-781](file://internal/provider/openai.go#L540-L781)
- [internal/provider/openai.go:413-538](file://internal/provider/openai.go#L413-L538)
- [internal/provider/openai.go:34-106](file://internal/provider/openai.go#L34-L106)

章节来源
- [internal/provider/openai.go:540-781](file://internal/provider/openai.go#L540-L781)
- [internal/provider/openai.go:413-538](file://internal/provider/openai.go#L413-L538)
- [internal/provider/openai.go:34-106](file://internal/provider/openai.go#L34-L106)

### Anthropic Claude 提供商
- 特点
  - 使用 Messages API，支持 system blocks、工具调用、图片块、thinking 推理
  - 模型列表：自定义端点动态拉取 /v1/models，否则返回静态目录
  - 流式事件：content_block_start/delta/stop、message_start/delta/stop、error 等
- 关键流程
  - StreamChat：将内部消息转换为 Anthropic content blocks，构造 system blocks 与 tools，开启流式
  - Models：动态或静态模型列表，支持 image 能力启发式推断

```mermaid
sequenceDiagram
participant S as "服务端"
participant A as "AnthropicProvider"
participant API as "Claude Messages API"
S->>A : StreamChat(req)
A->>A : 转换消息为 content blocks<br/>system blocks + tools
A->>API : POST /v1/messages (stream=true)
API-->>A : SSE 事件流
A-->>S : 标准化为 StreamEvent
```

图表来源
- [internal/provider/anthropic.go:212-424](file://internal/provider/anthropic.go#L212-L424)
- [internal/provider/anthropic.go:190-210](file://internal/provider/anthropic.go#L190-L210)

章节来源
- [internal/provider/anthropic.go:212-424](file://internal/provider/anthropic.go#L212-L424)
- [internal/provider/anthropic.go:190-210](file://internal/provider/anthropic.go#L190-L210)

### Ollama 本地模型
- 特点
  - 复用 OpenAI 兼容实现，但针对 Ollama 做兼容性处理（如 name/stream_options）
  - 模型列表：本地回退静态目录；云端动态拉取 /v1/models
  - 推理模式：reasoning_effort 字段
- 适用场景
  - 完全离线运行、私有部署、低成本实验

章节来源
- [internal/provider/openai.go:211-233](file://internal/provider/openai.go#L211-L233)
- [internal/provider/openai.go:446-476](file://internal/provider/openai.go#L446-L476)
- [internal/provider/reasoning.go:111-118](file://internal/provider/reasoning.go#L111-L118)

### 国内主流云厂商预设
- 预设范围
  - 阿里云百炼、腾讯云、华为云、字节方舟、百度千帆、MiniMax、智谱、小米 MiMo、阶跃星辰、商汤 SenseNova、讯飞星辰、天翼云、中国移动、中国联通、九章云极等
- 协议类型
  - 多数为 openai_compat，少数为 anthropic_compat 或 ollama
- 使用方式
  - 在设置中选择预设，自动填充 BaseURL 与显示名称
  - 保存后热重载，无需重启服务

章节来源
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/provider/presets.go:145-175](file://internal/provider/presets.go#L145-L175)

### 自定义提供商开发指南
- 接口实现要求
  - 必须实现 Provider 接口（ID/Models/StreamChat）
  - 可选实现 Embedder（Embed/EmbedModel）以支持嵌入
  - 可选实现 ModelRefresher（RefreshModels）以支持动态刷新
- 认证方式
  - Authorization: Bearer <apiKey>（OpenAI 兼容）
  - x-api-key: <apiKey>（Anthropic）
  - 若 apiKey 不含前缀则自动补全 Bearer
- 错误处理
  - 流式错误通过 EventError 上报
  - 非 200 状态码需读取 body 并包装错误
- 构建与注册
  - 使用 NewCustomProvider 按协议类型创建实例
  - 使用 BuildCustomProviders 批量从数据库加载 custom/* 配置
  - 使用 Registry.Register/RegisterCustomModel 注册与路由

章节来源
- [internal/provider/provider.go:254-294](file://internal/provider/provider.go#L254-L294)
- [internal/provider/custom.go:1-36](file://internal/provider/custom.go#L1-L36)
- [internal/provider/openai.go:702-712](file://internal/provider/openai.go#L702-L712)
- [internal/provider/anthropic.go:404-406](file://internal/provider/anthropic.go#L404-L406)

### 模型能力检测
- 目标
  - 确定模型是否接受图片输入，避免无效请求
- 流程
  - 优先读取持久化能力记录
  - 对于 Anthropic/OpenAI 静态目录，直接信任目录标记
  - 对其他提供商进行一次轻量探测（发送最小图片），成功后持久化
  - 探测失败或不明确时回退到名称启发式（不缓存）
- 持久化
  - model_capability 表存储 supports_images 与探测时间戳

```mermaid
flowchart TD
Start(["resolveImageSupport"]) --> ReadCap["读取持久化能力"]
ReadCap --> HasCap{"有记录?"}
HasCap --> |是| ReturnCap["返回缓存结果"]
HasCap --> |否| StaticCheck{"是否为 Anthropic/OpenAI 静态目录?"}
StaticCheck --> |是| UseCatalog["使用目录 SupportsImages"]
StaticCheck --> |否| Probe["发送最小图片探测"]
Probe --> Result{"探测明确?"}
Result --> |是| Persist["写入持久化"] --> ReturnProbe["返回探测结果"]
Result --> |否| Heuristic["名称启发式(不缓存)"] --> ReturnHeuristic["返回启发式结果"]
```

图表来源
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/session/model_store.go:84-108](file://internal/session/model_store.go#L84-L108)
- [internal/db/023_model_capability.sql:1-9](file://internal/db/023_model_capability.sql#L1-L9)

章节来源
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/session/model_store.go:84-108](file://internal/session/model_store.go#L84-L108)
- [internal/db/023_model_capability.sql:1-9](file://internal/db/023_model_capability.sql#L1-L9)

### 价格监控
- 目标
  - 获取模型单价（每百万 token 美元），辅助成本估算
- 实现
  - 服务端提供 /api/pricing?provider=openrouter 接口
  - 拉取 OpenRouter /v1/models 中的 pricing.prompt 并换算为每百万 token 价格
  - 本地 Ollama 免费；云端 Ollama 无公开定价 API
- 使用
  - 前端展示 Token 用量与成本估算，结合缓存命中率评估节省

章节来源
- [internal/server/pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)
- [documents/Cache_Monitoring_Guide.md:1-52](file://documents/Cache_Monitoring_Guide.md#L1-L52)

### 缓存优化与 KV Cache 状态
- 目标
  - 提升重复请求命中效率，降低延迟与成本
- 机制
  - StreamRequest.CacheControl.Enabled 启用缓存
  - 对 OpenAI 兼容提供商，在 system 与最后一个 tool 上标记 ephemeral 缓存控制
  - 对 Anthropic，在 system blocks 与最后一个 tool 上标记 cache_control
  - 对 Ollama/Anthropic 兼容端点跳过 KV Cache（当前不支持）
- 观测
  - DescribeKVCacheStatus 生成可读日志，便于排查
  - 监控页面展示命中率、Token 用量与成本

章节来源
- [internal/provider/openai.go:640-680](file://internal/provider/openai.go#L640-L680)
- [internal/provider/anthropic.go:332-369](file://internal/provider/anthropic.go#L332-L369)
- [internal/provider/cache_log.go:5-18](file://internal/provider/cache_log.go#L5-L18)
- [documents/Cache_Monitoring_Guide.md:1-52](file://documents/Cache_Monitoring_Guide.md#L1-L52)

## 依赖关系分析
- 组件耦合
  - Registry 聚合所有 Provider，解耦上层调用与具体实现
  - presets.go 集中维护国内云厂商预设，减少硬编码
  - models_catalog.go 作为单一事实源，统一管理模型元数据
- 外部依赖
  - HTTP 客户端用于模型列表拉取、聊天与嵌入请求
  - 数据库用于提供商配置与模型能力持久化
- 潜在循环依赖
  - 通过可选接口与工厂函数避免强耦合
- 接口契约
  - Provider/Embedder/ModelRefresher 明确方法签名与语义
  - StreamRequest/StreamEvent 规范跨提供商的数据交换格式

```mermaid
graph LR
REG["Registry"] --> OAI["OpenAIProvider"]
REG --> ANTH["AnthropicProvider"]
REG --> LOCAL["LocalEmbedder"]
PRESET["presets.go"] --> OAI
PRESET --> ANTH
CATALOG["models_catalog.go"] --> OAI
CATALOG --> ANTH
CUSTOM["custom.go"] --> OAI
CUSTOM --> ANTH
PROBE["probe.go"] --> REG
PRICE["pricing_routes.go"] --> OAI
```

图表来源
- [internal/provider/provider.go:143-252](file://internal/provider/provider.go#L143-L252)
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/provider/models_catalog.go:70-116](file://internal/provider/models_catalog.go#L70-L116)
- [internal/provider/custom.go:1-36](file://internal/provider/custom.go#L1-L36)
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/server/pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

章节来源
- [internal/provider/provider.go:143-252](file://internal/provider/provider.go#L143-L252)
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/provider/models_catalog.go:70-116](file://internal/provider/models_catalog.go#L70-L116)
- [internal/provider/custom.go:1-36](file://internal/provider/custom.go#L1-L36)
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/server/pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

## 性能与缓存优化
- 输出预算控制
  - 根据推理模式与代理类型调整 MaxTokens/MaxCompletionTokens，避免超长输出导致超时与浪费
- 推理模式适配
  - 针对不同提供商注入 thinking/reasoning 字段，平衡质量与成本
- 模型列表缓存
  - 动态拉取模型列表后进行内存缓存，避免频繁网络请求
- 重试与退避
  - 对 429 与特定 400 错误进行有限次重试，提高稳定性
- KV Cache 利用
  - 在 system 与工具定义上启用 ephemeral 缓存，提升重复请求命中率
- 本地嵌入器
  - 首次下载 ONNX 权重，后续零网络开销；并发推理串行化保证一致性

章节来源
- [internal/provider/output_limit.go:15-44](file://internal/provider/output_limit.go#L15-L44)
- [internal/provider/reasoning.go:35-63](file://internal/provider/reasoning.go#L35-L63)
- [internal/provider/openai.go:413-538](file://internal/provider/openai.go#L413-L538)
- [internal/provider/openai.go:717-769](file://internal/provider/openai.go#L717-L769)
- [internal/provider/cache_log.go:5-18](file://internal/provider/cache_log.go#L5-L18)
- [internal/provider/local.go:130-218](file://internal/provider/local.go#L130-L218)

## 故障排除指南
- 常见错误
  - 401/403：检查 API Key 是否正确、是否携带 Bearer 前缀
  - 429：触发重试逻辑，仍失败则降低并发或等待配额恢复
  - 400（body 读取失败）：内部会重试一次；多次失败请检查网络与上游服务
  - Ollama 旧版本：stream_options/name 字段不被支持，会自动降级
- 调试手段
  - 查看 DescribeKVCacheStatus 日志确认缓存是否生效
  - 使用 ValidateCredentials 快速验证凭据与端点可达性
  - 使用 ProbeImageSupport 定位多模态能力问题
- 持久化能力
  - 若模型能力缓存异常，可删除对应记录强制重新探测

章节来源
- [internal/provider/openai.go:717-769](file://internal/provider/openai.go#L717-L769)
- [internal/provider/cache_log.go:5-18](file://internal/provider/cache_log.go#L5-L18)
- [internal/provider/probe.go:41-83](file://internal/provider/probe.go#L41-L83)
- [internal/session/model_store.go:98-108](file://internal/session/model_store.go#L98-L108)

## 结论
通过统一的 Provider 接口与注册表，系统实现了跨多家 AI 提供商的一致接入与扩展。OpenAI 兼容与 Anthropic 两大协议覆盖了主流生态，Ollama 满足本地化需求，预设体系简化了国内云厂商接入。配合模型能力探测、价格监控与 KV Cache 优化，系统在可用性、成本与性能之间取得良好平衡。遵循本文的开发指南与最佳实践，可高效扩展新的提供商并保持系统稳定。

## 附录：配置示例与最佳实践
- 配置项说明
  - providerId：提供商唯一标识（内置或 custom/<slug>）
  - providerType：协议类型（openai_compat/anthropic_compat/ollama）
  - apiKey：访问密钥（部分提供商需 Bearer 前缀）
  - baseUrl：端点地址（预设可自动填充）
  - displayName：显示名称（可选）
- 推荐实践
  - 优先使用预设以减少配置错误
  - 对高频重复请求启用 KV Cache，关注命中率指标
  - 合理设置 MaxTokens 与推理模式，避免过度消耗
  - 定期刷新模型列表，确保 UI 与实际一致
  - 使用 ValidateCredentials 在上线前验证凭据与端点

章节来源
- [internal/provider/presets.go:13-96](file://internal/provider/presets.go#L13-L96)
- [internal/server/provider_routes.go:131-163](file://internal/server/provider_routes.go#L131-L163)
- [documents/Cache_Monitoring_Guide.md:1-52](file://documents/Cache_Monitoring_Guide.md#L1-L52)