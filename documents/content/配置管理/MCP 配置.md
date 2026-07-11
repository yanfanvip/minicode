# MCP 配置

<cite>
**本文引用的文件**
- [internal/mcp/config.go](file://internal/mcp/config.go)
- [internal/mcp/configfile.go](file://internal/mcp/configfile.go)
- [internal/mcp/transport.go](file://internal/mcp/transport.go)
- [internal/mcp/client.go](file://internal/mcp/client.go)
- [internal/mcp/hub.go](file://internal/mcp/hub.go)
- [internal/server/mcp_manager.go](file://internal/server/mcp_manager.go)
- [internal/server/mcp_routes.go](file://internal/server/mcp_routes.go)
- [internal/paths/paths.go](file://internal/paths/paths.go)
- [web/src/lib/mcp-config.ts](file://web/src/lib/mcp-config.ts)
- [web/src/pages/settings/mcp.tsx](file://web/src/pages/settings/mcp.tsx)
- [README.md](file://README.md)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与超时](#性能与超时)
8. [故障排除指南](#故障排除指南)
9. [结论](#结论)
10. [附录：配置字段与示例](#附录配置字段与示例)

## 简介
本文件面向 MiniCode 的 Model Context Protocol（MCP）配置，系统性说明配置文件格式、连接参数、认证方式、服务器启停与工具发现流程，并提供常见场景的配置示例与排错建议。MiniCode 采用与 Cursor/Claude Desktop 兼容的 mcp.json 全局配置文件，支持本地 stdio 子进程与远程 SSE/HTTP 两种传输模式，并可在 Web 设置界面进行可视化编辑与验证。

## 项目结构
与 MCP 配置相关的后端实现主要位于 internal/mcp 与 internal/server 两个包；路径解析由 internal/paths 提供；前端可视化编辑器位于 web 目录。

```mermaid
graph TB
subgraph "后端"
A["internal/mcp/config.go<br/>运行时配置与环境变量"]
B["internal/mcp/configfile.go<br/>mcp.json 读写/合并/校验"]
C["internal/mcp/transport.go<br/>传输类型与条目校验"]
D["internal/mcp/client.go<br/>客户端连接/初始化/工具发现/调用"]
E["internal/mcp/hub.go<br/>多服务器聚合与工具命名空间"]
F["internal/server/mcp_manager.go<br/>配置加载/重连/探测状态"]
G["internal/server/mcp_routes.go<br/>HTTP API: 读取/保存/验证"]
H["internal/paths/paths.go<br/>全局 mcp.json 路径"]
end
subgraph "前端"
I["web/src/lib/mcp-config.ts<br/>草稿模型/序列化/示例"]
J["web/src/pages/settings/mcp.tsx<br/>可视化编辑器页面"]
end
A --> D
B --> F
C --> B
D --> E
F --> G
H --> F
I --> J
J --> G
```

图表来源
- [internal/mcp/config.go:1-43](file://internal/mcp/config.go#L1-L43)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/paths/paths.go:228-236](file://internal/paths/paths.go#L228-L236)
- [web/src/lib/mcp-config.ts:1-102](file://web/src/lib/mcp-config.ts#L1-L102)
- [web/src/pages/settings/mcp.tsx:1-71](file://web/src/pages/settings/mcp.tsx#L1-L71)

章节来源
- [internal/mcp/config.go:1-43](file://internal/mcp/config.go#L1-L43)
- [internal/mcp/configfile.go:1-251](file://internal/mcp/configfile.go#L1-L251)
- [internal/mcp/transport.go:1-55](file://internal/mcp/transport.go#L1-L55)
- [internal/mcp/client.go:1-319](file://internal/mcp/client.go#L1-L319)
- [internal/mcp/hub.go:1-154](file://internal/mcp/hub.go#L1-L154)
- [internal/server/mcp_manager.go:1-275](file://internal/server/mcp_manager.go#L1-L275)
- [internal/server/mcp_routes.go:1-165](file://internal/server/mcp_routes.go#L1-L165)
- [internal/paths/paths.go:228-236](file://internal/paths/paths.go#L228-L236)
- [web/src/lib/mcp-config.ts:1-102](file://web/src/lib/mcp-config.ts#L1-L102)
- [web/src/pages/settings/mcp.tsx:1-71](file://web/src/pages/settings/mcp.tsx#L1-L71)

## 核心组件
- 配置文件模型与持久化
  - FileConfig：顶层对象，包含 mcpServers 映射，键为服务器 ID，值为 ServerEntry。
  - ServerEntry：描述单个服务器的连接信息，包括 type/command/args/env/url/headers/disabled。
  - 支持从文件加载、原子写入、无效条目清理、自动禁用不可用命令等能力。
- 运行时配置与环境变量
  - ServerConfig：运行时使用的连接参数，含 Transport/Command/Args/Env/URL/Headers。
  - ConfigFromEnv：从 MINICODE_MCP_* 环境变量构建默认 stdio 配置，便于快速启用。
- 传输与连接
  - transport.go：定义 stdio/sse/http/auto 四种传输类型，并基于 URL/type 推断实际传输。
  - client.go：负责建立连接、握手初始化、工具发现、工具调用与错误包装。
- 多服务器聚合
  - hub.go：将多个 MCP 服务器的工具统一到一个命名空间，工具名以“服务器ID__工具名”形式暴露。
- 服务器管理与 HTTP API
  - mcp_manager.go：加载全局 mcp.json、合并配置、按需重连 Hub、探测连接状态与工具列表。
  - mcp_routes.go：提供 /mcp/config（GET/POST）、/mcp/config/validate（POST）接口，供前端使用。
- 路径解析
  - paths.go：全局 mcp.json 路径为 <global-root>/mcp.json，默认在 .minicode/.global/mcp.json。

章节来源
- [internal/mcp/configfile.go:11-14](file://internal/mcp/configfile.go#L11-L14)
- [internal/mcp/configfile.go:16-20](file://internal/mcp/configfile.go#L16-L20)
- [internal/mcp/configfile.go:40-61](file://internal/mcp/configfile.go#L40-L61)
- [internal/mcp/configfile.go:78-101](file://internal/mcp/configfile.go#L78-L101)
- [internal/mcp/configfile.go:119-148](file://internal/mcp/configfile.go#L119-L148)
- [internal/mcp/config.go:8-16](file://internal/mcp/config.go#L8-L16)
- [internal/mcp/config.go:23-42](file://internal/mcp/config.go#L23-L42)
- [internal/mcp/transport.go:8-24](file://internal/mcp/transport.go#L8-L24)
- [internal/mcp/transport.go:26-54](file://internal/mcp/transport.go#L26-L54)
- [internal/mcp/client.go:34-41](file://internal/mcp/client.go#L34-L41)
- [internal/mcp/client.go:142-159](file://internal/mcp/client.go#L142-L159)
- [internal/mcp/client.go:161-187](file://internal/mcp/client.go#L161-L187)
- [internal/mcp/hub.go:12-27](file://internal/mcp/hub.go#L12-L27)
- [internal/mcp/hub.go:76-85](file://internal/mcp/hub.go#L76-L85)
- [internal/server/mcp_manager.go:75-83](file://internal/server/mcp_manager.go#L75-L83)
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/server/mcp_routes.go:12-50](file://internal/server/mcp_routes.go#L12-L50)
- [internal/server/mcp_routes.go:52-106](file://internal/server/mcp_routes.go#L52-L106)
- [internal/server/mcp_routes.go:108-164](file://internal/server/mcp_routes.go#L108-L164)
- [internal/paths/paths.go:228-236](file://internal/paths/paths.go#L228-L236)

## 架构总览
下图展示了从 Web 设置到后端管理再到 MCP 服务器连接的完整链路。

```mermaid
sequenceDiagram
participant UI as "前端设置页"
participant API as "HTTP 路由"
participant Mgr as "MCP 管理器"
participant CFG as "mcp.json 读写"
participant Hub as "Hub(多服务器)"
participant Cli as "Client(单服务器)"
participant Srv as "MCP 服务器"
UI->>API : GET /mcp/config
API->>Mgr : ReadRawConfig()
Mgr->>CFG : LoadFile(globalPath)
CFG-->>Mgr : FileConfig
Mgr->>Mgr : SanitizeAutoDisable()
Mgr-->>API : raw, merged, configPath
API->>Mgr : ensureHub()
Mgr->>Hub : ConnectAll(enabled servers)
loop 每个服务器
Hub->>Cli : NewClient(cfg)
Cli->>Srv : Initialize + ListTools
Srv-->>Cli : 工具清单
end
Hub-->>Mgr : 已连接服务器与工具
Mgr-->>API : 状态与工具计数
API-->>UI : JSON 响应
UI->>API : POST /mcp/config (raw)
API->>Mgr : SaveRawConfig(raw)
Mgr->>CFG : SaveFile(path, cfg)
Mgr->>Mgr : Reload() -> ensureHub()
API-->>UI : 新状态与探测结果
```

图表来源
- [internal/server/mcp_routes.go:12-50](file://internal/server/mcp_routes.go#L12-L50)
- [internal/server/mcp_routes.go:52-106](file://internal/server/mcp_routes.go#L52-L106)
- [internal/server/mcp_manager.go:75-83](file://internal/server/mcp_manager.go#L75-L83)
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/mcp/configfile.go:40-61](file://internal/mcp/configfile.go#L40-L61)
- [internal/mcp/configfile.go:78-101](file://internal/mcp/configfile.go#L78-L101)
- [internal/mcp/hub.go:29-74](file://internal/mcp/hub.go#L29-L74)
- [internal/mcp/client.go:34-41](file://internal/mcp/client.go#L34-L41)
- [internal/mcp/client.go:142-159](file://internal/mcp/client.go#L142-L159)
- [internal/mcp/client.go:161-187](file://internal/mcp/client.go#L161-L187)

## 详细组件分析

### 配置文件结构与字段含义
- 顶层结构
  - mcpServers：键为服务器唯一 ID，值为 ServerEntry。
- ServerEntry 字段
  - type：可选，stdio | sse | http（或 streamable-http/streamable_http），用于远程传输类型提示。
  - command：本地 stdio 模式下的可执行命令。
  - args：命令参数数组。
  - env：键值对形式的额外环境变量。
  - url：远程模式的服务器地址。
  - headers：远程请求头（如鉴权）。
  - disabled：是否禁用该服务器。
- 传输推断规则
  - 若存在 URL，则根据 type 决定 sse/http，否则 auto；无 URL 则为 stdio。
- 有效性校验
  - stdio：command 非空。
  - 远程：url 必须为合法绝对地址（含 scheme 与 host）。

章节来源
- [internal/mcp/configfile.go:11-14](file://internal/mcp/configfile.go#L11-L14)
- [internal/mcp/transport.go:16-24](file://internal/mcp/transport.go#L16-L24)
- [internal/mcp/transport.go:26-54](file://internal/mcp/transport.go#L26-L54)
- [internal/mcp/configfile.go:119-148](file://internal/mcp/configfile.go#L119-L148)

### 连接参数与认证方式
- 本地 stdio
  - 通过 command 与 args 启动子进程，env 作为附加环境变量注入。
  - 支持 npx 场景，自动延长初始化与工具列举超时。
- 远程 SSE/HTTP
  - 通过 url 指定端点，headers 携带认证信息（例如 Authorization）。
  - 支持按传输类型选择连接模式，并在失败时回退尝试。
- 环境变量覆盖（仅 stdio）
  - MINICODE_MCP_COMMAND/MINICODE_MCP_ARGS/MINICODE_MCP_ENV 可从环境构建默认 stdio 配置。

章节来源
- [internal/mcp/config.go:8-16](file://internal/mcp/config.go#L8-L16)
- [internal/mcp/config.go:23-42](file://internal/mcp/config.go#L23-L42)
- [internal/mcp/client.go:43-70](file://internal/mcp/client.go#L43-L70)
- [internal/mcp/client.go:72-87](file://internal/mcp/client.go#L72-L87)
- [internal/mcp/client.go:100-140](file://internal/mcp/client.go#L100-L140)
- [internal/mcp/client.go:253-290](file://internal/mcp/client.go#L253-L290)

### 如何添加、编辑、删除 MCP 服务器配置
- 通过 Web 设置
  - 打开“设置 → MCP”，使用可视化编辑器添加本地或远程服务器，保存后自动重连并探测工具。
- 直接编辑 JSON 文件
  - 全局配置文件路径：<global-root>/mcp.json（默认 .minicode/.global/mcp.json）。
  - 新增/修改/删除 mcpServers 中的条目即可；保存后重启服务或通过 API 触发重载。
- 通过 API
  - GET /mcp/config：读取当前 raw 与合并后的配置、连接状态与工具数量。
  - POST /mcp/config：提交新的 raw JSON，服务端保存并重试连接。
  - POST /mcp/config/validate：仅验证配置并探测连接，不持久化。

章节来源
- [internal/paths/paths.go:228-236](file://internal/paths/paths.go#L228-L236)
- [web/src/pages/settings/mcp.tsx:1-71](file://web/src/pages/settings/mcp.tsx#L1-L71)
- [internal/server/mcp_routes.go:12-50](file://internal/server/mcp_routes.go#L12-L50)
- [internal/server/mcp_routes.go:52-106](file://internal/server/mcp_routes.go#L52-L106)
- [internal/server/mcp_routes.go:108-164](file://internal/server/mcp_routes.go#L108-L164)

### 常见 MCP 服务器配置示例
- 本地文件系统访问（npx 启动）
  - 使用 command=npx，args 包含包名与参数；可通过 disabled 先禁用再启用。
- 外部 API 调用（远程 SSE/HTTP）
  - 填写 url 与 headers（如 Authorization），type 可省略以 auto 模式尝试。
- 搜索引擎集成（示例见 README）
  - 使用社区提供的 MCP 包，按平台差异调整 command（Windows 可用 cmd /c 包装）。

章节来源
- [internal/mcp/configfile.go:22-38](file://internal/mcp/configfile.go#L22-L38)
- [README.md:264-306](file://README.md#L264-L306)
- [web/src/lib/mcp-config.ts:52-78](file://web/src/lib/mcp-config.ts#L52-L78)

### 连接验证、错误处理与诊断
- 连接流程
  - 初始化握手：发送协议版本与客户端标识。
  - 工具发现：列出所有可用工具，生成带前缀的全局工具名。
- 错误包装与提示
  - 当握手阶段出现 EOF/transport closed 等错误时，会附加中文提示，帮助定位 npx 下载慢、日志输出位置等问题。
- 自动禁用
  - 对于 stdio 模式且无法解析命令的条目，SanitizeAutoDisable 会自动标记为 disabled，避免启动失败。
- 探测与状态
  - 未连接时会尝试探测各服务器，返回连接数、工具名与错误详情。

```mermaid
flowchart TD
Start(["开始"]) --> LoadCfg["加载 mcp.json 并清理无效条目"]
LoadCfg --> Enabled["筛选 enabled 且 Valid 的服务器"]
Enabled --> ForEach{"遍历每个服务器"}
ForEach --> |stdio| Spawn["启动子进程并初始化"]
ForEach --> |remote| Dial["建立 SSE/HTTP 连接并初始化"]
Spawn --> InitOK{"初始化成功?"}
Dial --> InitOK
InitOK --> |否| WrapErr["包装错误并记录 stderr 尾部"]
InitOK --> |是| ListTools["ListTools 获取工具清单"]
ListTools --> Register["注册工具到 Hub 命名空间"]
Register --> Next{"下一个服务器?"}
Next --> |是| ForEach
Next --> |否| Done(["完成"])
WrapErr --> Next
```

图表来源
- [internal/mcp/configfile.go:40-61](file://internal/mcp/configfile.go#L40-L61)
- [internal/mcp/configfile.go:119-148](file://internal/mcp/configfile.go#L119-L148)
- [internal/mcp/client.go:142-159](file://internal/mcp/client.go#L142-L159)
- [internal/mcp/client.go:161-187](file://internal/mcp/client.go#L161-L187)
- [internal/mcp/client.go:292-308](file://internal/mcp/client.go#L292-L308)
- [internal/mcp/hub.go:29-74](file://internal/mcp/hub.go#L29-L74)

章节来源
- [internal/mcp/client.go:292-308](file://internal/mcp/client.go#L292-L308)
- [internal/mcp/configfile.go:198-219](file://internal/mcp/configfile.go#L198-L219)
- [internal/server/mcp_manager.go:203-224](file://internal/server/mcp_manager.go#L203-L224)

## 依赖关系分析
- 模块耦合
  - server/mcp_manager 依赖 mcp 包的配置与连接能力，并通过 paths 解析全局 mcp.json 路径。
  - mcp/client 依赖 mcp-go 客户端库，封装初始化与工具调用。
  - mcp/hub 聚合多个 client，维护工具命名空间。
- 外部依赖
  - mcp-go 客户端与传输层。
  - 操作系统命令解析与子进程管理（stdio）。
- 潜在循环依赖
  - 当前结构清晰分层，未见循环依赖迹象。

```mermaid
graph LR
Paths["paths.GlobalMCPConfigPath"] --> Manager["server.mcpManager"]
Manager --> FileCfg["mcp.FileConfig"]
Manager --> Hub["mcp.Hub"]
Hub --> Client["mcp.Client"]
Client --> GoClient["mcp-go 客户端"]
```

图表来源
- [internal/paths/paths.go:228-236](file://internal/paths/paths.go#L228-L236)
- [internal/server/mcp_manager.go:75-83](file://internal/server/mcp_manager.go#L75-L83)
- [internal/mcp/hub.go:29-74](file://internal/mcp/hub.go#L29-L74)
- [internal/mcp/client.go:34-41](file://internal/mcp/client.go#L34-L41)

章节来源
- [internal/server/mcp_manager.go:120-157](file://internal/server/mcp_manager.go#L120-L157)
- [internal/mcp/hub.go:12-27](file://internal/mcp/hub.go#L12-L27)
- [internal/mcp/client.go:14-17](file://internal/mcp/client.go#L14-L17)

## 性能与超时
- 初始化与工具列举超时
  - 远程传输：初始化约 30s，工具列举约 20s。
  - stdio 且使用 npx：初始化最长可达 90s，工具列举约 30s。
  - 其他 stdio：初始化约 20s，工具列举约 15s。
- 连接重试策略
  - 远程模式下，auto 会依次尝试 http 与 sse，任一成功即返回。
- 资源释放
  - Hub.Close 会关闭所有已连接客户端，避免僵尸进程与句柄泄漏。

章节来源
- [internal/mcp/client.go:253-290](file://internal/mcp/client.go#L253-L290)
- [internal/mcp/client.go:89-98](file://internal/mcp/client.go#L89-L98)
- [internal/mcp/hub.go:138-153](file://internal/mcp/hub.go#L138-L153)

## 故障排除指南
- 常见问题与定位
  - 子进程在握手完成前退出：检查命令是否存在、PATH 是否正确；Windows 下可使用 cmd /c 包装 npx。
  - 远程连接失败：确认 URL 有效、headers 正确、网络可达；必要时显式指定 type=sse 或 type=http。
  - 工具为空：确认服务器实现了 ListTools 且未向 stdout 输出非 JSON 日志（应输出到 stderr）。
  - 首次 npx 下载慢：等待超时上限内重试，或先在终端手动运行相同命令预热。
- 诊断步骤
  - 使用 /mcp/config/validate 接口进行纯验证与探测，查看返回的 connected/toolCount/tools/error。
  - 观察后端日志中“mcp initialize”“mcp remote connect failed”等调试信息。
  - 检查全局 mcp.json 是否被自动禁用了某些条目（SanitizeAutoDisable）。

章节来源
- [internal/mcp/client.go:292-308](file://internal/mcp/client.go#L292-L308)
- [internal/mcp/client.go:72-87](file://internal/mcp/client.go#L72-L87)
- [internal/server/mcp_routes.go:108-164](file://internal/server/mcp_routes.go#L108-L164)
- [internal/mcp/configfile.go:198-219](file://internal/mcp/configfile.go#L198-L219)

## 结论
MiniCode 的 MCP 配置体系以 Cursor 兼容的 mcp.json 为核心，结合可视化编辑器与 REST API，提供了灵活的本地与远程接入能力。通过严格的传输推断、健壮的错误包装与自动禁用机制，用户可快速扩展 Agent 的工具集，并在出现问题时获得清晰的诊断线索。

## 附录：配置字段与示例

### 全局配置文件位置
- 路径：<global-root>/mcp.json（默认 .minicode/.global/mcp.json）

章节来源
- [internal/paths/paths.go:228-236](file://internal/paths/paths.go#L228-L236)

### 字段说明
- mcpServers：键为服务器 ID，值为 ServerEntry。
- ServerEntry
  - type：stdio | sse | http（或 streamable-http/streamable_http）
  - command：本地命令
  - args：命令参数数组
  - env：环境变量键值对
  - url：远程地址
  - headers：请求头键值对
  - disabled：是否禁用

章节来源
- [internal/mcp/configfile.go:11-14](file://internal/mcp/configfile.go#L11-L14)
- [internal/mcp/transport.go:16-24](file://internal/mcp/transport.go#L16-L24)

### 常用示例
- 本地文件系统访问（npx）
  - 参考默认模板中的 filesystem 示例。
- 远程 API（SSE/HTTP）
  - 填写 url 与 headers，type 可省略。
- 搜索引擎集成
  - 参考 README 中的 bing-search 示例。

章节来源
- [internal/mcp/configfile.go:22-38](file://internal/mcp/configfile.go#L22-L38)
- [README.md:264-306](file://README.md#L264-L306)
- [web/src/lib/mcp-config.ts:52-78](file://web/src/lib/mcp-config.ts#L52-L78)