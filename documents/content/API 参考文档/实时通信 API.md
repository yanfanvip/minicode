# 实时通信 API

<cite>
**本文引用的文件**   
- [internal/server/event_routes.go](file://internal/server/event_routes.go)
- [internal/bus/bus.go](file://internal/bus/bus.go)
- [internal/agent/loop.go](file://internal/agent/loop.go)
- [web/src/api/sse.ts](file://web/src/api/sse.ts)
- [web/src/context/server.tsx](file://web/src/context/server.tsx)
- [web/src/context/session.tsx](file://web/src/context/session.tsx)
- [web/src/context/plan.tsx](file://web/src/context/plan.tsx)
- [web/src/context/notification.tsx](file://web/src/context/notification.tsx)
- [internal/server/terminal_routes.go](file://internal/server/terminal_routes.go)
- [internal/terminal/protocol.go](file://internal/terminal/protocol.go)
- [web/src/lib/terminal-ws.ts](file://web/src/lib/terminal-ws.ts)
- [internal/indexer/indexer.go](file://internal/indexer/indexer.go)
- [internal/server/task_routes.go](file://internal/server/task_routes.go)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与优化](#性能与优化)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：事件协议与客户端集成示例](#附录事件协议与客户端集成示例)

## 简介
本文件面向开发者，系统化梳理并记录本项目中的实时通信能力，包括：
- SSE（Server-Sent Events）事件流接口：会话消息、系统通知、进度更新等事件类型
- WebSocket 终端接口：连接建立、消息协议、断线重连机制
- 实时数据订阅模式、事件过滤与去抖策略
- 性能优化建议与调试方法
- 前端集成要点与参考路径

## 项目结构
实时通信相关代码主要分布在后端服务层与前端上下文/工具库中：
- 后端
  - SSE 事件路由与心跳、配置广播
  - 内部总线（Bus）用于跨模块事件分发
  - Agent 循环在关键节点发布事件（消息、部分更新、任务、索引进度等）
  - WebSocket 终端路由与协议定义
- 前端
  - SSE 客户端封装与全局服务器上下文
  - 会话/计划/通知等上下文对事件的消费与状态同步
  - WebSocket 终端客户端封装

```mermaid
graph TB
subgraph "后端"
A["SSE 事件路由<br/>event_routes.go"]
B["内部总线 Bus<br/>bus.go"]
C["Agent 循环<br/>agent/loop.go"]
D["WebSocket 终端路由<br/>server/terminal_routes.go"]
E["终端协议定义<br/>terminal/protocol.go"]
F["索引进度发布<br/>indexer/indexer.go"]
G["任务状态变更<br/>server/task_routes.go"]
end
subgraph "前端"
H["SSE 客户端封装<br/>web/src/api/sse.ts"]
I["服务器上下文<br/>web/src/context/server.tsx"]
J["会话上下文<br/>web/src/context/session.tsx"]
K["计划上下文<br/>web/src/context/plan.tsx"]
L["通知上下文<br/>web/src/context/notification.tsx"]
M["终端 WS 客户端<br/>web/src/lib/terminal-ws.ts"]
end
C --> B
F --> B
G --> B
A --> B
A --> H
H --> I
I --> J
I --> K
I --> L
D --> E
M --> D
```

图表来源
- [internal/server/event_routes.go:1-71](file://internal/server/event_routes.go#L1-L71)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/server/terminal_routes.go:1-75](file://internal/server/terminal_routes.go#L1-L75)
- [internal/terminal/protocol.go:1-47](file://internal/terminal/protocol.go#L1-L47)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)
- [web/src/api/sse.ts:1-35](file://web/src/api/sse.ts#L1-L35)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [web/src/context/plan.tsx:1036-1071](file://web/src/context/plan.tsx#L1036-L1071)
- [web/src/context/notification.tsx:1-43](file://web/src/context/notification.tsx#L1-L43)
- [web/src/lib/terminal-ws.ts:1-90](file://web/src/lib/terminal-ws.ts#L1-L90)

章节来源
- [internal/server/event_routes.go:1-71](file://internal/server/event_routes.go#L1-L71)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/server/terminal_routes.go:1-75](file://internal/server/terminal_routes.go#L1-L75)
- [internal/terminal/protocol.go:1-47](file://internal/terminal/protocol.go#L1-L47)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)
- [web/src/api/sse.ts:1-35](file://web/src/api/sse.ts#L1-L35)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [web/src/context/plan.tsx:1036-1071](file://web/src/context/plan.tsx#L1036-L1071)
- [web/src/context/notification.tsx:1-43](file://web/src/context/notification.tsx#L1-L43)
- [web/src/lib/terminal-ws.ts:1-90](file://web/src/lib/terminal-ws.ts#L1-L90)

## 核心组件
- SSE 事件路由
  - 设置响应头为 text/event-stream，禁用缓存与代理缓冲
  - 发送 retry 指令以控制浏览器重连间隔
  - 首次推送 server.connected 与 server.config 事件
  - 通过内部总线订阅所有事件并转发到客户端，同时周期性发送 server.heartbeat
- 内部总线（Bus）
  - 提供 Publish/SubscribeAll/Unsubscribe 能力
  - 使用带缓冲的通道，当消费者处理不及会丢弃事件并计数
- Agent 循环事件发布
  - 在文本/推理流式输出、工具调用结果、错误/中止、完成等阶段发布 message.updated 与 message.part.updated
  - 发布 loop.done、loop.compacted、loop.preprocess、memory.savings、callgraph.built 等业务事件
- WebSocket 终端
  - 接受 HTTP 升级建立 WebSocket
  - 双向传输：二进制帧用于终端字节流，文本帧用于 resize/exit/error 控制消息
  - 生命周期管理：创建 PTY 会话、读写协程、退出码上报、正常关闭

章节来源
- [internal/server/event_routes.go:1-71](file://internal/server/event_routes.go#L1-L71)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/server/terminal_routes.go:1-75](file://internal/server/terminal_routes.go#L1-L75)
- [internal/terminal/protocol.go:1-47](file://internal/terminal/protocol.go#L1-L47)

## 架构总览
下图展示了从业务侧产生事件到前端渲染的完整链路。

```mermaid
sequenceDiagram
participant Agent as "Agent 循环"
participant Bus as "内部总线"
participant SSE as "SSE 路由"
participant Client as "前端 SSE 客户端"
participant UI as "前端上下文/组件"
Agent->>Bus : "Publish(事件类型, 属性)"
Bus-->>SSE : "订阅通道收到事件"
SSE-->>Client : "data : JSON 事件"
Client->>UI : "onEvent(event)"
UI->>UI : "根据事件类型更新状态/拉取增量"
```

图表来源
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/bus/bus.go:35-51](file://internal/bus/bus.go#L35-L51)
- [internal/server/event_routes.go:42-70](file://internal/server/event_routes.go#L42-L70)
- [web/src/api/sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)

## 详细组件分析

### SSE 事件流接口
- 连接建立
  - 客户端通过 EventSource 连接到 /event，服务端返回 retry 指令与初始事件
  - 首次推送 server.connected 与 server.config，便于客户端立即获知内存等配置
- 事件格式
  - 每个事件为 JSON，包含 type 与 properties 字段
  - 常见事件类型：
    - 连接/心跳：server.connected、server.disconnected、server.heartbeat
    - 配置：server.config（含 memoryEnabled、memoryProvider 等）
    - 会话消息：message.updated、message.part.updated
    - 流程控制：loop.done、loop.compacted、loop.preprocess、loop.thinking-retry
    - 资源节省：memory.savings
    - 文档索引：docindex.progress
    - 任务：task.started、task.updated、task.completed、task.failed、task.retried
    - 调用图：callgraph.built、callgraph.updated
- 断线重连
  - 服务端通过 retry: 200 指定浏览器重连间隔
  - 前端不主动关闭或重建 EventSource，交由浏览器按重试间隔自动重连
  - 重连后，上下文会在 connected 回调中主动拉取活跃会话的最新消息，避免遗漏
- 事件过滤与去抖
  - 前端维护 eventTick 与 lastEvent，仅在事件类型匹配时触发刷新
  - 针对高频 message.part.updated，采用去抖窗口与待处理 ID 集合合并，避免中间更新丢失
  - 结合“快速轮询”与“SSE 驱动刷新”，在 SSE 延迟或缺失时兜底

```mermaid
flowchart TD
Start(["SSE 连接建立"]) --> Init["发送 retry 与初始事件"]
Init --> Subscribe["订阅总线事件"]
Subscribe --> Loop{"等待事件/心跳"}
Loop --> |事件| Marshal["序列化事件"]
Marshal --> Send["写入 data: JSON"]
Send --> Loop
Loop --> |心跳| HB["发送 server.heartbeat"]
HB --> Loop
Loop --> |断开| Reconnect["浏览器按 retry 重连"]
Reconnect --> Init
```

图表来源
- [internal/server/event_routes.go:11-70](file://internal/server/event_routes.go#L11-L70)
- [web/src/api/sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)

章节来源
- [internal/server/event_routes.go:1-71](file://internal/server/event_routes.go#L1-L71)
- [web/src/api/sse.ts:1-35](file://web/src/api/sse.ts#L1-L35)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [web/src/context/plan.tsx:1036-1071](file://web/src/context/plan.tsx#L1036-L1071)
- [web/src/context/notification.tsx:1-43](file://web/src/context/notification.tsx#L1-L43)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)

### WebSocket 终端接口
- 连接建立
  - 客户端构造 ws/wss URL，附加 directory 查询参数
  - 服务端 Accept 升级，创建 PTY 会话，启动读写协程
- 消息协议
  - 文本帧：JSON 控制消息
    - 客户端 -> 服务端：resize（cols, rows）
    - 服务端 -> 客户端：exit（code）、error（message）
  - 二进制帧：终端字节流（stdout/stderr）
- 生命周期与关闭
  - 会话退出码通过 exit 文本帧通知客户端
  - 异常或读/写结束均触发 Close，携带正常关闭原因
- 断线重连
  - 前端在 error 事件中回调 onError，由上层组件决定重连策略（例如延时重试、指数退避）

```mermaid
sequenceDiagram
participant FE as "前端终端客户端"
participant WS as "WebSocket 路由"
participant PTY as "PTY 会话"
FE->>WS : "HTTP 升级 /api/terminal/ws?directory=..."
WS->>PTY : "Create(dir, cols, rows)"
WS-->>FE : "连接成功"
FE->>WS : "文本帧 : {type : 'resize', cols, rows}"
WS->>PTY : "Resize(cols, rows)"
FE->>WS : "二进制帧 : 输入字节"
WS->>PTY : "Write(data)"
PTY-->>WS : "Output 字节流"
WS-->>FE : "二进制帧 : 输出字节"
PTY-->>WS : "ExitCode"
WS-->>FE : "文本帧 : {type : 'exit', code}"
WS-->>FE : "Close(正常关闭)"
```

图表来源
- [internal/server/terminal_routes.go:11-75](file://internal/server/terminal_routes.go#L11-L75)
- [internal/terminal/protocol.go:1-47](file://internal/terminal/protocol.go#L1-L47)
- [web/src/lib/terminal-ws.ts:12-90](file://web/src/lib/terminal-ws.ts#L12-L90)

章节来源
- [internal/server/terminal_routes.go:1-75](file://internal/server/terminal_routes.go#L1-L75)
- [internal/terminal/protocol.go:1-47](file://internal/terminal/protocol.go#L1-L47)
- [web/src/lib/terminal-ws.ts:1-90](file://web/src/lib/terminal-ws.ts#L1-L90)

### 事件类型与语义
- 连接与心跳
  - server.connected：连接建立
  - server.disconnected：连接断开（由浏览器 onerror 触发）
  - server.heartbeat：保活心跳
- 配置
  - server.config：包含 memoryEnabled、memoryProvider 等
- 会话消息
  - message.updated：消息级别更新（如 finish 状态、错误信息）
  - message.part.updated：消息分片更新（文本/推理/工具结果等），properties 包含 messageId、sessionId、partId
- 流程控制
  - loop.done：循环结束；properties 含 sessionId、reason、directory、sessionType、title、agent（供编码页通知过滤）
  - loop.compacted：上下文被压缩
  - loop.preprocess：Loop 前任务上下文预摘要；properties 含 sessionId、phase（`started` | `done`）。失败时静默降级，可能只有 started 而无 done
  - loop.thinking-retry：思考溢出重试提示
- 资源与指标
  - memory.savings：内存节省统计（token 数）
- 文档索引
  - docindex.progress：phase、total、completed、failed 等
- 任务
  - task.started、task.updated、task.completed、task.failed、task.retried
- 调用图
  - callgraph.built、callgraph.updated

章节来源
- [internal/server/event_routes.go:29-40](file://internal/server/event_routes.go#L29-L40)
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)
- [web/src/context/notification.tsx:1-43](file://web/src/context/notification.tsx#L1-L43)

## 依赖关系分析
- 耦合与内聚
  - Agent 循环与索引器、任务路由通过 Bus 松耦合发布事件
  - SSE 路由仅依赖 Bus 订阅与 HTTP 写入，职责单一
  - 前端各上下文通过统一的 server.eventTick/lastEvent 进行事件消费，降低重复订阅复杂度
- 外部依赖
  - SSE 依赖浏览器 EventSource 的重连机制
  - WebSocket 依赖 coder/websocket 库
- 潜在环路与风险
  - 无直接循环依赖；但需注意高吞吐下 Bus 丢事件计数增长，应配合前端去抖与增量拉取

```mermaid
graph LR
Agent["Agent 循环"] --> Bus["内部总线"]
Indexer["索引器"] --> Bus
TaskRoutes["任务路由"] --> Bus
SSE["SSE 路由"] --> Bus
SSE --> ClientSSE["前端 SSE 客户端"]
ClientSSE --> ServerCtx["服务器上下文"]
ServerCtx --> SessionCtx["会话上下文"]
ServerCtx --> PlanCtx["计划上下文"]
ServerCtx --> NotifyCtx["通知上下文"]
TermWS["终端 WS 客户端"] --> TermRoute["终端路由"]
```

图表来源
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)
- [internal/server/event_routes.go:42-70](file://internal/server/event_routes.go#L42-L70)
- [web/src/api/sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [web/src/context/plan.tsx:1036-1071](file://web/src/context/plan.tsx#L1036-L1071)
- [web/src/context/notification.tsx:1-43](file://web/src/context/notification.tsx#L1-L43)
- [web/src/lib/terminal-ws.ts:12-90](file://web/src/lib/terminal-ws.ts#L12-L90)
- [internal/server/terminal_routes.go:11-75](file://internal/server/terminal_routes.go#L11-L75)

章节来源
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)
- [internal/server/event_routes.go:1-71](file://internal/server/event_routes.go#L1-L71)
- [web/src/api/sse.ts:1-35](file://web/src/api/sse.ts#L1-L35)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/lib/terminal-ws.ts:1-90](file://web/src/lib/terminal-ws.ts#L1-L90)

## 性能与优化
- 事件节流与去抖
  - 对 message.part.updated 使用短窗口去抖与待处理 ID 集合合并，减少频繁拉取导致的抖动与丢失
- 增量拉取
  - 基于最后一条消息 ID 增量获取新消息，避免全量刷新
- 心跳与重连
  - 5 秒心跳保持长连接活性；retry: 200 缩短重连间隙，提升恢复速度
- 存储落盘频率
  - 文本/推理分片按固定间隔批量落盘，平衡实时性与 IO 压力
- 观察者丢弃监控
  - 关注 Bus 丢弃计数，必要时扩大缓冲区或优化消费者处理速率

章节来源
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [internal/server/event_routes.go:45-70](file://internal/server/event_routes.go#L45-L70)
- [internal/agent/loop.go:656-710](file://internal/agent/loop.go#L656-L710)
- [internal/bus/bus.go:35-51](file://internal/bus/bus.go#L35-L51)

## 故障排查指南
- SSE 无法接收事件
  - 检查浏览器控制台是否出现解析警告；确认服务端已返回 retry 与初始事件
  - 观察 server.connected/disconnected 事件，确认连接状态
- 消息更新不同步
  - 检查 message.part.updated 是否频繁到达导致 UI 闪烁；确认去抖逻辑生效
  - 核对增量拉取是否基于正确的 lastId
- WebSocket 终端无输出
  - 确认目录参数正确、Accept 成功
  - 检查文本帧是否收到 exit/error；二进制帧是否正常转发
- 任务状态未更新
  - 检查 task.* 事件是否发布并被前端消费
- 索引进度停滞
  - 检查 docindex.progress 事件是否持续推送，phase 是否为 done

章节来源
- [web/src/api/sse.ts:13-30](file://web/src/api/sse.ts#L13-L30)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [internal/server/terminal_routes.go:11-75](file://internal/server/terminal_routes.go#L11-L75)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)

## 结论
本项目通过“内部总线 + SSE/WebSocket”的组合实现了低耦合、可扩展的实时通信体系。SSE 负责通用事件广播与配置/心跳，WebSocket 专注终端双向交互。前端通过统一上下文聚合事件，并结合去抖与增量拉取保证体验流畅。建议在高峰期关注 Bus 丢弃计数与 SSE 心跳，必要时调整缓冲与重连策略。

## 附录：事件协议与客户端集成示例

### SSE 事件协议
- 基础结构
  - type: string
  - properties: any
- 常用事件
  - server.connected / server.disconnected / server.heartbeat
  - server.config（含 memoryEnabled、memoryProvider）
  - message.updated（含 sessionId、finish、error 等）
  - message.part.updated（含 messageId、sessionId、partId）
  - loop.done / loop.compacted / loop.preprocess / loop.thinking-retry
  - memory.savings（含 sessionId、savedTokens）
  - docindex.progress（含 phase、total、completed、failed）
  - task.started / task.updated / task.completed / task.failed / task.retried
  - callgraph.built / callgraph.updated

章节来源
- [internal/server/event_routes.go:29-40](file://internal/server/event_routes.go#L29-L40)
- [internal/agent/loop.go:635-739](file://internal/agent/loop.go#L635-L739)
- [internal/indexer/indexer.go:498-511](file://internal/indexer/indexer.go#L498-L511)
- [internal/server/task_routes.go:191-243](file://internal/server/task_routes.go#L191-L243)

### WebSocket 终端协议
- 文本帧（JSON）
  - 客户端 -> 服务端：{type:"resize", cols:number, rows:number}
  - 服务端 -> 客户端：{type:"exit", code:number} | {type:"error", message:string}
- 二进制帧
  - 终端字节流（stdout/stderr）

章节来源
- [internal/terminal/protocol.go:1-47](file://internal/terminal/protocol.go#L1-L47)
- [internal/server/terminal_routes.go:11-75](file://internal/server/terminal_routes.go#L11-L75)
- [web/src/lib/terminal-ws.ts:12-90](file://web/src/lib/terminal-ws.ts#L12-L90)

### 前端集成要点
- SSE
  - 使用 createSSE 连接 /event，监听 onEvent
  - 在 server.connected 后拉取当前会话消息，确保断线重连后状态一致
  - 对 message.part.updated 使用去抖与待处理 ID 集合合并，避免中间更新丢失
- WebSocket
  - 使用 connectTerminal 建立连接，注册 onData/onExit/onError
  - 发送 resize 文本帧适配终端尺寸；接收 exit 文本帧处理进程退出

章节来源
- [web/src/api/sse.ts:10-34](file://web/src/api/sse.ts#L10-L34)
- [web/src/context/server.tsx:90-136](file://web/src/context/server.tsx#L90-L136)
- [web/src/context/session.tsx:817-940](file://web/src/context/session.tsx#L817-L940)
- [web/src/context/plan.tsx:1036-1071](file://web/src/context/plan.tsx#L1036-L1071)
- [web/src/lib/terminal-ws.ts:1-90](file://web/src/lib/terminal-ws.ts#L1-L90)