# 会话管理 API

<cite>
**本文引用的文件**   
- [routes.go](file://internal/server/routes.go)
- [session_routes.go](file://internal/server/session_routes.go)
- [event_routes.go](file://internal/server/event_routes.go)
- [cache_stats_routes.go](file://internal/server/cache_stats_routes.go)
- [permission_routes.go](file://internal/server/permission_routes.go)
- [session_ensure.go](file://internal/server/session_ensure.go)
- [sse.ts](file://web/src/api/sse.ts)
- [client.ts](file://web/src/api/client.ts)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与缓存监控](#性能与缓存监控)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：端点清单与错误码](#附录端点清单与错误码)

## 简介
本文件为“会话管理”相关 RESTful API 的权威文档，覆盖以下能力：
- 会话生命周期：创建、获取、更新、删除、中止
- 消息交互：发送提示（prompt）、重试、查询消息与用户历史提问
- 权限回复：对工具调用前的权限请求进行一次性/永久允许或拒绝
- 实时事件流（SSE）：监听会话状态变化、心跳、配置推送等
- 缓存监控：会话级与整体缓存命中率、成本、压缩事件统计

所有接口均位于 /api 前缀下。响应体默认以 Base64 编码并通过 X-Content-Encoded: base64 头标识，客户端需自动解码。

## 项目结构
与会话相关的后端路由定义在路由注册文件中，具体处理逻辑分布在会话路由、事件路由、权限路由以及缓存统计路由中。前端通过 SSE 连接 /api/event 接收实时事件，并通过 REST 接口完成 CRUD 与消息交互。

```mermaid
graph TB
Client["浏览器/客户端"] --> Routes["路由注册<br/>/api/*"]
Routes --> SessionRoutes["会话路由<br/>/api/session/*"]
Routes --> EventRoute["SSE 事件流<br/>/api/event"]
Routes --> CacheStats["缓存统计<br/>/api/cache-stats/overall"]
SessionRoutes --> MsgAPI["消息接口<br/>/message, /prompt, /retry"]
SessionRoutes --> PermAPI["权限回复<br/>/permission/{id}"]
SessionRoutes --> CacheSession["会话缓存统计<br/>/cache-stats, /cache-summary"]
```

图表来源
- [routes.go:39-96](file://internal/server/routes.go#L39-L96)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [cache_stats_routes.go:112-369](file://internal/server/cache_stats_routes.go#L112-L369)

章节来源
- [routes.go:39-96](file://internal/server/routes.go#L39-L96)

## 核心组件
- 会话控制器：负责会话的 CRUD、提示发送、重试、中止、消息查询、权限回复、缓存统计聚合。
- 事件总线：基于内存事件总线发布订阅，驱动 SSE 推送。
- 工作区上下文：每个请求携带 workspace 参数，用于隔离不同项目的数据。
- 会话保证器：当会话不存在时按需重建，避免前端 URL 失效导致 404。

章节来源
- [session_routes.go:18-700](file://internal/server/session_routes.go#L18-L700)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [session_ensure.go:20-69](file://internal/server/session_ensure.go#L20-L69)

## 架构总览
下图展示了从客户端到后端的典型调用路径，包括 REST 与 SSE 两条通道。

```mermaid
sequenceDiagram
participant C as "客户端"
participant R as "路由层<br/>/api"
participant S as "会话处理器"
participant B as "事件总线"
participant DB as "存储(会话/消息)"
C->>R : POST /api/session/{id}/prompt
R->>S : handlePrompt()
S->>DB : 写入用户消息与文本片段
S->>B : 发布 message.updated
S-->>C : 204 No Content
Note over S,B : 后台启动 agent 循环，持续产出助手消息
C->>R : GET /api/event
R->>B : SubscribeAll()
B-->>C : server.connected / server.config / heartbeat / ...
```

图表来源
- [session_routes.go:345-451](file://internal/server/session_routes.go#L345-L451)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)

## 详细组件分析

### 会话管理端点
- 列表会话
  - 方法/路径：GET /api/session/
  - 查询参数：无
  - 成功响应：200，返回会话数组
  - 错误码：500（内部错误）
- 创建会话
  - 方法/路径：POST /api/session/
  - 请求体：{ directory?: string; model?: string; sessionType?: string }
    - directory：可选，未提供则使用当前工作区
    - sessionType：可选，默认 build
  - 成功响应：201，返回新建会话对象
  - 错误码：400（请求体无效），500（内部错误）
- 获取会话
  - 方法/路径：GET /api/session/{sessionID}
  - 成功响应：200，返回会话对象
  - 错误码：404（会话不存在），500（内部错误）
- 更新会话
  - 方法/路径：PATCH /api/session/{sessionID}
  - 请求体：{ title?: string; model?: string; permission?: string; sessionType?: string }
  - 成功响应：200，返回更新后的会话对象
  - 错误码：400（请求体无效），404（会话不存在），500（内部错误）
- 删除会话
  - 方法/路径：DELETE /api/session/{sessionID}
  - 行为：中止运行中的 agent 循环；若存在生成中的笔记，会尝试最终化并保存内容
  - 成功响应：204 No Content
  - 错误码：500（内部错误）
- 中止会话
  - 方法/路径：POST /api/session/{sessionID}/abort
  - 行为：取消正在运行的 agent 循环；标记最后一个未完成助手消息为 aborted；取消进行中的工具调用
  - 成功响应：204 No Content
  - 错误码：500（内部错误）

章节来源
- [routes.go:77-96](file://internal/server/routes.go#L77-L96)
- [session_routes.go:18-278](file://internal/server/session_routes.go#L18-L278)

### 消息交互端点
- 发送提示
  - 方法/路径：POST /api/session/{sessionID}/prompt
  - 请求体：{ content: string; agent?: string; model?: string; viewportWidth?: number; viewportHeight?: number; reasoningMode?: string }
  - 行为：
    - 若会话不存在则按选项确保会话存在
    - 首次消息且标题仍为默认时，异步生成简短标题
    - 持久化用户消息与文本片段，并发布 message.updated
    - 启动 agent 循环执行任务
  - 成功响应：204 No Content
  - 错误码：400（请求体无效），500（内部错误）
- 重试提示
  - 方法/路径：POST /api/session/{sessionID}/retry
  - 请求体：{ messageId: string; agent?: string; model?: string; viewportWidth?: number; viewportHeight?: number; reasoningMode?: string }
  - 行为：校验消息属于该会话且为用户消息；删除其后所有消息；根据传入或会话类型确定 agent；必要时更新模型；重启 agent 循环
  - 成功响应：204 No Content
  - 错误码：400（请求体无效/非用户消息），404（消息不存在），500（内部错误）
- 查询消息
  - 方法/路径：GET /api/session/{sessionID}/message
  - 查询参数：before?: string; after?: string; limit 默认 50
  - 行为：支持分页（after 优先，否则 before）
  - 成功响应：200，返回消息数组（含 parts）
  - 错误码：500（内部错误）
- 查询单条消息
  - 方法/路径：GET /api/session/{sessionID}/message/{messageID}
  - 成功响应：200，返回消息对象
  - 错误码：404（消息不存在），500（内部错误）
- 查询用户历史提问
  - 方法/路径：GET /api/session/{sessionID}/message/user-prompts
  - 成功响应：200，返回用户提问摘要数组
  - 错误码：500（内部错误）

章节来源
- [routes.go:86-90](file://internal/server/routes.go#L86-L90)
- [session_routes.go:280-343](file://internal/server/session_routes.go#L280-L343)
- [session_routes.go:345-522](file://internal/server/session_routes.go#L345-L522)

### 权限回复端点
- 回复权限请求
  - 方法/路径：POST /api/session/{sessionID}/permission/{permissionID}
  - 请求体：{ response: string }，取值范围："once" | "always" | "reject"
  - 行为：将回复推送到事件总线，供权限管理器消费
  - 成功响应：204 No Content
  - 错误码：400（请求体无效）

章节来源
- [routes.go:91](file://internal/server/routes.go#L91)
- [permission_routes.go:11-31](file://internal/server/permission_routes.go#L11-L31)

### 实时事件流（SSE）
- 连接地址：GET /api/event
- 协议：text/event-stream，启用 keep-alive，禁用代理缓冲
- 初始事件：
  - server.connected：连接建立
  - server.config：服务器配置快照（如 memory 开关等）
- 心跳：server.heartbeat，每 5 秒一次
- 重连策略：服务端下发 retry: 200，客户端断线后 200ms 自动重连
- 常见业务事件：
  - session.created / session.updated / session.deleted
  - message.updated / message.part.updated
  - permission.replied（由权限回复触发）
  - note.updated 等

前端示例（参考实现）
- 使用 EventSource 连接 /api/event，解析 data JSON，统一分发到 onEvent 回调
- 错误时不主动关闭，交由浏览器按 retry 间隔自动重连

章节来源
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)

### 缓存监控端点
- 会话级缓存统计
  - 方法/路径：GET /api/session/{sessionID}/cache-stats
  - 成功响应：200，返回每条助手消息对应的缓存指标数组（输入/输出 token、缓存命中/写入、命中率、成本等）
- 会话级缓存汇总
  - 方法/路径：GET /api/session/{sessionID}/cache-summary
  - 成功响应：200，返回会话维度的汇总（总请求数、token 总量、平均命中率、总成本、首末请求时间等）
- 整体缓存统计
  - 方法/路径：GET /api/cache-stats/overall?range={today|week|month|all}
  - 成功响应：200，返回全局统计（会话数、模型 Top 榜、各会话明细、压缩事件统计等）

说明
- 命中率计算：cacheRead / inputTokens
- 压缩事件：包含最近若干次上下文压缩记录（原因、前后 token/消息量等）

章节来源
- [routes.go:92-94](file://internal/server/routes.go#L92-L94)
- [routes.go:162](file://internal/server/routes.go#L162)
- [cache_stats_routes.go:112-369](file://internal/server/cache_stats_routes.go#L112-L369)

## 依赖关系分析
- 路由层集中注册 /api 子路由，会话相关路由集中在 /api/session 下
- 会话处理器依赖工作区句柄访问存储（会话、消息、笔记等）
- 事件总线贯穿会话生命周期与消息变更，驱动 SSE 推送
- 权限回复通过事件总线解耦，便于后续扩展规则引擎
- 缓存统计从消息元信息（tokens/cost）聚合，部分字段可扩展（如请求耗时）

```mermaid
classDiagram
class Server {
+handleListSessions()
+handleCreateSession()
+handleGetSession()
+handleUpdateSession()
+handleDeleteSession()
+handleAbortSession()
+handlePrompt()
+handleRetryPrompt()
+handleGetMessages()
+handleGetMessage()
+handleGetUserPrompts()
+handlePermissionReply()
+handleGetSessionCacheStats()
+handleGetSessionCacheSummary()
+handleGetOverallCacheStats()
}
class WorkspaceHandle {
+Store
+NoteStore
}
class EventBus {
+Publish()
+SubscribeAll()
}
Server --> WorkspaceHandle : "读取/写入会话与消息"
Server --> EventBus : "发布/订阅事件"
```

图表来源
- [session_routes.go:18-700](file://internal/server/session_routes.go#L18-L700)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)

章节来源
- [routes.go:39-96](file://internal/server/routes.go#L39-L96)

## 性能与缓存监控
- 消息分页：默认每次 50 条，可通过 after/before 控制翻页
- 大响应体：JSON 响应体经 Base64 编码，降低误报风险，客户端需解码
- 缓存命中率：建议关注会话级 avgCacheHitRate 与整体 avgCacheHitRate，结合 top models 评估优化效果
- 压缩事件：观察最近压缩次数与原因，有助于判断上下文长度与成本平衡

[本节为通用指导，无需源码引用]

## 故障排查指南
- 404 会话不存在：检查 URL 中的 sessionID 是否有效；若数据库重置导致链接失效，可调用 prompt 接口自动重建会话
- 400 请求体无效：确认必填字段（如 messageId、content）与枚举值（如 permission response）正确
- 204 无内容：表示操作成功但无响应体（如发送提示、重试、中止、删除、权限回复）
- SSE 断开：客户端应遵循 retry 策略自动重连；检查网络与反向代理是否允许 text/event-stream 与 keep-alive
- 权限未生效：确认已调用权限回复接口，并在事件流中收到 permission.replied

章节来源
- [session_routes.go:345-522](file://internal/server/session_routes.go#L345-L522)
- [permission_routes.go:11-31](file://internal/server/permission_routes.go#L11-L31)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)

## 结论
本 API 围绕“会话”为核心，提供完整的生命周期管理与消息交互能力，并通过 SSE 实现低延迟的状态同步。配合缓存监控接口，可量化成本与命中率，辅助模型选择与上下文优化。

[本节为总结性内容，无需源码引用]

## 附录：端点清单与错误码

- 会话
  - GET /api/session/ → 200 列表；500 错误
  - POST /api/session/ → 201 创建；400/500
  - GET /api/session/{id} → 200/404/500
  - PATCH /api/session/{id} → 200/400/404/500
  - DELETE /api/session/{id} → 204/500
  - POST /api/session/{id}/abort → 204/500

- 消息
  - POST /api/session/{id}/prompt → 204/400/500
  - POST /api/session/{id}/retry → 204/400/404/500
  - GET /api/session/{id}/message → 200/500
  - GET /api/session/{id}/message/{msgId} → 200/404/500
  - GET /api/session/{id}/message/user-prompts → 200/500

- 权限
  - POST /api/session/{id}/permission/{permId} → 204/400

- 事件流
  - GET /api/event → 200 text/event-stream

- 缓存监控
  - GET /api/session/{id}/cache-stats → 200/500
  - GET /api/session/{id}/cache-summary → 200/500
  - GET /api/cache-stats/overall?range=... → 200/500

章节来源
- [routes.go:77-96](file://internal/server/routes.go#L77-L96)
- [routes.go:162](file://internal/server/routes.go#L162)
- [session_routes.go:18-700](file://internal/server/session_routes.go#L18-L700)
- [permission_routes.go:11-31](file://internal/server/permission_routes.go#L11-L31)
- [event_routes.go:11-71](file://internal/server/event_routes.go#L11-L71)
- [cache_stats_routes.go:112-369](file://internal/server/cache_stats_routes.go#L112-L369)