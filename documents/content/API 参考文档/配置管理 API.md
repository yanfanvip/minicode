# 配置管理 API

<cite>
**本文引用的文件**   
- [routes.go](file://internal/server/routes.go)
- [config_routes.go](file://internal/server/config_routes.go)
- [theme_routes.go](file://internal/server/theme_routes.go)
- [provider_routes.go](file://internal/server/provider_routes.go)
- [pricing_routes.go](file://internal/server/pricing_routes.go)
- [presets.go](file://internal/provider/presets.go)
- [memory_store.go](file://internal/session/memory_store.go)
- [search_store.go](file://internal/session/search_store.go)
- [callgraph_agent_store.go](file://internal/session/callgraph_agent_store.go)
- [provider_store.go](file://internal/session/provider_store.go)
- [004_theme.sql](file://internal/db/004_theme.sql)
- [012_memory_config.sql](file://internal/db/012_memory_config.sql)
- [013_provider_config.sql](file://internal/db/013_provider_config.sql)
- [025_search_config.sql](file://internal/db/025_search_config.sql)
- [021_callgraph_agent_config.sql](file://internal/db/021_callgraph_agent_config.sql)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与缓存](#性能与缓存)
8. [故障排除指南](#故障排除指南)
9. [结论](#结论)
10. [附录：接口清单与数据模型](#附录接口清单与数据模型)

## 简介
本文件系统化梳理“配置管理”相关后端 API，覆盖系统配置、主题设置、提供商（Provider）配置、价格信息等。文档面向开发者与运维人员，提供获取、更新、验证、批量操作等能力说明；同时给出配置文件的数据模型、默认值策略、迁移策略以及最佳实践与排障建议。

## 项目结构
配置相关的 HTTP 路由集中在服务器路由注册中，具体处理逻辑分布在多个 handler 文件中；持久化层通过 session 包访问数据库表；预设与协议类型由 provider 包维护。

```mermaid
graph TB
Client["客户端"] --> Router["HTTP 路由<br/>/api/*"]
Router --> ConfigH["配置处理器<br/>handleConfig / handleModels 等"]
Router --> ThemeH["主题处理器<br/>GET/POST/DELETE /theme"]
Router --> ProviderH["提供商处理器<br/>/providers/config*"]
Router --> PricingH["定价处理器<br/>/pricing"]
ConfigH --> SessionMem["记忆配置存储<br/>Get/Set MemoryConfig"]
ConfigH --> SessionSearch["搜索配置存储<br/>Get/Set SearchConfig"]
ConfigH --> SessionCG["调用图代理配置存储<br/>Get/Set CallGraphAgentConfig"]
ThemeH --> DBTheme["主题表 theme"]
ProviderH --> SessionProv["提供商配置存储<br/>Get/Set/Delete ProviderConfig"]
ProviderH --> Presets["提供商预设与协议类型<br/>ResolveProviderConfig"]
PricingH --> Cache["内存价格缓存"]
PricingH --> OpenRouter["OpenRouter 模型列表 API"]
```

图表来源
- [routes.go:39-75](file://internal/server/routes.go#L39-L75)
- [config_routes.go:182-304](file://internal/server/config_routes.go#L182-L304)
- [theme_routes.go:201-289](file://internal/server/theme_routes.go#L201-L289)
- [provider_routes.go:104-329](file://internal/server/provider_routes.go#L104-L329)
- [pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

章节来源
- [routes.go:39-75](file://internal/server/routes.go#L39-L75)

## 核心组件
- 系统配置查询：返回运行期目录、端口、监听方式、状态/数据目录、记忆/MCP/搜索开关及连接状态等。
- 主题设置：按工作区目录维度保存并派生完整调色板，支持读取、写入、删除。
- 提供商配置：支持创建自定义提供商、列出/更新/删除配置、在线校验凭据。
- 价格信息：按提供商拉取实时模型价格（当前仅 OpenRouter 支持），带小时级内存缓存。

章节来源
- [config_routes.go:182-186](file://internal/server/config_routes.go#L182-L186)
- [theme_routes.go:201-289](file://internal/server/theme_routes.go#L201-L289)
- [provider_routes.go:104-329](file://internal/server/provider_routes.go#L104-L329)
- [pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

## 架构总览
配置管理采用“路由 → 处理器 → 存储/外部服务”的分层设计：
- 路由层：统一挂载于 /api，负责鉴权中间件、CORS、压缩与安全头。
- 处理器层：解析请求参数、执行业务规则（如掩码敏感字段、派生主题色）、触发副作用（刷新模型列表、重载提供商）。
- 存储层：session 包封装 SQL 操作，使用 ON CONFLICT 实现幂等 upsert。
- 外部集成：OpenRouter 模型列表用于价格；MCP/WebSearch 等运行时状态在配置响应中暴露。

```mermaid
sequenceDiagram
participant C as "客户端"
participant R as "路由层"
participant H as "处理器"
participant S as "存储层(session)"
participant P as "外部服务(OpenRouter)"
C->>R : GET /api/providers/config
R->>H : handleGetProviderConfigs()
H->>S : GetAllProviderConfigs()
S-->>H : []ProviderConfig(脱敏)
H-->>C : JSON 列表
C->>R : POST /api/providers/config/custom/foo
R->>H : handleSetProviderConfig()
H->>S : SetProviderConfig()
H-->>C : JSON(脱敏)
```

图表来源
- [routes.go:70-73](file://internal/server/routes.go#L70-L73)
- [provider_routes.go:104-191](file://internal/server/provider_routes.go#L104-L191)
- [provider_store.go:39-76](file://internal/session/provider_store.go#L39-L76)

## 详细组件分析

### 系统配置接口
- 功能
  - 返回全局运行配置与工作区路径、状态/数据目录、记忆/MCP/搜索开关与连通性。
  - 聚合模型列表（含内置与自定义提供商的可用模型、是否启用、图片支持、价格等）。
- 关键行为
  - 记忆配置：若未显式设置嵌入提供商/模型，回退到本地嵌入器与默认模型。
  - MCP/搜索：根据管理器状态与连接情况返回布尔标志。
  - 模型列表：合并注册表动态模型与用户偏好，过滤不可用提供商。
- 典型错误
  - 读取失败返回 500；请求体无效返回 400。

章节来源
- [config_routes.go:142-186](file://internal/server/config_routes.go#L142-L186)
- [config_routes.go:46-140](file://internal/server/config_routes.go#L46-L140)

### 主题设置接口
- 功能
  - 按目录维度保存主题，支持读取、写入、删除。
  - 输入单一主色，自动派生 accent/hover/soft/ring/onPrimary/glow/tint 等 CSS 变量值。
- 数据模型与默认值
  - 主色为空时拒绝写入；无记录时读取返回默认蓝色系派生主题。
  - 派生算法包含亮度钳制与对比度计算，保证暗色背景可读性。
- 持久化
  - 使用 INSERT ... ON CONFLICT 进行幂等写入，附带更新时间戳。

```mermaid
flowchart TD
Start(["接收 primaryColor"]) --> Validate["校验 hex 格式"]
Validate --> |无效| Fallback["回退默认主色 #6366f1"]
Validate --> |有效| Compute["RGB→HSL 转换与亮度钳制"]
Compute --> Derive["派生 accent/hover/soft/ring/onPrimary/glow/tint"]
Derive --> Persist["INSERT/UPDATE theme 表"]
Persist --> End(["返回完整主题对象"])
```

图表来源
- [theme_routes.go:130-199](file://internal/server/theme_routes.go#L130-L199)
- [theme_routes.go:220-270](file://internal/server/theme_routes.go#L220-L270)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

章节来源
- [theme_routes.go:201-289](file://internal/server/theme_routes.go#L201-L289)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

### 提供商配置接口
- 功能
  - 列出所有已配置的自定义提供商（API Key 脱敏为占位符）。
  - 创建/更新/删除自定义提供商；支持在线校验凭据（不持久化）。
  - 支持预设类型与自定义端点两种模式，自动解析 wire 协议与基础 URL。
- 关键行为
  - 当 apiKey 传入特殊标记时，保留已有密钥或置空。
  - 非预设类型必须提供 baseUrl；否则返回 400。
  - 更新后触发提供商重载，使新配置生效。
- 预设与协议
  - 内置多种云厂商与开源方案预设，映射到 openai_compat/anthropic_compat/ollama 协议。
  - ResolveProviderConfig 可回填默认名称与基础 URL。

```mermaid
classDiagram
class ProviderPreset {
+string ID
+string Label
+string BaseURL
+string WireType
}
class ProviderConfig {
+string ProviderID
+string DisplayName
+string ProviderType
+string APIKey
+string BaseURL
+int64 UpdatedAt
}
class ProviderStore {
+GetProviderConfig()
+GetAllProviderConfigs()
+SetProviderConfig()
+DeleteProviderConfig()
+MaskedProviderConfig()
}
ProviderStore --> ProviderConfig : "读写"
ProviderConfig --> ProviderPreset : "可选预设"
```

图表来源
- [presets.go:5-11](file://internal/provider/presets.go#L5-L11)
- [provider_store.go:10-18](file://internal/session/provider_store.go#L10-L18)
- [provider_store.go:39-96](file://internal/session/provider_store.go#L39-L96)

章节来源
- [provider_routes.go:104-329](file://internal/server/provider_routes.go#L104-L329)
- [provider_store.go:39-96](file://internal/session/provider_store.go#L39-L96)
- [presets.go:105-175](file://internal/provider/presets.go#L105-L175)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)

### 价格信息接口
- 功能
  - 按 provider 查询模型价格（USD/百万 token 输入）。
  - 当前仅支持 openrouter；ollama 返回空映射；其他 provider 提示不支持。
- 缓存策略
  - 进程内按 provider 维度缓存，有效期一小时，读多写少场景降低外部依赖压力。
- 认证优先级
  - 优先使用数据库中 openrouter 提供商的 API Key，其次回退环境变量。

```mermaid
sequenceDiagram
participant C as "客户端"
participant R as "路由层"
participant H as "handleGetPricing"
participant PC as "价格缓存"
participant OR as "OpenRouter API"
C->>R : GET /api/pricing?provider=openrouter
R->>H : handleGetPricing()
H->>PC : 读取缓存(1h)
alt 命中缓存
PC-->>H : 价格映射
H-->>C : JSON 价格
else 未命中
H->>OR : GET /api/v1/models
OR-->>H : 模型与定价
H->>PC : 写入缓存
H-->>C : JSON 价格
end
```

图表来源
- [pricing_routes.go:39-86](file://internal/server/pricing_routes.go#L39-L86)
- [pricing_routes.go:88-129](file://internal/server/pricing_routes.go#L88-L129)

章节来源
- [pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

### 记忆配置接口
- 功能
  - 获取/设置记忆模块配置（是否启用、嵌入提供商/模型、API Key、可选 BaseURL）。
  - 更新后应用至运行时，并在嵌入提供商/模型变化时异步重建索引。
- 默认值
  - 未初始化时返回默认嵌入提供商为 local；API Key 以占位符返回。
- 变更影响
  - 若嵌入提供商或模型发生变化，后台任务会刷新全部记忆索引。

章节来源
- [config_routes.go:188-239](file://internal/server/config_routes.go#L188-L239)
- [memory_store.go:22-81](file://internal/session/memory_store.go#L22-L81)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)

### 搜索配置接口
- 功能
  - 获取/设置全局搜索开关与是否使用真实浏览器 Profile。
  - 设置后即时应用 WebSearch 配置并返回最新连通状态。
- 默认值
  - 未初始化时返回禁用状态。

章节来源
- [config_routes.go:264-298](file://internal/server/config_routes.go#L264-L298)
- [search_store.go:17-58](file://internal/session/search_store.go#L17-L58)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)

### 调用图代理配置接口
- 功能
  - 获取/设置调用图构建代理指令开关。
- 默认值
  - 未初始化时默认启用。

章节来源
- [config_routes.go:241-262](file://internal/server/config_routes.go#L241-L262)
- [callgraph_agent_store.go:15-44](file://internal/session/callgraph_agent_store.go#L15-L44)
- [021_callgraph_agent_config.sql:1-9](file://internal/db/021_callgraph_agent_config.sql#L1-L9)

## 依赖关系分析
- 路由层依赖处理器，处理器依赖 session 存储与 provider 预设/校验工具。
- 主题处理器直接操作 theme 表；提供商处理器依赖 provider_store 与 presets。
- 价格处理器依赖进程内缓存与外部 OpenRouter API。

```mermaid
graph LR
Routes["routes.go"] --> Cfg["config_routes.go"]
Routes --> Theme["theme_routes.go"]
Routes --> Prov["provider_routes.go"]
Routes --> Price["pricing_routes.go"]
Cfg --> Mem["memory_store.go"]
Cfg --> Srch["search_store.go"]
Cfg --> CG["callgraph_agent_store.go"]
Prov --> ProvStore["provider_store.go"]
Prov --> Preset["presets.go"]
Price --> Cache["内存缓存"]
Price --> OR["OpenRouter API"]
```

图表来源
- [routes.go:39-75](file://internal/server/routes.go#L39-L75)
- [config_routes.go:182-304](file://internal/server/config_routes.go#L182-L304)
- [theme_routes.go:201-289](file://internal/server/theme_routes.go#L201-L289)
- [provider_routes.go:104-329](file://internal/server/provider_routes.go#L104-L329)
- [pricing_routes.go:39-129](file://internal/server/pricing_routes.go#L39-L129)

章节来源
- [routes.go:39-75](file://internal/server/routes.go#L39-L75)

## 性能与缓存
- 价格缓存：按 provider 维度缓存一小时，显著降低外部 API 调用频率。
- 主题派生：纯 CPU 计算，复杂度 O(1)，对 UI 渲染友好。
- 配置更新副作用：记忆配置变更可能触发全量重索引，建议在低峰期执行。

[本节为通用指导，无需源码引用]

## 故障排除指南
- 提供商配置无法保存
  - 检查 baseUrl 是否为空（非预设类型必填）。
  - 确认 providerType 是否在允许集合内。
  - 查看 400/500 错误响应定位问题。
- 在线校验失败
  - 确认网络可达与超时（默认 20s）。
  - 核对 API Key 与 BaseURL 是否正确。
- 主题写入失败
  - 校验 primaryColor 是否为合法十六进制。
  - 检查数据库权限与磁盘空间。
- 价格接口报错
  - 确认 provider 参数为 openrouter。
  - 检查 OpenRouter API Key 是否配置（DB 优先于环境变量）。
  - 关注 502 网关错误与网络异常。

章节来源
- [provider_routes.go:132-191](file://internal/server/provider_routes.go#L132-L191)
- [provider_routes.go:208-254](file://internal/server/provider_routes.go#L208-L254)
- [theme_routes.go:220-270](file://internal/server/theme_routes.go#L220-L270)
- [pricing_routes.go:56-86](file://internal/server/pricing_routes.go#L56-L86)

## 结论
配置管理 API 围绕“安全、幂等、可扩展”的原则设计：敏感字段脱敏、upsert 语义避免重复写入、预设与协议解耦便于扩展新供应商。配合主题派生与价格缓存，兼顾用户体验与系统性能。建议在生产环境结合环境变量与数据库双通道管理密钥，并对高风险变更（如记忆嵌入提供商切换）安排在低峰时段执行。

[本节为总结，无需源码引用]

## 附录：接口清单与数据模型

### 路由与处理器映射
- /api/config → 系统配置
- /api/models, /api/models/refresh → 模型列表与刷新
- /api/theme, /api/theme/{directory} → 主题 CRUD
- /api/memory/config → 记忆配置
- /api/search/config → 搜索配置
- /api/callgraph/agent-config → 调用图代理配置
- /api/providers/config, /api/providers/config/* → 提供商配置
- /api/pricing → 价格信息

章节来源
- [routes.go:39-75](file://internal/server/routes.go#L39-L75)

### 数据模型与默认值
- 主题 theme
  - 字段：directory, primary_color, accent, accent_hover, accent_soft, accent_ring, on_primary, glow, tint, updated_at
  - 默认：未记录时返回默认蓝色系派生主题
- 提供商配置 provider_config
  - 字段：provider_id, display_name, provider_type, api_key, base_url, time_updated
  - 默认：provider_type 缺省为 openai_compat；API Key 响应脱敏为占位符
- 记忆配置 memory_config
  - 字段：enabled, embed_provider_id, embed_model, embed_api_key, embed_base_url, chat_* 预留, time_updated
  - 默认：未初始化返回 embed_provider_id=local
- 搜索配置 search_config
  - 字段：enabled, use_real_profile, time_updated
  - 默认：未初始化返回 disabled=false
- 调用图代理配置 callgraph_agent_config
  - 字段：enabled
  - 默认：未初始化返回 enabled=true

章节来源
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)
- [021_callgraph_agent_config.sql:1-9](file://internal/db/021_callgraph_agent_config.sql#L1-L9)
- [provider_store.go:22-37](file://internal/session/provider_store.go#L22-L37)
- [memory_store.go:22-43](file://internal/session/memory_store.go#L22-L43)
- [search_store.go:17-35](file://internal/session/search_store.go#L17-L35)
- [callgraph_agent_store.go:15-27](file://internal/session/callgraph_agent_store.go#L15-L27)

### 迁移策略
- 所有配置表均使用 CREATE TABLE IF NOT EXISTS 与 ON CONFLICT 实现幂等初始化与更新。
- 新增字段时建议通过增量迁移脚本添加，并提供向下兼容的默认值。
- 对于敏感字段（如 API Key），保持响应脱敏策略一致，避免泄露。

章节来源
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)
- [021_callgraph_agent_config.sql:1-9](file://internal/db/021_callgraph_agent_config.sql#L1-L9)