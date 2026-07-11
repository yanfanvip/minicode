# MCP 服务器开发

<cite>
**本文引用的文件**   
- [internal/mcp/hub.go](file://internal/mcp/hub.go)
- [internal/mcp/client.go](file://internal/mcp/client.go)
- [internal/mcp/transport.go](file://internal/mcp/transport.go)
- [internal/mcp/config.go](file://internal/mcp/config.go)
- [internal/mcp/configfile.go](file://internal/mcp/configfile.go)
- [internal/mcp/resolve.go](file://internal/mcp/resolve.go)
- [internal/mcp/provider.go](file://internal/mcp/provider.go)
- [internal/mcp/stdio_logger.go](file://internal/mcp/stdio_logger.go)
- [internal/mcp/websearch.go](file://internal/mcp/websearch.go)
- [internal/server/mcp_manager.go](file://internal/server/mcp_manager.go)
- [internal/server/mcp_routes.go](file://internal/server/mcp_routes.go)
- [internal/session/mcp_store.go](file://internal/session/mcp_store.go)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与可靠性](#性能与可靠性)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：开发与集成最佳实践](#附录开发与集成最佳实践)

## 简介
本技术文档围绕 MiniCode 中的 MCP（Model Context Protocol）服务器能力，系统性阐述协议交互、消息格式、传输机制，以及 Hub 管理器、客户端连接、工具发现与调用流程。同时给出自定义 MCP 服务器的开发要点（工具定义、参数校验、错误处理）、标准输入输出通信与进程管理、资源隔离策略，以及与 MiniCode 的集成方式（工具注册、权限映射）。文末提供调试、性能优化与安全加固的实践建议。

## 项目结构
MiniCode 将 MCP 相关能力集中在 internal/mcp 包中，并通过 internal/server 层暴露 HTTP 接口进行配置管理与状态探测；会话侧通过 internal/session 提供工作区级别的持久化配置。

```mermaid
graph TB
subgraph "MCP 核心"
A["Hub<br/>统一工具命名空间"]
B["Client<br/>stdio/远程客户端"]
C["Transport<br/>传输类型与条目"]
D["ConfigFile<br/>Cursor 风格配置"]
E["Resolve<br/>命令解析与环境准备"]
F["Provider<br/>工具提供者接口"]
end
subgraph "服务层"
G["mcpManager<br/>生命周期与缓存"]
H["mcpRoutes<br/>HTTP 配置/探测接口"]
end
subgraph "会话层"
I["MCPConfig<br/>工作区持久化配置"]
end
A --> B
B --> C
D --> C
E --> B
F --> A
F --> B
G --> A
H --> G
I --> G
```

图表来源
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/resolve.go:1-109](file://internal/mcp/resolve.go#L1-L109)
- [internal/mcp/provider.go:1-18](file://internal/mcp/provider.go#L1-L18)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/session/mcp_store.go:1-115](file://internal/session/mcp_store.go#L1-L115)

章节来源
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/resolve.go:1-109](file://internal/mcp/resolve.go#L1-L109)
- [internal/mcp/provider.go:1-18](file://internal/mcp/provider.go#L1-L18)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/session/mcp_store.go:1-115](file://internal/session/mcp_store.go#L1-L115)

## 核心组件
- Hub：聚合多个 MCP 服务器，统一工具命名空间，负责路由到具体 Client 并执行工具调用。
- Client：封装对单个 MCP 服务器的连接、初始化、工具发现与调用，支持 stdio 与远程（SSE/Streamable HTTP）。
- Transport：描述传输类型与 ServerEntry 字段，决定连接模式与有效性校验。
- ConfigFile：遵循 Cursor/Claude Desktop 风格的 JSON 配置，支持合并、清理、保存与自动禁用不可用项。
- Resolve：命令解析与环境准备，支持绝对路径、相对路径与 PATH 查找，并对 npx 场景做包装与超时适配。
- Provider：抽象工具提供者接口，供 Agent 循环以统一方式获取工具列表与调用工具。
- mcpManager：服务层管理器，负责加载配置、创建/复用 Hub、探测连接状态、重载配置。
- mcpRoutes：HTTP 接口，提供读取/保存/验证 MCP 配置，以及探测与状态汇总。
- session.MCPConfig：工作区级别持久化配置，转换为运行时 ServerConfig。

章节来源
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/resolve.go:1-109](file://internal/mcp/resolve.go#L1-L109)
- [internal/mcp/provider.go:1-18](file://internal/mcp/provider.go#L1-L18)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/session/mcp_store.go:1-115](file://internal/session/mcp_store.go#L1-L115)

## 架构总览
下图展示了从 HTTP 请求到 MCP 工具调用的端到端流程，包括配置加载、Hub 创建、工具发现与调用。

```mermaid
sequenceDiagram
participant UI as "前端/调用方"
participant API as "HTTP 路由"
participant Mgr as "mcpManager"
participant Hub as "Hub"
participant Cli as "Client"
participant Srv as "MCP 服务器"
UI->>API : "GET /mcp/config"
API->>Mgr : "ReadRawConfig()"
Mgr->>Mgr : "LoadConfig() + SanitizeAutoDisable()"
Mgr->>Hub : "ensureHub() -> ConnectAll()"
Hub->>Cli : "NewClient(PrepareServerConfig)"
Cli->>Srv : "Initialize"
Cli->>Srv : "ListTools"
Srv-->>Cli : "工具清单"
Cli-->>Hub : "工具定义"
Hub-->>API : "状态/工具计数"
API-->>UI : "配置+状态"
UI->>API : "POST /mcp/config (raw)"
API->>Mgr : "SaveRawConfig() + Reload()"
Mgr->>Hub : "Close() + NewHub() + ConnectAll()"
Hub-->>API : "新状态"
API-->>UI : "结果+错误信息(如有)"
```

图表来源
- [internal/server/mcp_routes.go:12-106](file://internal/server/mcp_routes.go#L12-L106)
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/mcp/hub.go:29-74](file://internal/mcp/hub.go#L29-L74)
- [internal/mcp/client.go:34-70](file://internal/mcp/client.go#L34-L70)
- [internal/mcp/client.go:142-187](file://internal/mcp/client.go#L142-L187)

## 详细组件分析

### Hub 管理器
- 职责：维护已连接的 Client 集合，构建“serverId__toolName”的全局工具名空间，提供 Tools() 与 CallTool()。
- 关键行为：
  - ConnectAll：遍历 ResolvedServer，构造 Client，收集工具定义，记录 owner 映射。
  - routeClient：按限定名拆分 serverID 与 toolName，定位目标 Client 并转发调用。
  - Close：关闭所有子连接并清空工具表。
- 并发安全：读写锁保护 servers/tools/toolOwner 三张表。

```mermaid
classDiagram
class Hub {
-servers map[string]*Client
-tools map[string]ToolDef
-toolOwner map[string]string
+ConnectAll(ctx, servers) error
+Tools() map[string]ToolDef
+CallTool(ctx, name, arguments) (string, time.Duration, error)
+ConnectedCount() int
+ServerIDs() []string
+Close() void
}
class Client {
+Tools() map[string]ToolDef
+CallTool(ctx, name, arguments) (string, time.Duration, error)
+Close() error
}
Hub --> Client : "持有并路由"
```

图表来源
- [internal/mcp/hub.go:14-154](file://internal/mcp/hub.go#L14-L154)
- [internal/mcp/client.go:207-236](file://internal/mcp/client.go#L207-L236)

章节来源
- [internal/mcp/hub.go:14-154](file://internal/mcp/hub.go#L14-L154)

### Client 与传输机制
- 传输类型：
  - stdio：本地子进程，通过标准输入输出与 MCP 服务器通信。
  - sse/http：远程 SSE 或 Streamable HTTP 传输。
- 连接流程：
  - connectStdio：注入环境变量，启动子进程，Initialize，ListTools，失败时附加 stderr 尾部信息。
  - connectRemote：根据 transport 选择模式，Start 后 Initialize 与 ListTools。
- 工具发现：ListTools 返回工具元数据，序列化 InputSchema 为 ToolDef。
- 工具调用：CallTool 带超时，提取文本内容，记录耗时日志。
- 超时策略：根据是否远程、是否使用 npx 动态调整初始化与工具列举超时。

```mermaid
flowchart TD
Start(["新建 Client"]) --> Mode{"是否远程?"}
Mode --> |是| Remote["dialRemote(mode)<br/>Start -> Initialize -> ListTools"]
Mode --> |否| Stdio["connectStdio<br/>enrichSpawnEnv -> Initialize -> ListTools"]
Remote --> Done(["就绪"])
Stdio --> Done
Done --> Call["CallTool(name,args)"]
Call --> Extract["提取文本/JSON 结果"]
Extract --> End(["返回"])
```

图表来源
- [internal/mcp/client.go:34-87](file://internal/mcp/client.go#L34-L87)
- [internal/mcp/client.go:142-187](file://internal/mcp/client.go#L142-L187)
- [internal/mcp/client.go:212-251](file://internal/mcp/client.go#L212-L251)
- [internal/mcp/client.go:253-276](file://internal/mcp/client.go#L253-L276)

章节来源
- [internal/mcp/client.go:34-87](file://internal/mcp/client.go#L34-L87)
- [internal/mcp/client.go:142-187](file://internal/mcp/client.go#L142-L187)
- [internal/mcp/client.go:212-251](file://internal/mcp/client.go#L212-L251)
- [internal/mcp/client.go:253-276](file://internal/mcp/client.go#L253-L276)

### 配置与命令解析
- ServerEntry：描述一个 MCP 服务器条目（type/command/args/env/url/headers/disabled）。
- FileConfig：Cursor 风格配置，支持加载、合并、清理无效项、原子保存。
- EnabledServers：过滤 disabled 与无效项，稳定排序后生成 ResolvedServer。
- PrepareServerConfig：
  - 远程：校验 URL 与 headers，设置默认 transport。
  - 本地：normalizeImportedConfig，必要时包装 npx，解析可执行路径，设置默认 stdio。
- ResolveCommand：支持绝对/相对路径与 PATH 查找，Windows 下 .exe/.cmd 兼容。

```mermaid
flowchart TD
Load["LoadFile(path)"] --> Merge["MergeConfigs(global, project)"]
Merge --> Sanitize["SanitizeAutoDisable()"]
Sanitize --> Enabled["EnabledServers()"]
Enabled --> Prep["PrepareServerConfig()"]
Prep --> Ok{"是否远程?"}
Ok --> |是| R["校验URL/Headers/Transport"]
Ok --> |否| W["wrapNpxIfNeeded() + ResolveCommand()"]
R --> Out["ServerConfig"]
W --> Out
```

图表来源
- [internal/mcp/configfile.go:40-117](file://internal/mcp/configfile.go#L40-L117)
- [internal/mcp/configfile.go:119-167](file://internal/mcp/configfile.go#L119-L167)
- [internal/mcp/configfile.go:198-219](file://internal/mcp/configfile.go#L198-L219)
- [internal/mcp/resolve.go:64-92](file://internal/mcp/resolve.go#L64-L92)
- [internal/mcp/resolve.go:14-62](file://internal/mcp/resolve.go#L14-L62)

章节来源
- [internal/mcp/configfile.go:40-117](file://internal/mcp/configfile.go#L40-L117)
- [internal/mcp/configfile.go:119-167](file://internal/mcp/configfile.go#L119-L167)
- [internal/mcp/configfile.go:198-219](file://internal/mcp/configfile.go#L198-L219)
- [internal/mcp/resolve.go:64-92](file://internal/mcp/resolve.go#L64-L92)
- [internal/mcp/resolve.go:14-62](file://internal/mcp/resolve.go#L14-L62)

### 服务层与管理器
- mcpManager：
  - ensureHub：加载配置、比较变更、按需重建 Hub，缓存当前配置快照。
  - Status/Reload/CloseAll：对外暴露状态查询、热重载与关闭。
  - probeMCPFile：对配置中启用的服务器逐一尝试连接与工具发现，收集错误与工具名。
- mcpRoutes：
  - GET /mcp/config：返回原始配置、全局路径、连接状态、工具计数与服务列表。
  - POST /mcp/config：保存 raw 配置，触发 Reload，返回新状态与错误信息。
  - POST /mcp/config/validate：仅验证并探测，不持久化。

```mermaid
sequenceDiagram
participant R as "HTTP 路由"
participant M as "mcpManager"
participant H as "Hub"
participant C as "Client"
R->>M : "ReadRawConfig()"
M->>M : "LoadConfig()+SanitizeAutoDisable()"
R->>M : "Status()/ensureHub()"
M->>H : "ConnectAll(servers)"
H->>C : "NewClient(prepared)"
C->>C : "Initialize/ListTools"
C-->>H : "工具定义"
H-->>R : "状态/工具数"
```

图表来源
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/server/mcp_manager.go:203-224](file://internal/server/mcp_manager.go#L203-L224)
- [internal/server/mcp_routes.go:12-50](file://internal/server/mcp_routes.go#L12-L50)
- [internal/server/mcp_routes.go:52-106](file://internal/server/mcp_routes.go#L52-L106)
- [internal/server/mcp_routes.go:108-165](file://internal/server/mcp_routes.go#L108-L165)

章节来源
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/server/mcp_manager.go:203-224](file://internal/server/mcp_manager.go#L203-L224)
- [internal/server/mcp_routes.go:12-50](file://internal/server/mcp_routes.go#L12-L50)
- [internal/server/mcp_routes.go:52-106](file://internal/server/mcp_routes.go#L52-L106)
- [internal/server/mcp_routes.go:108-165](file://internal/server/mcp_routes.go#L108-L165)

### 会话与工作区配置
- session.MCPConfig：存储每个工作区的 MCP 配置（启用标志、命令、参数、额外环境变量），并提供 ToServerConfig 转换。
- 与持久化：通过数据库表 mcp_config 实现 upsert，便于多工作区差异化配置。

章节来源
- [internal/session/mcp_store.go:12-53](file://internal/session/mcp_store.go#L12-L53)
- [internal/session/mcp_store.go:55-115](file://internal/session/mcp_store.go#L55-L115)

### 工具发现与调用序列
```mermaid
sequenceDiagram
participant Agent as "Agent 循环"
participant Prov as "ToolProvider(Hub/Client)"
participant Hub as "Hub"
participant Cli as "Client"
participant Srv as "MCP 服务器"
Agent->>Prov : "Tools()"
Prov-->>Agent : "工具名+Schema"
Agent->>Prov : "CallTool(qualifiedName, args)"
Prov->>Hub : "routeClient(qualifiedName)"
Hub->>Cli : "CallTool(toolName, args)"
Cli->>Srv : "CallToolRequest"
Srv-->>Cli : "CallToolResult"
Cli-->>Hub : "文本/JSON 结果"
Hub-->>Agent : "结果+耗时"
```

图表来源
- [internal/mcp/hub.go:113-136](file://internal/mcp/hub.go#L113-L136)
- [internal/mcp/client.go:212-236](file://internal/mcp/client.go#L212-L236)

## 依赖关系分析
- 模块耦合：
  - server.mcpManager 依赖 internal/mcp.Hub/FileConfig/ResolvedServer。
  - server.mcpRoutes 依赖 mcpManager 与 mcp.ParseRaw/SanitizeAutoDisable。
  - session.MCPConfig 依赖 mcp.ServerConfig 转换。
- 外部依赖：
  - 基于 github.com/mark3labs/mcp-go 的客户端库完成 MCP 协议握手与工具调用。
- 潜在环依赖：无直接环依赖，Hub 与 Client 单向依赖。

```mermaid
graph LR
Routes["mcp_routes.go"] --> Manager["mcp_manager.go"]
Manager --> Hub["hub.go"]
Manager --> FileCfg["configfile.go"]
Manager --> Resolve["resolve.go"]
Hub --> Client["client.go"]
Client --> Trans["transport.go"]
Session["session/mcp_store.go"] --> Manager
```

图表来源
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/session/mcp_store.go:1-115](file://internal/session/mcp_store.go#L1-L115)

章节来源
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/session/mcp_store.go:1-115](file://internal/session/mcp_store.go#L1-L115)

## 性能与可靠性
- 连接与超时
  - 初始化与工具列举采用差异化超时：远程 30s/20s，npx 环境更长（90s/30s），普通本地 20s/15s。
  - 工具调用默认 30s 超时，避免长时间阻塞。
- 连接复用与热重载
  - mcpManager 缓存 Hub 与配置快照，仅在配置变化时重建，减少重复连接开销。
  - 支持 Reload 主动刷新，便于运维与用户修改配置后即时生效。
- 日志与噪音抑制
  - quietStdioLogger 屏蔽子进程正常关闭导致的管道错误噪音，降低误报。
- 健壮性
  - initialize 失败时附加 stderr 尾部信息，便于快速定位问题。
  - SanitizeAutoDisable 自动禁用无法解析命令的条目，避免启动期失败。

章节来源
- [internal/mcp/client.go:253-276](file://internal/mcp/client.go#L253-L276)
- [internal/mcp/client.go:292-308](file://internal/mcp/client.go#L292-L308)
- [internal/mcp/stdio_logger.go:9-34](file://internal/mcp/stdio_logger.go#L9-L34)
- [internal/mcp/configfile.go:198-219](file://internal/mcp/configfile.go#L198-L219)
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)

## 故障排查指南
- 常见错误与提示
  - 初始化阶段 EOF/transport closed：可能因子进程提前退出、npx 首次下载慢、或向 stdout 输出了非 JSON 日志。
  - 命令未找到：检查 PATH、完整路径、Windows 下 .exe/.cmd 后缀。
  - 远程连接失败：确认 URL、headers、传输类型（SSE/Streamable HTTP）。
- 诊断步骤
  - 使用 /mcp/config/validate 接口进行离线探测，查看各服务器连接与工具发现情况。
  - 观察服务端日志，关注 “mcp stdio”、“mcp remote connect failed”、“mcp initialize” 等关键字。
  - 对于 npx 场景，先在终端手动运行相同命令，确保网络与缓存可用。
- 恢复措施
  - 修正 mcp.json 中的 command/args/env/url/type。
  - 在 Windows 上若使用 cmd 包装，确保已正确包裹且不被重复包装。
  - 重启服务或调用 Reload 重新加载配置。

章节来源
- [internal/mcp/client.go:292-308](file://internal/mcp/client.go#L292-L308)
- [internal/mcp/resolve.go:14-62](file://internal/mcp/resolve.go#L14-L62)
- [internal/server/mcp_routes.go:108-165](file://internal/server/mcp_routes.go#L108-L165)
- [internal/mcp/stdio_logger.go:9-34](file://internal/mcp/stdio_logger.go#L9-L34)

## 结论
MiniCode 的 MCP 子系统以 Hub 为中心，结合灵活的传输与配置体系，实现了多 MCP 服务器的统一接入与工具发现。通过服务层的配置管理与探测能力，用户可以便捷地启用、验证与监控外部工具。配合会话级持久化配置，系统具备良好的可扩展性与工程化落地能力。

## 附录：开发与集成最佳实践

### 如何开发自定义 MCP 服务器
- 协议与消息
  - 遵循 MCP 协议的 Initialize、ListTools、CallTool 等消息格式。
  - 初始化时声明协议版本与客户端信息；工具需返回名称、描述与输入 Schema。
- 工具定义与参数校验
  - 在 ListTools 中返回准确的 InputSchema，以便上层进行参数校验与提示。
  - 在 CallTool 中对参数进行严格校验，返回结构化错误信息。
- 标准输入输出通信
  - 子进程应仅向 stdout 输出 JSON 消息，日志写入 stderr，避免干扰协议流。
- 进程管理与资源隔离
  - 合理设置超时，避免长任务阻塞；必要时在工具内部异步执行并轮询结果。
  - 使用独立环境变量与沙箱限制子进程权限，防止越权访问。

章节来源
- [internal/mcp/client.go:142-187](file://internal/mcp/client.go#L142-L187)
- [internal/mcp/client.go:212-236](file://internal/mcp/client.go#L212-L236)
- [internal/mcp/stdio_logger.go:9-34](file://internal/mcp/stdio_logger.go#L9-L34)

### 与 MiniCode 的集成方式
- 工具注册机制
  - 通过 mcp.json 配置 mcpServers，指定 type/command/args/env/url/headers。
  - 服务启动后由 mcpManager 加载配置、创建 Hub、连接服务器并发现工具。
- 权限映射
  - 工具名采用“serverId__toolName”命名空间，便于在权限策略中按服务器维度控制。
  - 可在上层根据工具名前缀进行白名单/黑名单控制。
- 配置管理
  - 使用 /mcp/config 接口读取与保存配置，支持 Validate 进行离线探测。
  - 支持全局与工作区两级配置，后者覆盖前者同名条目。

章节来源
- [internal/mcp/configfile.go:119-167](file://internal/mcp/configfile.go#L119-L167)
- [internal/mcp/hub.go:76-85](file://internal/mcp/hub.go#L76-L85)
- [internal/server/mcp_routes.go:12-106](file://internal/server/mcp_routes.go#L12-L106)
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)

### 调试工具与日志
- 使用 /mcp/config/validate 进行连通性与工具发现测试。
- 关注服务端日志关键字：“mcp stdio”、“mcp remote connect failed”、“mcp initialize”。
- 对于 npx 场景，先手动运行命令验证网络与缓存。

章节来源
- [internal/server/mcp_routes.go:108-165](file://internal/server/mcp_routes.go#L108-L165)
- [internal/mcp/stdio_logger.go:9-34](file://internal/mcp/stdio_logger.go#L9-L34)

### 性能优化
- 合理设置超时：初始化/工具列举/调用分别采用差异化超时。
- 连接复用：避免频繁重建 Hub，仅在配置变化时重载。
- 批量探测：Validate 接口一次性探测所有服务器，减少多次往返。

章节来源
- [internal/mcp/client.go:253-276](file://internal/mcp/client.go#L253-L276)
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/server/mcp_routes.go:108-165](file://internal/server/mcp_routes.go#L108-L165)

### 安全加固
- 最小权限原则：为子进程设置受限环境变量与文件系统访问范围。
- 输入校验：严格校验工具参数，拒绝非法值与潜在注入。
- 传输安全：远程连接使用 HTTPS，并在 headers 中传递鉴权令牌。
- 审计与限流：对工具调用进行审计与速率限制，防止滥用。

章节来源
- [internal/mcp/configfile.go:150-167](file://internal/mcp/configfile.go#L150-L167)
- [internal/mcp/client.go:100-140](file://internal/mcp/client.go#L100-L140)