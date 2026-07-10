# Web 界面设置

<cite>
**本文引用的文件**   
- [general.tsx](file://web/src/pages/settings/general.tsx)
- [models.tsx](file://web/src/pages/settings/models.tsx)
- [mcp.tsx](file://web/src/pages/settings/mcp.tsx)
- [layout.tsx](file://web/src/pages/settings/layout.tsx)
- [about.tsx](file://web/src/pages/settings/about.tsx)
- [client.ts](file://web/src/api/client.ts)
- [theme.tsx](file://web/src/context/theme.tsx)
- [config_routes.go](file://internal/server/config_routes.go)
- [theme_routes.go](file://internal/server/theme_routes.go)
- [search_store.go](file://internal/session/search_store.go)
- [012_memory_config.sql](file://internal/db/012_memory_config.sql)
- [013_provider_config.sql](file://internal/db/013_provider_config.sql)
- [025_search_config.sql](file://internal/db/025_search_config.sql)
- [004_theme.sql](file://internal/db/004_theme.sql)
- [mcp-config.ts](file://web/src/lib/mcp-config.ts)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与一致性](#性能与一致性)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：常用配置场景与导入导出](#附录：常用配置场景与导入导出)

## 简介
本文件面向使用 MiniCode Web UI 的用户与维护者，系统化说明“设置”页面中各项配置的用途、默认值、验证规则、影响范围以及持久化机制。覆盖的模块包括：
- 通用设置（工作区信息、Agent 记忆、调用图指令、Web 搜索、主题、模型概览）
- 模型与提供商管理（内置/自定义提供商、端点与密钥、模型启用与默认选择）
- MCP 工具配置（本地 stdio 与远程 SSE/HTTP，兼容 Cursor mcp.json）
- 主题设置（按项目目录保存主色调并自动推导完整调色板）

同时提供配置同步策略、错误处理与常见问题定位方法，并在附录给出常用操作指引与导入导出建议。

## 项目结构
设置页由统一布局壳与多个子页面组成，前端通过 API 客户端与后端路由交互，数据最终落库或写入全局配置文件。

```mermaid
graph TB
subgraph "前端"
L["设置布局<br/>layout.tsx"]
G["通用设置<br/>general.tsx"]
M["模型设置<br/>models.tsx"]
P["MCP 设置<br/>mcp.tsx"]
A["关于<br/>about.tsx"]
T["主题上下文<br/>theme.tsx"]
C["API 客户端<br/>client.ts"]
end
subgraph "后端"
CR["配置路由<br/>config_routes.go"]
TR["主题路由<br/>theme_routes.go"]
SS["搜索配置存储<br/>search_store.go"]
end
subgraph "持久化"
DB1["memory_config 表<br/>012_memory_config.sql"]
DB2["provider_config 表<br/>013_provider_config.sql"]
DB3["search_config 表<br/>025_search_config.sql"]
DB4["theme 表<br/>004_theme.sql"]
end
L --> G
L --> M
L --> P
L --> A
G --> C
M --> C
P --> C
T --> C
C --> CR
C --> TR
CR --> SS
CR --> DB1
CR --> DB2
CR --> DB3
TR --> DB4
```

图表来源
- [layout.tsx:1-165](file://web/src/pages/settings/layout.tsx#L1-L165)
- [general.tsx:1-699](file://web/src/pages/settings/general.tsx#L1-L699)
- [models.tsx:1-800](file://web/src/pages/settings/models.tsx#L1-L800)
- [mcp.tsx:1-601](file://web/src/pages/settings/mcp.tsx#L1-L601)
- [theme.tsx:1-108](file://web/src/context/theme.tsx#L1-L108)
- [client.ts:1-800](file://web/src/api/client.ts#L1-L800)
- [config_routes.go:1-350](file://internal/server/config_routes.go#L1-L350)
- [theme_routes.go:1-292](file://internal/server/theme_routes.go#L1-L292)
- [search_store.go:1-57](file://internal/session/search_store.go#L1-L57)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

章节来源
- [layout.tsx:1-165](file://web/src/pages/settings/layout.tsx#L1-L165)

## 核心组件
- 通用设置（General）
  - 工作区信息与连接状态展示
  - Agent 记忆：开关 + Embedding 提供商/模型选择（支持 local 与远程 OpenAI 兼容等）
  - 调用图 Agent 指令：开关控制构建/计划 Agent 是否主动维护代码知识图谱
  - Web 搜索：开关控制每条消息一次 web_search（20 条结果 + Top3 正文抓取）
  - 主题：选择主色，自动生成 accent/accent-hover/accent-soft/accent-ring/on-primary/glow/tint 并保存到当前目录
  - 模型概览：统计已启用/可用/提供商/自定义数量，并提供默认模型选择入口
- 模型设置（Models）
  - 提供商管理：添加/编辑/删除内置或自定义提供商；支持预设端点与自定义协议类型（OpenAI 兼容/Ollama/Anthropic 兼容）
  - 模型列表：按提供商分组，支持启用/禁用、新增自定义模型、刷新模型列表
  - 默认模型：在通用设置中选择首页与新会话默认模型
- MCP 设置（MCP）
  - 可视化编辑器与 JSON 模式互转，支持本地 stdio 与远程 SSE/HTTP
  - 服务器条目校验、批量测试、保存后自动重连
  - 与 Cursor mcp.json 格式兼容
- 主题上下文（Theme Context）
  - 从后端获取主题并注入 CSS 变量，支持重置为默认

章节来源
- [general.tsx:1-699](file://web/src/pages/settings/general.tsx#L1-L699)
- [models.tsx:1-800](file://web/src/pages/settings/models.tsx#L1-L800)
- [mcp.tsx:1-601](file://web/src/pages/settings/mcp.tsx#L1-L601)
- [theme.tsx:1-108](file://web/src/context/theme.tsx#L1-L108)

## 架构总览
设置项的前端交互流程如下：用户输入 → 前端校验 → 调用 API 客户端 → 后端路由解析与持久化 → 返回最新状态 → 前端更新 UI。

```mermaid
sequenceDiagram
participant U as "用户"
participant UI as "设置页面<br/>general.tsx / models.tsx / mcp.tsx"
participant API as "API 客户端<br/>client.ts"
participant S as "后端路由<br/>config_routes.go / theme_routes.go"
participant DB as "数据库/全局配置<br/>*.sql"
U->>UI : 修改某项设置
UI->>UI : 前端校验如颜色格式、URL、ID 唯一性等
UI->>API : 发起请求GET/POST/PATCH/DELETE
API->>S : 转发到对应处理器
S->>DB : 读取/写入配置内存/搜索/主题/提供商
DB-->>S : 返回结果
S-->>API : 响应最新状态
API-->>UI : 返回数据
UI->>UI : 更新信号量/CSS 变量/列表
```

图表来源
- [general.tsx:1-699](file://web/src/pages/settings/general.tsx#L1-L699)
- [models.tsx:1-800](file://web/src/pages/settings/models.tsx#L1-L800)
- [mcp.tsx:1-601](file://web/src/pages/settings/mcp.tsx#L1-L601)
- [client.ts:1-800](file://web/src/api/client.ts#L1-L800)
- [config_routes.go:1-350](file://internal/server/config_routes.go#L1-L350)
- [theme_routes.go:1-292](file://internal/server/theme_routes.go#L1-L292)

## 详细组件分析

### 通用设置（General）
- 工作区信息
  - 显示当前目录、连接状态、分支（如有）
- Agent 记忆
  - 字段：enabled、embedProviderId、embedModel、embedBaseUrl
  - 默认值：未启用；本地嵌入模型提示 bge-small-zh-v1.5
  - 验证：仅当启用时要求提供商与模型有效；远程需 Base URL
  - 影响：新会话立即生效；切换提供商/模型后异步重建索引
  - 持久化：memory_config 表
- 调用图 Agent 指令
  - 字段：enabled
  - 默认值：开启
  - 影响：构建/计划 Agent 读写代码知识图谱
  - 持久化：全局配置（后端内存/会话层）
- Web 搜索
  - 字段：enabled、useRealProfile
  - 默认值：关闭
  - 限制：每条用户消息仅一次 web_search（20 条 + Top3 正文）
  - 持久化：search_config 单行记录
- 主题
  - 字段：primaryColor（#RRGGBB 或 #RGB）
  - 默认值：蓝色 #3b82f6
  - 验证：十六进制颜色格式
  - 影响：生成 accent/accent-hover/accent-soft/accent-ring/on-primary/glow/tint 并注入 CSS 变量
  - 持久化：按目录保存到 theme 表
- 模型概览与默认模型
  - 统计：已启用/可用/提供商/自定义
  - 默认模型：用于首页与新会话，可在聊天框切换

```mermaid
flowchart TD
Start(["打开通用设置"]) --> Load["加载记忆/搜索/主题/模型状态"]
Load --> ToggleMem{"启用 Agent 记忆?"}
ToggleMem --> |是| SetMem["选择提供商/模型/可选 Base URL"]
ToggleMem --> |否| SkipMem["保持关闭"]
SetMem --> SaveMem["保存并应用必要时重建索引"]
SkipMem --> Next1["继续"]
Next1 --> ToggleSearch{"启用 Web 搜索?"}
ToggleSearch --> |是| EnableSearch["保存搜索配置"]
ToggleSearch --> |否| KeepSearch["保持关闭"]
EnableSearch --> Next2["继续"]
KeepSearch --> Next2
Next2 --> ThemePick["选择主色/预设/输入 HEX"]
ThemePick --> ValidateHex{"HEX 合法?"}
ValidateHex --> |否| ShowErr["显示错误"]
ValidateHex --> |是| SaveTheme["保存主题并注入 CSS 变量"]
SaveTheme --> DefaultModel["选择默认模型可选"]
DefaultModel --> End(["完成"])
```

图表来源
- [general.tsx:1-699](file://web/src/pages/settings/general.tsx#L1-L699)
- [client.ts:258-285](file://web/src/api/client.ts#L258-L285)
- [client.ts:423-450](file://web/src/api/client.ts#L423-L450)
- [config_routes.go:188-239](file://internal/server/config_routes.go#L188-L239)
- [config_routes.go:278-298](file://internal/server/config_routes.go#L278-L298)
- [theme_routes.go:220-270](file://internal/server/theme_routes.go#L220-L270)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

章节来源
- [general.tsx:1-699](file://web/src/pages/settings/general.tsx#L1-L699)
- [client.ts:258-285](file://web/src/api/client.ts#L258-L285)
- [client.ts:423-450](file://web/src/api/client.ts#L423-L450)
- [config_routes.go:188-239](file://internal/server/config_routes.go#L188-L239)
- [config_routes.go:278-298](file://internal/server/config_routes.go#L278-L298)
- [theme_routes.go:220-270](file://internal/server/theme_routes.go#L220-L270)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

### 模型与提供商设置（Models）
- 提供商管理
  - 支持内置提供商与自定义端点；可指定协议类型（OpenAI 兼容/Ollama/Anthropic 兼容）
  - 字段：providerId、displayName、providerType、apiKey、baseUrl、envKeySet/envBaseURLSet
  - 验证：Base URL 必填；自定义需显示名称；支持环境变量注入提示
  - 影响：注册动态模型列表、刷新模型缓存
- 模型列表
  - 按提供商分组，支持启用/禁用、新增自定义模型、删除自定义模型
  - 默认模型：在通用设置中选择
- 刷新模型
  - 触发后端刷新注册器并返回最新模型列表

```mermaid
classDiagram
class ProviderConfig {
+string providerId
+string displayName
+string providerType
+string apiKey
+string baseUrl
+bool envKeySet
+bool envBaseURLSet
}
class ModelInfo {
+string id
+string name
+string providerId
+bool enabled
+bool isCustom
}
class ModelsSettings {
+reloadProviders()
+handleAddCustomProvider()
+handleDeleteCustom(id)
+toggleModel(model, enabled)
}
ModelsSettings --> ProviderConfig : "创建/更新/删除"
ModelsSettings --> ModelInfo : "启用/禁用/添加"
```

图表来源
- [models.tsx:1-800](file://web/src/pages/settings/models.tsx#L1-L800)
- [client.ts:287-338](file://web/src/api/client.ts#L287-L338)
- [client.ts:396-421](file://web/src/api/client.ts#L396-L421)
- [config_routes.go:46-140](file://internal/server/config_routes.go#L46-L140)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)

章节来源
- [models.tsx:1-800](file://web/src/pages/settings/models.tsx#L1-L800)
- [client.ts:287-338](file://web/src/api/client.ts#L287-L338)
- [client.ts:396-421](file://web/src/api/client.ts#L396-L421)
- [config_routes.go:46-140](file://internal/server/config_routes.go#L46-L140)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)

### MCP 工具设置（MCP）
- 编辑器模式
  - 可视化模式：表单式编辑服务器条目（本地/远程），实时序列化为 JSON
  - JSON 模式：直接编辑原始 mcp.json 内容，支持回写到可视化视图
- 服务器条目校验
  - ID 唯一且符合命名规范；本地需 command；远程需 http(s) URL
- 保存与测试
  - 保存并重连；测试全部服务器连通性与工具数
- 兼容性
  - 与 Cursor mcp.json 兼容，支持 stdio/sse/http/auto

```mermaid
sequenceDiagram
participant U as "用户"
participant V as "可视化编辑器<br/>mcp.tsx"
participant J as "JSON 编辑器<br/>mcp.tsx"
participant L as "校验/序列化<br/>mcp-config.ts"
participant API as "API 客户端<br/>client.ts"
participant S as "后端 MCP 管理"
U->>V : 编辑服务器条目
V->>L : 序列化/校验
L-->>V : 错误或草稿
U->>J : 切换到 JSON 模式
J->>L : 解析 raw → 草稿
L-->>J : 错误或草稿
U->>V : 保存
V->>API : setMCPConfig({raw})
API->>S : 写入全局配置并尝试重连
S-->>API : 返回连接状态/工具数
API-->>V : 更新 UI
```

图表来源
- [mcp.tsx:1-601](file://web/src/pages/settings/mcp.tsx#L1-L601)
- [mcp-config.ts:1-207](file://web/src/lib/mcp-config.ts#L1-L207)
- [client.ts:840-897](file://web/src/api/client.ts#L840-L897)

章节来源
- [mcp.tsx:1-601](file://web/src/pages/settings/mcp.tsx#L1-L601)
- [mcp-config.ts:1-207](file://web/src/lib/mcp-config.ts#L1-L207)
- [client.ts:840-897](file://web/src/api/client.ts#L840-L897)

### 主题设置（Theme）
- 输入与推导
  - 输入 primaryColor（#RRGGBB/#RGB），后端计算 accent/accent-hover/accent-soft/accent-ring/on-primary/glow/tint
  - 对极端亮度进行钳制以保证对比度
- 持久化与应用
  - 按目录保存到 theme 表；前端通过 CSS 变量即时应用
  - 支持重置为默认主题

```mermaid
flowchart TD
Pick["选择主色"] --> Validate["校验 HEX 格式"]
Validate --> |失败| Err["显示错误"]
Validate --> |成功| Derive["后端推导完整调色板"]
Derive --> Persist["写入 theme 表按目录"]
Persist --> Apply["前端注入 CSS 变量"]
Apply --> Done["主题生效"]
```

图表来源
- [general.tsx:587-699](file://web/src/pages/settings/general.tsx#L587-L699)
- [theme.tsx:1-108](file://web/src/context/theme.tsx#L1-L108)
- [theme_routes.go:129-200](file://internal/server/theme_routes.go#L129-L200)
- [theme_routes.go:220-270](file://internal/server/theme_routes.go#L220-L270)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

章节来源
- [general.tsx:587-699](file://web/src/pages/settings/general.tsx#L587-L699)
- [theme.tsx:1-108](file://web/src/context/theme.tsx#L1-L108)
- [theme_routes.go:129-200](file://internal/server/theme_routes.go#L129-L200)
- [theme_routes.go:220-270](file://internal/server/theme_routes.go#L220-L270)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

## 依赖关系分析
- 前端
  - 设置页面依赖 API 客户端；主题上下文依赖主题 API；MCP 编辑器依赖 mcp-config 工具库
- 后端
  - 配置路由聚合各配置项的 GET/SET 接口；主题路由独立处理调色板推导与持久化
- 持久化
  - memory_config、provider_config、search_config、theme 四个表分别承载不同配置
- 外部集成
  - 模型提供商通过注册器动态发现；MCP 支持本地进程与远程 SSE/HTTP

```mermaid
graph LR
G["通用设置"] --> CL["API 客户端"]
M["模型设置"] --> CL
P["MCP 设置"] --> CL
T["主题上下文"] --> CL
CL --> CR["配置路由"]
CL --> TR["主题路由"]
CR --> DB1["memory_config"]
CR --> DB2["provider_config"]
CR --> DB3["search_config"]
TR --> DB4["theme"]
```

图表来源
- [client.ts:1-800](file://web/src/api/client.ts#L1-L800)
- [config_routes.go:1-350](file://internal/server/config_routes.go#L1-L350)
- [theme_routes.go:1-292](file://internal/server/theme_routes.go#L1-L292)
- [012_memory_config.sql:1-16](file://internal/db/012_memory_config.sql#L1-L16)
- [013_provider_config.sql:1-11](file://internal/db/013_provider_config.sql#L1-L11)
- [025_search_config.sql:1-10](file://internal/db/025_search_config.sql#L1-L10)
- [004_theme.sql:1-16](file://internal/db/004_theme.sql#L1-L16)

章节来源
- [client.ts:1-800](file://web/src/api/client.ts#L1-L800)
- [config_routes.go:1-350](file://internal/server/config_routes.go#L1-L350)
- [theme_routes.go:1-292](file://internal/server/theme_routes.go#L1-L292)

## 性能与一致性
- 记忆配置变更后的索引重建采用异步后台任务，避免阻塞用户操作
- 主题推导在后端进行，减少前端计算开销并确保一致的色彩对比度
- MCP 保存后自动重连，连接状态反馈及时
- 搜索配置切换会联动 MCP 工具集，注意首次启用时的网络与资源下载耗时

[本节为通用指导，不直接分析具体文件]

## 故障排查指南
- 通用
  - 检查浏览器控制台错误与 API 响应码；确认工作区目录与权限
- 记忆配置
  - 若切换提供商/模型后索引未更新，等待后台任务完成或重试
- 主题
  - 颜色无效将显示错误；确保输入为 #RRGGBB 或 #RGB
- MCP
  - 可视化模式切换 JSON 时报错多为 JSON 格式问题；先修复再切换
  - 本地命令路径或参数错误会导致连接失败；远程 URL 必须为 http(s)
- 模型
  - 自定义提供商无法列出模型时，检查 Base URL 与 API Key；使用“刷新模型”按钮

章节来源
- [general.tsx:1-699](file://web/src/pages/settings/general.tsx#L1-L699)
- [mcp.tsx:1-601](file://web/src/pages/settings/mcp.tsx#L1-L601)
- [client.ts:1-800](file://web/src/api/client.ts#L1-L800)

## 结论
MiniCode 的设置体系以“前端表单 + 后端路由 + 持久化存储”为核心，兼顾易用性与扩展性。通用设置聚焦关键能力开关与外观定制，模型设置提供灵活的提供商与模型管理，MCP 设置实现强大的工具生态接入。所有配置均具备明确的验证规则与持久化策略，并通过前后端协作保证一致性与即时生效。

[本节为总结，不直接分析具体文件]

## 附录：常用配置场景与导入导出

### 常用配置场景
- 启用本地嵌入模型（无需联网）
  - 通用设置 → Agent 记忆 → 启用 → 选择 local → 使用默认模型提示 → 保存
- 配置远程 OpenAI 兼容提供商
  - 模型设置 → 添加提供商 → 选择“OpenAI 兼容” → 填写 Base URL 与 API Key → 保存 → 刷新模型
- 启用 Web 搜索
  - 通用设置 → Web 搜索 → 启用 → 保存（首次可能下载 Lightpanda 组件）
- 设置项目主题
  - 通用设置 → 主题 → 选择主色或输入 HEX → 保存（自动推导并注入 CSS 变量）
- 添加本地 MCP 服务器
  - MCP 设置 → 添加本地服务器 → 填写命令与参数 → 保存并重连

[本节为操作指引，不直接分析具体文件]

### 配置导入导出与备份恢复
- 主题
  - 导出：通过后端主题 API 查询当前目录的主题并保存 JSON
  - 恢复：调用设置主题 API 传入 primaryColor 与目标目录
- MCP 配置
  - 导出：在 JSON 模式下复制 mcp.json 内容
  - 恢复：粘贴到 JSON 编辑器并保存，系统会自动重连
- 模型与提供商
  - 导出：导出 provider_config 表或记录各提供商的 Base URL 与 API Key（注意敏感信息保护）
  - 恢复：在模型设置中逐一添加/编辑提供商并保存

[本节为通用建议，不直接分析具体文件]