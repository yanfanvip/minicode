# API 参考文档

<cite>
**本文引用的文件**   
- [main.go](file://main.go)
- [routes.go](file://internal/server/routes.go)
- [server.go](file://internal/server/server.go)
- [event_routes.go](file://internal/server/event_routes.go)
- [terminal_routes.go](file://internal/server/terminal_routes.go)
- [session_routes.go](file://internal/server/session_routes.go)
- [plan_routes.go](file://internal/server/plan_routes.go)
- [note_routes.go](file://internal/server/note_routes.go)
- [callgraph_routes.go](file://internal/server/callgraph_routes.go)
- [docindex_routes.go](file://internal/server/docindex_routes.go)
- [mcp_routes.go](file://internal/server/mcp_routes.go)
- [mcp_manager.go](file://internal/server/mcp_manager.go)
- [security_headers.go](file://internal/server/security_headers.go)
- [sse.ts](file://web/src/api/sse.ts)
- [terminal-ws.ts](file://web/src/lib/terminal-ws.ts)
- [client.ts](file://web/src/api/client.ts)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与速率限制](#性能与速率限制)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：客户端集成与 SDK 示例](#附录客户端集成与-sdk-示例)

## 简介
本文件为 MiniCode 的完整 API 参考，覆盖 RESTful 接口、WebSocket 终端、SSE 实时事件以及 MCP（Model Context Protocol）配置与管理接口。文档包含请求/响应格式说明、错误码与状态码含义、版本与兼容性策略、速率限制建议，并提供前端 SSE/WS 集成要点与 SDK 使用指引。

## 项目结构
MiniCode 采用 Go 后端 + 嵌入式 Web UI 的架构。HTTP 路由集中在 server 包中，通过 chi 路由器挂载 /api 前缀；SSE 与 WebSocket 用于实时通信；MCP 管理通过独立管理器与路由暴露。

```mermaid
graph TB
A["入口 main.go"] --> B["Server.Start() 初始化<br/>加载提供商/工具/MCP/工作区"]
B --> C["chi 路由器 routesHandler()<br/>注册 /api/* 路由"]
C --> D["REST 路由组<br/>/api/session, /api/plans, /api/notes, /api/files, /api/docindex, /api/callgraph, /api/providers, /api/config, /api/mcp"]
C --> E["SSE: GET /api/event"]
C --> F["WebSocket: GET /api/terminal/ws"]
E --> G["bus.Bus 广播事件<br/>server.connected/config/heartbeat 等"]
F --> H["Terminal Manager 创建 PTY 会话<br/>双向二进制/文本流"]
```

图表来源
- [routes.go:28-190](file://internal/server/routes.go#L28-L190)
- [server.go:113-352](file://internal/server/server.go#L113-L352)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)

章节来源
- [main.go:1-13](file://main.go#L1-L13)
- [routes.go:28-190](file://internal/server/routes.go#L28-L190)
- [server.go:113-352](file://internal/server/server.go#L113-L352)

## 核心组件
- HTTP 服务器与中间件：统一添加 RequestID、RealIP、日志、恢复、CORS、Gzip、安全头。
- 工作区解析：支持通过请求头 X-MiniCode-Directory 或 Workspace，或查询参数 workspace/directory 指定目录。
- 全局配置数据库：存储提供商、模型偏好、记忆/搜索/MCP 等设置。
- Agent 循环运行器：根据 session/plan/note 类型驱动 LLM 调用与工具执行。
- 事件总线：SSE 推送 server.* 与业务事件（message.updated、plan.*、note.* 等）。
- MCP 管理器：读取/保存 mcp.json，连接 Hub，探测工具并返回状态。

章节来源
- [routes.go:28-190](file://internal/server/routes.go#L28-L190)
- [server.go:597-649](file://internal/server/server.go#L597-L649)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [mcp_manager.go:15-157](file://internal/server/mcp_manager.go#L15-L157)

## 架构总览
下图展示从浏览器到后端的典型交互路径：REST 发起任务，SSE 接收实时事件，WebSocket 提供交互式终端。

```mermaid
sequenceDiagram
participant U as "浏览器"
participant R as "路由层 /api"
participant S as "Session/Plan/Note 处理器"
participant B as "事件总线 bus"
participant T as "终端 WS 处理器"
U->>R : POST /api/session/{id}/prompt
R->>S : 创建消息并启动 Agent 循环
S-->>B : 发布 message.updated
U->>R : GET /api/event (SSE)
R-->>U : data : {type : "server.connected"}
R-->>U : data : {type : "server.config", properties : ...}
B-->>R : 推送 message.updated / plan.* / note.*
R-->>U : data : {type : "message.updated", ...}
U->>R : GET /api/terminal/ws?directory=...
R->>T : 升级 WebSocket
T-->>U : 二进制输出/JSON 控制消息
```

图表来源
- [routes.go:39-184](file://internal/server/routes.go#L39-L184)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)
- [session_routes.go:345-451](file://internal/server/session_routes.go#L345-L451)

## 详细组件分析

### 通用约定
- 基础路径：/api
- 内容编码：所有 JSON 响应体以 Base64 编码并通过响应头 X-Content-Encoded: base64 标识，客户端需解码后再解析 JSON。
- 工作区选择：优先使用请求头 X-MiniCode-Directory 或 Workspace，其次使用查询参数 workspace 或 directory，最后回退到服务默认目录。
- CORS：允许 Origin *，方法 GET/POST/PATCH/DELETE/OPTIONS，允许头 Content-Type、x-minicode-directory、workspace。
- 安全头：X-Content-Type-Options、X-Frame-Options、X-XSS-Protection、Referrer-Policy、Permissions-Policy。
- 认证：当前未实现鉴权中间件，生产部署建议置于反向代理之后进行访问控制。

章节来源
- [session_routes.go:676-700](file://internal/server/session_routes.go#L676-L700)
- [routes.go:192-203](file://internal/server/routes.go#L192-L203)
- [security_headers.go:8-27](file://internal/server/security_headers.go#L8-L27)
- [server.go:597-649](file://internal/server/server.go#L597-L649)

### SSE 实时事件
- 端点：GET /api/event
- 协议：text/event-stream，自动重试 retry: 200
- 初始事件：
  - type: "server.connected"
  - type: "server.config"，properties 包含 memoryEnabled、memoryProvider 等
- 心跳：每 5 秒发送 type: "server.heartbeat"
- 业务事件：由 bus 广播，如 message.updated、plan.locked、note.created 等

```mermaid
flowchart TD
Start(["建立 SSE 连接"]) --> SendRetry["写入 retry: 200"]
SendRetry --> Connected["发送 server.connected"]
Connected --> Config["发送 server.config"]
Config --> Loop{"等待事件/心跳"}
Loop --> |事件| Emit["序列化并推送 data: {...}"]
Loop --> |心跳| Heartbeat["推送 server.heartbeat"]
Emit --> Loop
Heartbeat --> Loop
```

图表来源
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)

章节来源
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)

### WebSocket 终端
- 端点：GET /api/terminal/ws?directory=...
- 协议：WebSocket（基于 coder/websocket），二进制数据通道
- 控制消息（JSON）：
  - type: "resize"，字段 cols, rows
- 服务端消息：
  - 二进制：PTY 输出字节流
  - JSON：type: "exit"(code), type: "error"(message)

```mermaid
sequenceDiagram
participant C as "客户端"
participant W as "/api/terminal/ws"
participant M as "Terminal Manager"
C->>W : 建立 WS 连接
W->>M : Create(dir, cols, rows)
M-->>W : Output channel
W-->>C : 二进制输出
C->>W : {"type" : "resize","cols" : N,"rows" : M}
C->>W : 二进制输入(用户键入)
W-->>C : {"type" : "exit","code" : 0} 或 {"type" : "error","message" : "..."}
```

图表来源
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)
- [terminal-ws.ts:1-89](file://web/src/lib/terminal-ws.ts#L1-L89)

章节来源
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)
- [terminal-ws.ts:1-89](file://web/src/lib/terminal-ws.ts#L1-L89)

### 会话（Session）API
- 列表：GET /api/session/
- 创建：POST /api/session/，body: {directory?, model?, sessionType?}
- 详情：GET /api/session/{sessionID}/
- 更新：PATCH /api/session/{sessionID}/，body: {title?, model?, permission?, sessionType?}
- 删除：DELETE /api/session/{sessionID}/
- 中止：POST /api/session/{sessionID}/abort
- 提问：POST /api/session/{sessionID}/prompt，body: {content, agent?, model?, viewportWidth?, viewportHeight?, reasoningMode?}
- 重试：POST /api/session/{sessionID}/retry，body: {messageId, agent?, model?, viewportWidth?, viewportHeight?, reasoningMode?}
- 消息分页：GET /api/session/{sessionID}/message?before=&after=&limit=50
- 单条消息：GET /api/session/{sessionID}/message/{messageID}
- 用户提示：GET /api/session/{sessionID}/message/user-prompts
- 权限回复：POST /api/session/{sessionID}/permission/{permissionID}
- 缓存统计：GET /api/session/{sessionID}/cache-stats
- 缓存摘要：GET /api/session/{sessionID}/cache-summary

注意：
- 响应体均为 Base64 编码，需在客户端解码。
- 创建/更新/删除会触发对应 bus 事件，可通过 SSE 订阅。

章节来源
- [routes.go:77-96](file://internal/server/routes.go#L77-L96)
- [session_routes.go:18-451](file://internal/server/session_routes.go#L18-L451)

### 计划（Plan）API
- 列表：GET /api/plans/
- 创建：POST /api/plans/，body: {directory?, title?, model?}
- 详情：GET /api/plans/{planID}/
- 更新：PATCH /api/plans/{planID}/，body: {title?, model?}
- 删除：DELETE /api/plans/{planID}/
- 锁定：POST /api/plans/{planID}/lock
- 重试分解：POST /api/plans/{planID}/breakdown/retry
- 重试集成合并：POST /api/plans/{planID}/integration/retry
- 中止：POST /api/plans/{planID}/abort
- 对话：POST /api/plans/{planID}/prompt
- 重试：POST /api/plans/{planID}/retry
- 消息：GET /api/plans/{planID}/message, GET /api/plans/{planID}/message/{messageID}
- 文档：GET /api/plans/{planID}/document
- 导出：GET /api/plans/{planID}/export
- 任务：GET /api/plans/{planID}/tasks, POST /api/plans/{planID}/tasks

章节来源
- [routes.go:98-118](file://internal/server/routes.go#L98-L118)
- [plan_routes.go:25-800](file://internal/server/plan_routes.go#L25-L800)

### 任务（Task）API
- 获取：GET /api/tasks/{taskID}/
- 更新：PATCH /api/tasks/{taskID}/
- 开始：POST /api/tasks/{taskID}/start
- 完成：POST /api/tasks/{taskID}/complete
- 链式合并：POST /api/tasks/{taskID}/merge
- 失败：POST /api/tasks/{taskID}/fail
- 重试：POST /api/tasks/{taskID}/retry
- 重跑：POST /api/tasks/{taskID}/rerun

章节来源
- [routes.go:120-131](file://internal/server/routes.go#L120-L131)

### 笔记（Note）API
- 列表：GET /api/notes/
- 创建：POST /api/notes/，body: {query, directory?, model?, sessionId?, source?, viewportWidth?, viewportHeight?}
- 更新：PATCH /api/notes/{noteID}/，body: {title, content}
- 删除：DELETE /api/notes/{noteID}/
- 版本：GET /api/notes/{noteID}/versions
- 导出：GET /api/notes/{noteID}/export
- 文本转换：POST /api/notes/transform，body: {text, instruction, model?}

章节来源
- [routes.go:133-144](file://internal/server/routes.go#L133-L144)
- [note_routes.go:19-539](file://internal/server/note_routes.go#L19-L539)

### 文件浏览（只读）
- 条目：GET /api/files/entries
- 统计：GET /api/files/stat
- 内容：GET /api/files/content
- 搜索：GET /api/files/search

章节来源
- [routes.go:164-170](file://internal/server/routes.go#L164-L170)

### 文档索引（DocIndex）
- 构建状态：GET /api/docindex/build
- 构建：POST /api/docindex/build，body: {directory?, rebuild?, model?}
- 已索引文档：GET /api/docindex/docs
- 文档详情：GET /api/docindex/doc?path=...
- 语义搜索：POST /api/docindex/search，body: {query, subdir?, topK?}
- 排除规则：GET /api/docindex/excludes, POST /api/docindex/excludes, DELETE /api/docindex/excludes/{id}

章节来源
- [routes.go:172-182](file://internal/server/routes.go#L172-L182)
- [docindex_routes.go:17-301](file://internal/server/docindex_routes.go#L17-L301)

### 调用图（CallGraph）
- 模型偏好：GET/POST /api/callgraph/model
- 构建状态：GET /api/callgraph/build
- 构建：POST /api/callgraph/build，body: {directory?, rebuild?}
- 统计：GET /api/callgraph/stats
- 节点：GET /api/callgraph/nodes?package=&kind=
- 边：GET /api/callgraph/edges
- 节点详情：GET /api/callgraph/nodes/{nodeID}
- 搜索：GET /api/callgraph/search?q=...

章节来源
- [routes.go:148-159](file://internal/server/routes.go#L148-L159)
- [callgraph_routes.go:14-325](file://internal/server/callgraph_routes.go#L14-L325)

### 提供商与定价
- 提供商配置：GET/POST /api/providers/config，POST/DELETE /api/providers/config/*
- 模型列表：GET /api/models，刷新：POST /api/models/refresh
- 模型偏好：POST /api/models/preference，DELETE /api/models/preference/{id}
- 能力清理：POST /api/models/capability/clear
- 定价：GET /api/pricing?provider=openrouter

章节来源
- [routes.go:44-75](file://internal/server/routes.go#L44-L75)

### 配置与主题
- 配置：GET /api/config
- 模式：GET /api/mode
- 主题：GET/POST /api/theme，DELETE /api/theme/{directory}
- 记忆配置：GET/POST /api/memory/config
- 调用图 Agent 配置：GET/POST /api/callgraph/agent-config
- 搜索配置：GET/POST /api/search/config

章节来源
- [routes.go:46-64](file://internal/server/routes.go#L46-L64)

### MCP 配置与管理
- 读取配置：GET /api/mcp/config
- 保存配置：POST /api/mcp/config，body: {raw}
- 校验配置：POST /api/mcp/config/validate，body: {raw}

说明：
- 配置文件为 Cursor 兼容的 mcp.json，支持 stdio 与远程（SSE/HTTP）传输。
- 保存后会尝试重新加载并探测连接状态，返回 servers 列表及连接信息。

章节来源
- [routes.go:66-68](file://internal/server/routes.go#L66-L68)
- [mcp_routes.go:12-165](file://internal/server/mcp_routes.go#L12-L165)
- [mcp_manager.go:75-157](file://internal/server/mcp_manager.go#L75-L157)

## 依赖关系分析
- 路由层依赖 Server 实例与工作区池、Agent 循环运行器、MCP 管理器、终端管理器。
- SSE 依赖事件总线，将内部事件转发至客户端。
- WebSocket 终端依赖 Terminal Manager 创建 PTY 会话。
- MCP 管理依赖 mcp.Hub 与文件配置读写。

```mermaid
classDiagram
class Server {
+Start() error
+routes() http.Handler
-loopRunner *LoopRunner
-mcpManager *mcpManager
-terminalMgr *terminal.Manager
}
class Routes {
+/api/* 路由注册
}
class EventRoutes {
+handleEvent()
}
class TerminalRoutes {
+handleTerminalWS()
}
class MCPManager {
+ReadRawConfig()
+SaveRawConfig()
+Reload()
+Status()
}
Server --> Routes : "挂载"
Server --> EventRoutes : "SSE"
Server --> TerminalRoutes : "WS"
Server --> MCPManager : "MCP 管理"
```

图表来源
- [server.go:113-352](file://internal/server/server.go#L113-L352)
- [routes.go:28-190](file://internal/server/routes.go#L28-L190)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)
- [mcp_manager.go:15-157](file://internal/server/mcp_manager.go#L15-L157)

章节来源
- [server.go:113-352](file://internal/server/server.go#L113-L352)
- [routes.go:28-190](file://internal/server/routes.go#L28-L190)

## 性能与速率限制
- 压缩：启用 gzip 中间件以减少带宽。
- 缓冲：SSE 禁用代理缓冲（X-Accel-Buffering: no），确保低延迟。
- 心跳：SSE 每 5 秒心跳，避免长连接空闲超时。
- 速率限制：当前未内置限流中间件。建议在反向代理层（如 Nginx/Envoy）对 /api 路径实施 IP/会话级限流，并对长连接（SSE/WS）设置并发上限与超时保护。

章节来源
- [routes.go:35-37](file://internal/server/routes.go#L35-L37)
- [event_routes.go:18-27](file://internal/server/event_routes.go#L18-L27)

## 故障排查指南
- 常见状态码
  - 200 OK：成功
  - 201 Created：资源创建成功
  - 202 Accepted：异步任务已接受（如构建）
  - 204 No Content：成功但无响应体（如删除/中止）
  - 400 Bad Request：请求体无效或缺少必填参数
  - 404 Not Found：资源不存在
  - 409 Conflict：资源冲突（如重复构建）
  - 500 Internal Server Error：服务端异常
- 调试建议
  - 检查响应头 X-Content-Encoded: base64，确认客户端是否正确解码。
  - SSE 断连时浏览器会自动重连，关注 server.disconnected 事件。
  - 终端 WS 错误消息通过 JSON type: "error" 返回。
  - 查看服务端日志（RequestID、Recoverer）定位问题。

章节来源
- [session_routes.go:676-700](file://internal/server/session_routes.go#L676-L700)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)

## 结论
MiniCode 提供了完善的 REST/SSE/WS API，覆盖会话、计划、笔记、文件、文档索引、调用图与 MCP 管理等核心能力。通过统一的 Base64 响应编码与安全/CORS 中间件，便于在多种环境中集成。建议在生产环境叠加反向代理的安全与限流策略，并结合 SSE/WS 实现流畅的实时体验。

## 附录：客户端集成与 SDK 示例

### SSE 客户端要点
- 使用 EventSource 连接 /api/event，处理 server.connected、server.config、server.heartbeat 与业务事件。
- 自动重连由浏览器负责，服务端设置 retry: 200。

章节来源
- [sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)
- [event_routes.go:11-27](file://internal/server/event_routes.go#L11-L27)

### WebSocket 终端客户端要点
- 连接 /api/terminal/ws，设置 binaryType=arraybuffer。
- 发送 JSON 控制消息（resize），接收二进制输出与 JSON 事件（exit/error）。

章节来源
- [terminal-ws.ts:1-89](file://web/src/lib/terminal-ws.ts#L1-L89)
- [terminal_routes.go:11-55](file://internal/server/terminal_routes.go#L11-L55)

### REST 客户端要点
- 所有 JSON 响应体为 Base64，需先解码再解析。
- 工作区选择：通过请求头 X-MiniCode-Directory 或 Workspace，或查询参数 workspace/directory。
- 常用封装可参考 web/src/api/client.ts。

章节来源
- [session_routes.go:676-700](file://internal/server/session_routes.go#L676-L700)
- [client.ts](file://web/src/api/client.ts)

### MCP 配置示例（Cursor 兼容）
- 本地 stdio：command/args/env
- 远程 SSE/HTTP：url/headers/type

章节来源
- [README.md:262-306](file://README.md#L262-L306)
- [mcp_manager.go:75-157](file://internal/server/mcp_manager.go#L75-L157)