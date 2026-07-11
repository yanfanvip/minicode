# MCP 集成 API

<cite>
**本文引用的文件**   
- [internal/mcp/client.go](file://internal/mcp/client.go)
- [internal/mcp/config.go](file://internal/mcp/config.go)
- [internal/mcp/configfile.go](file://internal/mcp/configfile.go)
- [internal/mcp/hub.go](file://internal/mcp/hub.go)
- [internal/mcp/provider.go](file://internal/mcp/provider.go)
- [internal/mcp/transport.go](file://internal/mcp/transport.go)
- [internal/mcp/resolve.go](file://internal/mcp/resolve.go)
- [internal/mcp/resolve_unix.go](file://internal/mcp/resolve_unix.go)
- [internal/mcp/resolve_windows.go](file://internal/mcp/resolve_windows.go)
- [internal/mcp/stdio_logger.go](file://internal/mcp/stdio_logger.go)
- [internal/server/mcp_manager.go](file://internal/server/mcp_manager.go)
- [internal/server/mcp_routes.go](file://internal/server/mcp_routes.go)
- [internal/server/routes.go](file://internal/server/routes.go)
- [web/src/lib/mcp-config.ts](file://web/src/lib/mcp-config.ts)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与超时](#性能与超时)
8. [错误处理与排障](#错误处理与排障)
9. [安全与权限](#安全与权限)
10. [客户端开发指南](#客户端开发指南)
11. [配置示例](#配置示例)
12. [结论](#结论)

## 简介
本文件面向开发者，系统化说明本项目对 MCP（Model Context Protocol）的集成实现，包括：
- MCP 服务器配置管理（文件格式、解析、合并、校验、持久化）
- 工具发现与调用（stdio、SSE、HTTP 传输；多服务器聚合命名空间）
- HTTP API 暴露（读取/保存/验证 MCP 配置，探测连接状态与工具列表）
- 协议消息与连接生命周期（初始化、列出工具、调用工具）
- 错误处理机制与调试技巧
- 外部工具集成的配置示例与安全注意事项
- 前端可视化编辑器与后端交互流程

## 项目结构
MCP 相关代码主要分布在 internal/mcp（协议与运行时）、internal/server（HTTP 接口与管理器）、web/src/lib（前端模型与序列化）。

```mermaid
graph TB
subgraph "服务端"
A["mcp_manager.go<br/>管理 Hub/配置/探测"]
B["mcp_routes.go<br/>HTTP 接口: /api/mcp/*"]
C["routes.go<br/>路由注册"]
end
subgraph "MCP 运行时"
D["client.go<br/>Client: stdio/SSE/HTTP"]
E["hub.go<br/>Hub: 多服务器聚合"]
F["configfile.go<br/>FileConfig 读写/合并/校验"]
G["transport.go<br/>传输类型常量/ServerEntry"]
H["resolve*.go<br/>命令解析/平台适配"]
I["provider.go<br/>ToolProvider 接口"]
J["stdio_logger.go<br/>静默日志"]
end
subgraph "前端"
K["mcp-config.ts<br/>草稿模型/序列化/校验"]
end
C --> B
B --> A
A --> E
E --> D
F --> A
G --> F
H --> F
I --> E
I --> D
K --> B
```

图表来源
- [internal/server/routes.go:39-68](file://internal/server/routes.go#L39-L68)
- [internal/server/mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [internal/server/mcp_manager.go:15-157](file://internal/server/mcp_manager.go#L15-L157)
- [internal/mcp/hub.go:12-154](file://internal/mcp/hub.go#L12-L154)
- [internal/mcp/client.go:26-187](file://internal/mcp/client.go#L26-L187)
- [internal/mcp/configfile.go:11-148](file://internal/mcp/configfile.go#L11-L148)
- [internal/mcp/transport.go:8-55](file://internal/mcp/transport.go#L8-L55)
- [internal/mcp/resolve.go:12-92](file://internal/mcp/resolve.go#L12-L92)
- [internal/mcp/resolve_unix.go:12-44](file://internal/mcp/resolve_unix.go#L12-L44)
- [internal/mcp/resolve_windows.go:10-32](file://internal/mcp/resolve_windows.go#L10-L32)
- [internal/mcp/provider.go:8-17](file://internal/mcp/provider.go#L8-L17)
- [internal/mcp/stdio_logger.go:9-33](file://internal/mcp/stdio_logger.go#L9-L33)
- [web/src/lib/mcp-config.ts:1-207](file://web/src/lib/mcp-config.ts#L1-207)

章节来源
- [internal/server/routes.go:39-68](file://internal/server/routes.go#L39-L68)
- [internal/server/mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [internal/server/mcp_manager.go:15-157](file://internal/server/mcp_manager.go#L15-L157)
- [internal/mcp/hub.go:12-154](file://internal/mcp/hub.go#L12-L154)
- [internal/mcp/client.go:26-187](file://internal/mcp/client.go#L26-L187)
- [internal/mcp/configfile.go:11-148](file://internal/mcp/configfile.go#L11-L148)
- [internal/mcp/transport.go:8-55](file://internal/mcp/transport.go#L8-L55)
- [internal/mcp/resolve.go:12-92](file://internal/mcp/resolve.go#L12-L92)
- [internal/mcp/resolve_unix.go:12-44](file://internal/mcp/resolve_unix.go#L12-L44)
- [internal/mcp/resolve_windows.go:10-32](file://internal/mcp/resolve_windows.go#L10-L32)
- [internal/mcp/provider.go:8-17](file://internal/mcp/provider.go#L8-L17)
- [internal/mcp/stdio_logger.go:9-33](file://internal/mcp/stdio_logger.go#L9-L33)
- [web/src/lib/mcp-config.ts:1-207](file://web/src/lib/mcp-config.ts#L1-207)

## 核心组件
- ToolProvider 接口：统一对外暴露工具集合与调用能力，Client 与 Hub 均实现该接口。
- Client：封装单个 MCP 服务器的连接、初始化、工具发现与工具调用，支持 stdio、SSE、HTTP。
- Hub：聚合多个 Client，将工具名以 serverId__toolName 形式命名，提供统一路由与调用。
- FileConfig/ServerEntry：Cursor/Claude Desktop 兼容的 JSON 配置文件结构与解析/合并/持久化逻辑。
- mcpManager：服务层管理器，负责加载配置、创建/复用 Hub、探测连接、暴露 REST 接口。
- 传输与平台适配：Transport 常量、ServerEntry 字段、命令解析与 npx/cmd/shell 包装。
- 前端模型：mcp-config.ts 提供草稿模型、序列化、校验与示例模板。

章节来源
- [internal/mcp/provider.go:8-17](file://internal/mcp/provider.go#L8-L17)
- [internal/mcp/client.go:26-187](file://internal/mcp/client.go#L26-L187)
- [internal/mcp/hub.go:12-154](file://internal/mcp/hub.go#L12-L154)
- [internal/mcp/configfile.go:11-148](file://internal/mcp/configfile.go#L11-L148)
- [internal/server/mcp_manager.go:15-157](file://internal/server/mcp_manager.go#L15-L157)
- [internal/mcp/transport.go:8-55](file://internal/mcp/transport.go#L8-L55)
- [web/src/lib/mcp-config.ts:1-207](file://web/src/lib/mcp-config.ts#L1-207)

## 架构总览
下图展示从 Web UI 到 MCP 服务器的端到端调用路径，以及配置管理与探测流程。

```mermaid
sequenceDiagram
participant FE as "前端(mcp-config.ts)"
participant API as "HTTP 接口(/api/mcp/*)"
participant MGR as "mcpManager"
participant HUB as "Hub"
participant CLI as "Client(stdio/SSE/HTTP)"
participant SRV as "MCP 服务器"
FE->>API : GET /api/mcp/config
API->>MGR : ReadRawConfig()
MGR->>MGR : LoadConfig()/SanitizeAutoDisable()
alt 已连接
MGR-->>API : connected=true, servers/status
else 未连接但有启用服务器
MGR->>MGR : probeMCPFile()
loop 每个启用的服务器
MGR->>HUB : NewHub().ConnectAll(...)
HUB->>CLI : NewClient(cfg)
CLI->>SRV : Initialize + ListTools
CLI-->>HUB : Tools()
end
MGR-->>API : servers[connected,error]
end
FE->>API : POST /api/mcp/config (raw)
API->>MGR : SaveRawConfig() -> Reload()
MGR->>HUB : ConnectAll(新配置)
HUB->>CLI : Initialize + ListTools
API-->>FE : 返回最新状态与错误信息
```

图表来源
- [internal/server/mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [internal/server/mcp_manager.go:75-157](file://internal/server/mcp_manager.go#L75-L157)
- [internal/mcp/hub.go:29-74](file://internal/mcp/hub.go#L29-L74)
- [internal/mcp/client.go:34-187](file://internal/mcp/client.go#L34-L187)

## 详细组件分析

### 组件：Client（单服务器客户端）
- 职责
  - 根据 ServerConfig 选择 stdio 或远程（SSE/HTTP）连接
  - 执行 Initialize 握手与 ListTools 工具发现
  - 提供 CallTool 调用并提取文本结果
  - 关闭连接与子进程
- 关键行为
  - stdio：通过命令行启动子进程，注入环境变量，捕获 stderr 尾部用于错误提示
  - 远程：按模式尝试 SSE 或 Streamable HTTP，带请求头与超时控制
  - 超时策略：初始化、列出工具、远程启动分别有独立超时
  - 错误包装：当出现“传输关闭/EOF”等时附加友好提示（npx 首次下载、非 JSON 日志等）

```mermaid
classDiagram
class Client {
- client
- tools map[string]ToolDef
- cfg ServerConfig
- mu sync.Mutex
+ NewClient(ctx, cfg) *Client
+ connectStdio(ctx) *Client
+ connectRemote(ctx) *Client
+ initialize(ctx) error
+ discoverTools(ctx) error
+ Close() error
+ HasTool(name) bool
+ Tools() map[string]ToolDef
+ CallTool(ctx, name, arguments) (string, time.Duration, error)
}
class ToolDef {
+ Name string
+ Description string
+ InputSchema json.RawMessage
}
class ServerConfig {
+ Transport string
+ Command string
+ Args []string
+ Env []string
+ URL string
+ Headers map[string]string
+ IsRemote() bool
}
Client --> ToolDef : "持有"
Client --> ServerConfig : "使用"
```

图表来源
- [internal/mcp/client.go:19-236](file://internal/mcp/client.go#L19-L236)
- [internal/mcp/config.go:8-21](file://internal/mcp/config.go#L8-L21)

章节来源
- [internal/mcp/client.go:34-187](file://internal/mcp/client.go#L34-L187)
- [internal/mcp/client.go:212-251](file://internal/mcp/client.go#L212-L251)
- [internal/mcp/client.go:253-308](file://internal/mcp/client.go#L253-L308)
- [internal/mcp/config.go:8-21](file://internal/mcp/config.go#L8-L21)

### 组件：Hub（多服务器聚合）
- 职责
  - 连接多个 MCP 服务器，合并工具命名空间为 serverId__toolName
  - 提供统一的 Tools() 与 CallTool() 路由
  - 维护连接计数、服务器 ID 列表与资源清理
- 关键行为
  - ConnectAll：逐个连接，记录首个错误，成功则注册工具
  - routeClient：按命名空间拆分 serverId 与 toolName，再转发至对应 Client

```mermaid
classDiagram
class Hub {
- mu sync.RWMutex
- servers map[string]*Client
- tools map[string]ToolDef
- toolOwner map[string]string
+ NewHub() *Hub
+ ConnectAll(ctx, servers) error
+ Tools() map[string]ToolDef
+ ConnectedCount() int
+ ServerIDs() []string
+ CallTool(ctx, name, arguments) (string, time.Duration, error)
+ Close() void
}
Hub --> Client : "管理多个"
```

图表来源
- [internal/mcp/hub.go:12-154](file://internal/mcp/hub.go#L12-L154)

章节来源
- [internal/mcp/hub.go:29-136](file://internal/mcp/hub.go#L29-L136)

### 组件：mcpManager（服务层管理）
- 职责
  - 加载全局配置、合并/比较、按需重建 Hub
  - 暴露 ReadRawConfig/SaveRawConfig/Reload/Status 等方法
  - 探测配置连通性并生成服务器状态列表
- 关键行为
  - ensureHub：若配置未变且已有连接则复用 Hub，否则关闭旧 Hub 并重建
  - probeMCPFile：临时连接各服务器，收集工具名与错误
  - serverStatusList：输出每个服务器的传输类型、命令/URL、是否连接及错误摘要

```mermaid
flowchart TD
Start(["进入 ensureHub"]) --> Load["LoadConfig() 读取并清洗配置"]
Load --> Enabled["EnabledServers() 获取启用列表"]
Enabled --> CheckCache{"配置未变且有连接?"}
CheckCache -- 是 --> ReturnHub["返回现有 Hub"]
CheckCache -- 否 --> Build["NewHub() + ConnectAll(...)"]
Build --> AnyConnected{"是否有至少一个连接成功?"}
AnyConnected -- 否 --> ReturnErr["返回首个错误"]
AnyConnected -- 是 --> UpdateState["更新 m.hub 与 m.config"]
UpdateState --> ReturnHub
```

图表来源
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/server/mcp_manager.go:203-224](file://internal/server/mcp_manager.go#L203-L224)
- [internal/server/mcp_manager.go:226-274](file://internal/server/mcp_manager.go#L226-L274)

章节来源
- [internal/server/mcp_manager.go:25-157](file://internal/server/mcp_manager.go#L25-L157)
- [internal/server/mcp_manager.go:203-274](file://internal/server/mcp_manager.go#L203-L274)

### 组件：HTTP API（/api/mcp/*）
- 接口定义
  - GET /api/mcp/config：读取原始配置、全局路径、当前连接状态与服务器列表
  - POST /api/mcp/config：保存 raw 配置并触发重载，返回新状态与可能的错误
  - POST /api/mcp/config/validate：仅校验 raw 配置并探测连通性，不持久化
- 响应字段
  - directory、configPath、globalConfigPath、raw、connected、toolCount、activeCommand、servers[]
  - servers 每项包含 id、transport、command/url、headers/env、disabled、connected、error 等

```mermaid
sequenceDiagram
participant FE as "前端"
participant API as "/api/mcp/config*"
participant MGR as "mcpManager"
FE->>API : GET /api/mcp/config
API->>MGR : ReadRawConfig()
MGR-->>API : raw, configPath, merged
API->>MGR : Status()
alt 未连接且存在启用服务器
API->>MGR : ensureHub() 或 probeMCPFile()
end
API-->>FE : {connected, toolCount, servers...}
```

图表来源
- [internal/server/mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [internal/server/routes.go:66-68](file://internal/server/routes.go#L66-L68)

章节来源
- [internal/server/mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [internal/server/routes.go:66-68](file://internal/server/routes.go#L66-L68)

### 组件：配置模型与序列化（FileConfig/ServerEntry）
- 结构要点
  - FileConfig.mcpServers：键为服务器 ID，值为 ServerEntry
  - ServerEntry：type/command/args/env/url/headers/disabled
  - TransportKind：由 type/url 推断 stdio/sse/http/auto
  - Valid：校验必要字段（本地需 command；远程需有效 URL）
- 功能
  - LoadFile/SaveFile：原子写入、缺失文件返回空配置
  - MergeConfigs：全局+项目覆盖
  - EnabledServers：过滤 disabled/无效项，转换为 ResolvedServer
  - SanitizeAutoDisable：无法解析命令的 stdio 条目自动禁用
  - ParseRaw/FormatRaw：前后端一致的 JSON 序列化/反序列化

```mermaid
erDiagram
FILECONFIG {
map mcpServers
}
SERVERENTRY {
string type
string command
string[] args
map env
string url
map headers
boolean disabled
}
FILECONFIG ||--o{ SERVERENTRY : "mcpServers"
```

图表来源
- [internal/mcp/configfile.go:11-148](file://internal/mcp/configfile.go#L11-L148)
- [internal/mcp/transport.go:15-55](file://internal/mcp/transport.go#L15-L55)

章节来源
- [internal/mcp/configfile.go:40-148](file://internal/mcp/configfile.go#L40-L148)
- [internal/mcp/configfile.go:169-196](file://internal/mcp/configfile.go#L169-L196)
- [internal/mcp/configfile.go:198-219](file://internal/mcp/configfile.go#L198-L219)
- [internal/mcp/transport.go:15-55](file://internal/mcp/transport.go#L15-L55)

### 组件：命令解析与平台适配（resolve*）
- ResolveCommand：支持绝对/相对路径与 PATH 查找，Windows 下 .exe/.cmd 扩展名处理
- PrepareServerConfig：远程直接返回；本地解析命令、必要时用 shell/npx 包装
- 平台差异
  - Unix：检测 npx 场景，自动以用户 shell 登录脚本执行，注入 NVM/Node 路径
  - Windows：如检测到 npx，使用 cmd.exe /c 包装
- enrichSpawnEnv：Unix 下优先插入常见 Node/NPM 路径，去重后替换 PATH

章节来源
- [internal/mcp/resolve.go:12-92](file://internal/mcp/resolve.go#L12-L92)
- [internal/mcp/resolve_unix.go:12-44](file://internal/mcp/resolve_unix.go#L12-L44)
- [internal/mcp/resolve_unix.go:119-188](file://internal/mcp/resolve_unix.go#L119-L188)
- [internal/mcp/resolve_windows.go:10-32](file://internal/mcp/resolve_windows.go#L10-L32)

### 组件：前端模型（mcp-config.ts）
- 提供 MCPServerDraft/MCPServerEntryRaw 等类型
- draftFromEntry/serializeMCPDrafts：前后端一致的数据转换
- validateDraft/validateAllDrafts：ID 规则、必填校验、URL 合法性、重复 ID 检查
- transportLabel/endpointSummary：UI 显示辅助

章节来源
- [web/src/lib/mcp-config.ts:1-207](file://web/src/lib/mcp-config.ts#L1-207)

## 依赖关系分析
- 模块耦合
  - server/mcp_routes 依赖 server/mcp_manager
  - mcp_manager 依赖 mcp.Hub、mcp.FileConfig、paths
  - mcp.Hub 依赖 mcp.Client
  - mcp.Client 依赖底层 mcp-go 库（stdio/SSE/HTTP）
- 潜在循环
  - 无直接循环依赖；Hub 与 Client 单向依赖
- 外部依赖
  - github.com/mark3labs/mcp-go（协议与传输）
  - 系统命令（npx、shell、cmd.exe）

```mermaid
graph LR
routes["server/routes.go"] --> mcp_routes["server/mcp_routes.go"]
mcp_routes --> mcp_manager["server/mcp_manager.go"]
mcp_manager --> hub["mcp/hub.go"]
hub --> client["mcp/client.go"]
client --> go_mcp["mcp-go 库"]
mcp_manager --> filecfg["mcp/configfile.go"]
filecfg --> transport["mcp/transport.go"]
filecfg --> resolve["mcp/resolve*.go"]
```

图表来源
- [internal/server/routes.go:39-68](file://internal/server/routes.go#L39-L68)
- [internal/server/mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [internal/server/mcp_manager.go:15-157](file://internal/server/mcp_manager.go#L15-L157)
- [internal/mcp/hub.go:12-154](file://internal/mcp/hub.go#L12-L154)
- [internal/mcp/client.go:26-187](file://internal/mcp/client.go#L26-L187)
- [internal/mcp/configfile.go:11-148](file://internal/mcp/configfile.go#L11-L148)
- [internal/mcp/transport.go:8-55](file://internal/mcp/transport.go#L8-L55)
- [internal/mcp/resolve.go:12-92](file://internal/mcp/resolve.go#L12-L92)

## 性能与超时
- 超时策略
  - 初始化：远程 30s；npx 场景 90s；其他 20s
  - 列出工具：远程 20s；npx 30s；其他 15s
  - 远程启动：30s
- 连接复用
  - mcpManager.ensureHub 在配置不变且已有连接时复用 Hub，避免频繁重建
- 并发与锁
  - Hub 使用 RWMutex 保护工具表与服务器映射
  - Client.CallTool 内部加互斥锁保证单次调用串行（避免同一连接并发）

章节来源
- [internal/mcp/client.go:253-276](file://internal/mcp/client.go#L253-L276)
- [internal/server/mcp_manager.go:136-157](file://internal/server/mcp_manager.go#L136-L157)
- [internal/mcp/hub.go:87-101](file://internal/mcp/hub.go#L87-L101)
- [internal/mcp/client.go:212-236](file://internal/mcp/client.go#L212-L236)

## 错误处理与排障
- 初始化失败
  - 当出现“传输关闭/EOF”等错误时，会附加提示：npx 首次下载慢、Linux nvm 环境、MCP 服务器不应向 stdout 输出非 JSON 日志等
- stdio 日志降噪
  - quietStdioLogger 屏蔽“broken pipe/file already closed”等无害关闭日志，降低干扰
- 探测与诊断
  - probeMCPFile 会为每个服务器返回错误信息，便于定位具体失败原因
  - serverStatusList 汇总每个服务器的连接状态与错误摘要

章节来源
- [internal/mcp/client.go:292-308](file://internal/mcp/client.go#L292-L308)
- [internal/mcp/stdio_logger.go:9-33](file://internal/mcp/stdio_logger.go#L9-L33)
- [internal/server/mcp_manager.go:203-224](file://internal/server/mcp_manager.go#L203-L224)
- [internal/server/mcp_manager.go:226-274](file://internal/server/mcp_manager.go#L226-L274)

## 安全与权限
- 命令执行
  - 本地 stdio 模式会执行外部命令，请确保 command/args/env 来自可信来源
  - 建议仅在受控环境中启用，避免任意命令执行风险
- 远程访问
  - 可通过 Headers 传递鉴权信息（如 Authorization），注意不要泄露敏感凭据
- 输入校验
  - 前端 validateDraft 强制 ID 规范与 URL 合法性；后端 Validate 接口可二次确认
- 最小权限原则
  - 为 MCP 子进程设置最小必要的环境变量与 PATH，避免过度暴露

章节来源
- [web/src/lib/mcp-config.ts:161-193](file://web/src/lib/mcp-config.ts#L161-193)
- [internal/mcp/resolve.go:12-62](file://internal/mcp/resolve.go#L12-L62)
- [internal/mcp/resolve_unix.go:119-188](file://internal/mcp/resolve_unix.go#L119-L188)

## 客户端开发指南
- 协议消息与生命周期
  - Initialize：客户端发送初始化请求，声明协议版本与自身信息
  - ListTools：枚举可用工具及其输入 Schema
  - CallTool：按名称与参数调用工具，返回内容（优先 TextContent）
- 连接方式
  - stdio：适合本地工具，注意命令解析与 npx 包装
  - SSE/HTTP：适合远程服务，支持自定义请求头
- 工具命名
  - 多服务器聚合时使用 serverId__toolName 作为唯一标识
- 调试技巧
  - 使用 /api/mcp/config/validate 快速校验配置连通性
  - 关注 stderr 尾部输出（初始化失败时会附带）
  - 观察 mcpManager.Status 与 servers[].error 字段定位问题

章节来源
- [internal/mcp/client.go:142-187](file://internal/mcp/client.go#L142-L187)
- [internal/mcp/client.go:212-251](file://internal/mcp/client.go#L212-L251)
- [internal/mcp/hub.go:76-85](file://internal/mcp/hub.go#L76-L85)
- [internal/server/mcp_routes.go:108-165](file://internal/server/mcp_routes.go#L108-L165)

## 配置示例
以下为 Cursor/Claude Desktop 兼容的 JSON 结构示意（字段含义见下文表格）：
- 本地 stdio 示例（以 npx 为例）
- 远程 SSE/HTTP 示例（含自定义请求头）

字段说明
- mcpServers：键为服务器 ID，值为 ServerEntry
- ServerEntry 字段
  - type：stdio | sse | http | auto（远程时可省略，auto 表示自动选择）
  - command：本地模式的可执行命令（支持绝对/相对路径或 PATH 查找）
  - args：命令参数数组
  - env：环境变量键值对
  - url：远程模式的完整 URL（http/https）
  - headers：远程模式请求头键值对
  - disabled：是否禁用该服务器

章节来源
- [internal/mcp/configfile.go:22-38](file://internal/mcp/configfile.go#L22-L38)
- [internal/mcp/transport.go:15-55](file://internal/mcp/transport.go#L15-L55)
- [web/src/lib/mcp-config.ts:52-78](file://web/src/lib/mcp-config.ts#L52-L78)

## 结论
本项目对 MCP 的集成提供了完整的配置管理、连接与工具发现、多服务器聚合与 HTTP 管理能力。通过严格的超时与错误包装、平台适配与前端校验，显著降低了集成复杂度与排障成本。建议在受控环境下谨慎启用外部命令执行，并通过 /api/mcp/config/validate 进行持续验证与监控。