# 计划管理 API

<cite>
**本文引用的文件**
- [internal/server/plan_routes.go](file://internal/server/plan_routes.go)
- [internal/server/plan_integration.go](file://internal/server/plan_integration.go)
- [internal/server/plan_file.go](file://internal/server/plan_file.go)
- [internal/server/plan_title.go](file://internal/server/plan_title.go)
- [internal/server/task_routes.go](file://internal/server/task_routes.go)
- [internal/plan/plan.go](file://internal/plan/plan.go)
- [internal/plan/store.go](file://internal/plan/store.go)
- [internal/plan/markdown.go](file://internal/plan/markdown.go)
- [internal/task/task.go](file://internal/task/task.go)
- [internal/task/store.go](file://internal/task/store.go)
- [internal/db/006_plan_task.sql](file://internal/db/006_plan_task.sql)
- [internal/db/031_plan_draft_content.sql](file://internal/db/031_plan_draft_content.sql)
- [internal/db/032_breakdown_session_type.sql](file://internal/db/032_breakdown_session_type.sql)
- [internal/agent/breakdown.go](file://internal/agent/breakdown.go)
- [internal/bus/bus.go](file://internal/bus/bus.go)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖分析](#依赖分析)
7. [性能考虑](#性能考虑)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：API 参考与错误处理](#附录api-参考与错误处理)

## 简介
本文件为“计划管理”相关后端 API 的权威文档，覆盖以下能力：
- 计划的 CRUD、锁定、重试、中断
- 任务拆解（Breakdown）流程与重试
- 集成合并（Chain 分支合并到默认分支）与重试
- 计划消息系统（SSE 事件）、文档导出、任务列表管理
- 高级特性：重试机制、中断处理、状态同步、自动归档

## 项目结构
计划管理涉及服务端路由、领域模型、存储层、Agent 工具链、Git 集成与事件总线。关键文件如下：
- 路由与业务编排：internal/server/plan_routes.go、internal/server/task_routes.go、internal/server/plan_integration.go、internal/server/plan_file.go、internal/server/plan_title.go
- 领域模型与持久化：internal/plan/*.go、internal/task/*.go、internal/db/*.sql
- Agent 解析与提示构建：internal/agent/breakdown.go
- 事件总线：internal/bus/bus.go

```mermaid
graph TB
subgraph "HTTP 路由"
PR["plan_routes.go"]
TR["task_routes.go"]
PI["plan_integration.go"]
PF["plan_file.go"]
PT["plan_title.go"]
end
subgraph "领域模型"
PL["plan.go / store.go"]
TK["task.go / store.go"]
end
subgraph "外部集成"
GIT["git 操作(工作树/分支/PR)"]
AG["breakdown.go(任务解析)"]
BUS["bus.go(事件总线)"]
end
PR --> PL
PR --> TK
PR --> AG
PR --> BUS
TR --> TK
TR --> PL
PI --> TK
PI --> PL
PI --> GIT
PF --> PL
PF --> TK
PF --> BUS
PT --> PL
```

图示来源
- [internal/server/plan_routes.go:1-120](file://internal/server/plan_routes.go#L1-L120)
- [internal/server/task_routes.go:1-120](file://internal/server/task_routes.go#L1-L120)
- [internal/server/plan_integration.go:1-163](file://internal/server/plan_integration.go#L1-L163)
- [internal/server/plan_file.go:1-79](file://internal/server/plan_file.go#L1-L79)
- [internal/server/plan_title.go:1-137](file://internal/server/plan_title.go#L1-L137)
- [internal/plan/plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [internal/plan/store.go:1-153](file://internal/plan/store.go#L1-L153)
- [internal/task/task.go:1-48](file://internal/task/task.go#L1-L48)
- [internal/task/store.go:1-251](file://internal/task/store.go#L1-L251)
- [internal/agent/breakdown.go:1-191](file://internal/agent/breakdown.go#L1-L191)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)

章节来源
- [internal/server/plan_routes.go:1-120](file://internal/server/plan_routes.go#L1-L120)
- [internal/server/task_routes.go:1-120](file://internal/server/task_routes.go#L1-L120)
- [internal/plan/plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [internal/task/task.go:1-48](file://internal/task/task.go#L1-L48)

## 核心组件
- 计划实体与状态
  - 计划状态：open、locked
  - 拆解状态：空字符串、in_progress、completed、failed
  - 其他字段：草稿内容、压缩摘要、集成合并错误、是否待合并、是否全部任务完成等
- 任务实体与状态
  - 任务状态：pending、in_progress、completed、failed
  - 工作量与复杂度枚举
  - 依赖关系、分支名、链式分支、工作树路径、PR 信息
- 存储层
  - Plan Store：创建、查询、更新、锁定、归档、删除、按目录列出
  - Task Store：CRUD、按计划列出、原子 Claim、失败恢复、卡住任务标记
- Agent 与解析
  - Breakdown 提示构建、JSON 提取与校验、默认值填充
- Git 集成
  - 工作树创建/清理、分支管理、链式分支合并、默认分支合并、PR 创建
- 事件总线
  - 发布 plan.*、task.*、message.* 事件，供前端实时刷新

章节来源
- [internal/plan/plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [internal/plan/store.go:1-153](file://internal/plan/store.go#L1-L153)
- [internal/task/task.go:1-48](file://internal/task/task.go#L1-L48)
- [internal/task/store.go:1-251](file://internal/task/store.go#L1-L251)
- [internal/agent/breakdown.go:1-191](file://internal/agent/breakdown.go#L1-L191)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 架构总览
计划生命周期：
- 创建计划会话并生成计划记录
- 用户在对话中反复修订并保存方案后，直接锁定该持久化文档
- 触发任务拆解（Breakdown），产出任务定义并入库
- 任务执行：每个任务在独立工作树中运行 Agent，完成后自动提交、推送、开 PR（或合并到链分支）
- 所有任务完成后，支持将链分支合并到默认分支，并清理临时分支

```mermaid
sequenceDiagram
participant C as "客户端"
participant S as "Server(plan_routes)"
participant PS as "PlanStore"
participant TS as "TaskStore"
participant AG as "Agent(拆解)"
participant GIT as "Git 集成"
participant BUS as "事件总线"
C->>S : POST /plans (创建)
S->>PS : Create(plan)
S-->>C : 201 Created
C->>S : POST /plans/ : id/lock (锁定)
S->>S : 校验 DraftContent 非空
S->>PS : Lock(id)
S->>BUS : publish plan.locked
S->>AG : runBreakdown()
AG-->>TS : 批量创建任务
S-->>C : 200 OK
C->>S : POST /tasks/ : id/start (启动任务)
S->>TS : Claim(task)
S->>GIT : 创建工作树/分支
S->>S : RunLoop("build")
S->>TS : UpdateStatus(completed)
S->>GIT : 合并/推送/PR
S->>BUS : publish task.completed
S-->>C : 200 OK
```

图示来源
- [internal/server/plan_routes.go:54-116](file://internal/server/plan_routes.go#L54-L116)
- [internal/server/plan_routes.go:215-257](file://internal/server/plan_routes.go#L215-L257)
- [internal/server/plan_routes.go:548-800](file://internal/server/plan_routes.go#L548-L800)
- [internal/server/task_routes.go:236-456](file://internal/server/task_routes.go#L236-L456)
- [internal/task/store.go:159-175](file://internal/task/store.go#L159-L175)
- [internal/bus/bus.go:35-51](file://internal/bus/bus.go#L35-L51)

## 详细组件分析

### 计划 CRUD 与锁定
- 列出计划：按目录返回计划列表；对已锁定的计划，会补充集成相关信息（是否可合并、是否有错误等）
- 创建计划：同时创建计划类型会话，写入计划记录，并发布 plan.created 事件
- 获取/更新计划：基础元数据更新（标题、模型），更新后同步计划文件并广播 plan.updated
- 删除计划：级联清理任务工作树与分支，删除计划记录，清理 .minicode/plan 下的历史文件，发布 plan.deleted
- 锁定计划：
  - 要求已存在 `submit_plan` / `edit_plan` 保存的 `DraftContent`，否则返回 400
  - 不调用规划 LLM，不向计划对话添加消息，确保执行内容就是用户在文档页确认的方案
  - 将计划状态置为 locked
  - 异步执行任务拆解
  - 同步计划文件并广播 plan.locked

```mermaid
flowchart TD
Start(["进入 handleLockPlan"]) --> CheckLocked{"是否已锁定?"}
CheckLocked --> |是| ErrLocked["返回 400 已锁定"]
CheckLocked --> |否| CheckDraft{"DraftContent 是否非空?"}
CheckDraft --> |否| ErrDraft["返回 400 缺少方案草稿"]
CheckDraft --> |是| DoLock["PlanStore.Lock()"]
DoLock --> AsyncBD["异步 runBreakdown()"]
AsyncBD --> SyncFile["syncPlanFile()"]
SyncFile --> Publish["发布 plan.locked"]
Publish --> End(["返回 200"])
```

图示来源
- [internal/server/plan_routes.go:215-257](file://internal/server/plan_routes.go#L215-L257)
- [internal/server/plan_routes.go:394-453](file://internal/server/plan_routes.go#L394-L453)
- [internal/server/plan_file.go:14-49](file://internal/server/plan_file.go#L14-L49)

章节来源
- [internal/server/plan_routes.go:25-52](file://internal/server/plan_routes.go#L25-L52)
- [internal/server/plan_routes.go:54-116](file://internal/server/plan_routes.go#L54-L116)
- [internal/server/plan_routes.go:118-182](file://internal/server/plan_routes.go#L118-L182)
- [internal/server/plan_routes.go:184-213](file://internal/server/plan_routes.go#L184-L213)
- [internal/server/plan_routes.go:215-257](file://internal/server/plan_routes.go#L215-L257)
- [internal/server/plan_file.go:14-49](file://internal/server/plan_file.go#L14-L49)

### 任务拆解（Breakdown）与重试
- 触发时机：计划锁定后自动执行；也支持手动重试
- 输入：持久化最终计划文档（DraftContent）+ 历史对话 + 归档路径
- 输出：任务数组（title/description/dependencies/effort/complexity/orderIndex）
- 解析策略：优先从 submit_task_breakdown 工具调用中提取结构化 JSON；否则回退到文本解析
- 失败处理：设置 breakdown_status=failed，并允许重试；重试前清理残留 pending 任务
- 超时保护：拆解过程有硬超时，避免长期挂起

```mermaid
sequenceDiagram
participant S as "Server"
participant WS as "WorkspaceHandle"
participant ST as "SessionStore"
participant AG as "Agent(Breakdown)"
participant TS as "TaskStore"
participant BUS as "Bus"
S->>WS : workspace(p.Directory)
S->>ST : GetMessages(plan.sessionId)
S->>AG : BreakdownPrompt(draft, messages, archives)
S->>ST : 创建 breakdown 会话与首条用户消息
S->>S : RunLoop("breakdown", timeout=10m)
alt 解析成功
S->>TS : 批量创建任务
S->>BUS : publish plan.breakdown.started/completed
else 解析失败/超时
S->>BUS : publish plan.breakdown.failed
end
```

图示来源
- [internal/server/plan_routes.go:548-800](file://internal/server/plan_routes.go#L548-L800)
- [internal/agent/breakdown.go:21-49](file://internal/agent/breakdown.go#L21-L49)
- [internal/agent/breakdown.go:115-165](file://internal/agent/breakdown.go#L115-L165)
- [internal/bus/bus.go:35-51](file://internal/bus/bus.go#L35-L51)

章节来源
- [internal/server/plan_routes.go:259-308](file://internal/server/plan_routes.go#L259-L308)
- [internal/server/plan_routes.go:548-800](file://internal/server/plan_routes.go#L548-L800)
- [internal/agent/breakdown.go:1-191](file://internal/agent/breakdown.go#L1-L191)

### 任务列表管理与执行
- 列出任务：按计划 ID 返回任务列表（按 orderIndex 排序）
- 批量创建任务：支持传入 tasks 数组，自动分配链分支
- 单个任务启动：
  - 前置校验：计划必须已锁定、依赖任务已完成、未重复启动
  - 原子 Claim：防止并发重复启动
  - 创建工作树与分支，创建 build 会话与首条消息
  - 后台运行 Agent Loop，带超时控制
  - 完成后自动提交变更、推送远端、创建 PR（若无远端则仅本地保留）
  - 自动开始就绪的下游任务
- 任务状态机：pending -> in_progress -> completed/failed；failed 可重置为 pending

```mermaid
classDiagram
class Task {
+string id
+string planId
+string title
+string description
+string effort
+string complexity
+string status
+string[] dependencies
+string branchName
+string chainBranch
+string worktreePath
+string prUrl
+int prNumber
+int orderIndex
}
class TaskStore {
+Create(task) error
+Get(id) *Task
+ListByPlan(planID) []*Task
+Update(task) error
+Claim(id, sessionID, branch, wt) bool
+ResetFailed(id) bool
+ResetCompleted(id) bool
+FailStuckTasks() []*Task
}
TaskStore --> Task : "读写"
```

图示来源
- [internal/task/task.go:1-48](file://internal/task/task.go#L1-L48)
- [internal/task/store.go:1-251](file://internal/task/store.go#L1-L251)

章节来源
- [internal/server/task_routes.go:35-123](file://internal/server/task_routes.go#L35-L123)
- [internal/server/task_routes.go:125-234](file://internal/server/task_routes.go#L125-L234)
- [internal/server/task_routes.go:236-456](file://internal/server/task_routes.go#L236-L456)
- [internal/server/task_routes.go:554-582](file://internal/server/task_routes.go#L554-L582)
- [internal/task/store.go:159-202](file://internal/task/store.go#L159-L202)

### 集成合并（Chain 分支合并到默认分支）
- 链分支概念：同一计划的任务共享一个 chain 分支，便于顺序累积改动
- 合并流程：
  - 确保存在 chain 分支
  - 将所有已完成任务的分支合并进 chain 分支
  - 将 chain 分支合并到默认分支（目标分支由配置决定）
  - 成功后清理临时分支，清除错误标记
- 重试接口：当合并失败时，提供重试入口，需满足“所有任务已完成且无失败的链合并”

```mermaid
flowchart TD
A["请求重试集成合并"] --> B["校验：计划已锁定/任务全完成/无失败链合并"]
B --> C["ensurePlanChainBranch()"]
C --> D["syncCompletedTasksIntoChain()"]
D --> E{"合并成功?"}
E --> |否| F["persistIntegrationMergeError()"]
E --> |是| G["applyPlanIntegrationMerge()"]
G --> H["cleanupPlanIntegrationBranches()"]
H --> I["enrichPlanIntegration() 更新 UI 状态"]
```

图示来源
- [internal/server/plan_routes.go:310-383](file://internal/server/plan_routes.go#L310-L383)
- [internal/server/plan_integration.go:101-163](file://internal/server/plan_integration.go#L101-L163)
- [internal/server/plan_integration.go:48-76](file://internal/server/plan_integration.go#L48-L76)

章节来源
- [internal/server/plan_routes.go:310-383](file://internal/server/plan_routes.go#L310-L383)
- [internal/server/plan_integration.go:1-163](file://internal/server/plan_integration.go#L1-L163)

### 计划消息系统与文档导出
- 计划文件同步：根据会话消息与任务列表渲染 Markdown，写入 .minicode/plan/<slug>-<planId>.md，并清理过期文件
- 文档导出：
  - 获取文档内容（含 path 与更新时间）
  - 下载 Markdown 附件
- 标题生成：对 LLM 输出的标题进行清洗与截断，保证侧边栏显示简洁

```mermaid
sequenceDiagram
participant C as "客户端"
participant S as "Server"
participant PS as "PlanStore"
participant SS as "SessionStore"
participant TS as "TaskStore"
participant FS as "文件系统"
C->>S : GET /plans/ : id/document
S->>PS : Get(plan)
S->>SS : GetMessages(sessionId)
S->>TS : ListByPlan(planId)
S->>FS : 渲染并写入 .minicode/plan/*
S-->>C : {content, path, updatedAt}
C->>S : GET /plans/ : id/export
S-->>C : text/markdown 附件
```

图示来源
- [internal/server/plan_file.go:14-79](file://internal/server/plan_file.go#L14-L79)
- [internal/plan/markdown.go:13-49](file://internal/plan/markdown.go#L13-L49)
- [internal/server/plan_routes.go:1133-1212](file://internal/server/plan_routes.go#L1133-L1212)
- [internal/server/plan_title.go:10-49](file://internal/server/plan_title.go#L10-L49)

章节来源
- [internal/server/plan_file.go:14-79](file://internal/server/plan_file.go#L14-L79)
- [internal/plan/markdown.go:1-49](file://internal/plan/markdown.go#L1-L49)
- [internal/server/plan_routes.go:1133-1212](file://internal/server/plan_routes.go#L1133-L1212)
- [internal/server/plan_title.go:1-137](file://internal/server/plan_title.go#L1-L137)

### 中断处理与状态同步
- 中断计划：先取消运行中的 plan loop 与 ask_user 等待，再标记未完成助手消息为 aborted，并取消进行中的工具调用
- 前端 `planning()` 仅以 loading 标志与运行中工具为准，不再把「最后一条用户消息」误判为仍在运行，避免取消后无法继续输入
- 任务中断：通过上下文取消与超时控制，异常退出时自动失败并清理资源
- 状态同步：通过事件总线发布 plan.*、task.*、message.* 事件，前端订阅后实时更新

```mermaid
sequenceDiagram
participant C as "客户端"
participant S as "Server"
participant WS as "WorkspaceHandle"
participant BUS as "Bus"
C->>S : POST /plans/ : id/abort
S->>S : cancelPlanLoop()
S->>WS : 读取会话消息
S->>WS : 标记未完成助手消息为 aborted
S->>WS : 取消进行中的工具调用
S->>BUS : publish message.updated/message.part.updated
S-->>C : 204 No Content
```

图示来源
- [internal/server/plan_routes.go:455-546](file://internal/server/plan_routes.go#L455-L546)
- [internal/bus/bus.go:35-51](file://internal/bus/bus.go#L35-L51)

章节来源
- [internal/server/plan_routes.go:455-546](file://internal/server/plan_routes.go#L455-L546)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 依赖分析
- 模块耦合
  - plan_routes 依赖 plan_store、task_store、session_store、git、agent、bus
  - task_routes 依赖 task_store、plan_store、git、bus
  - plan_integration 依赖 git、task_store、plan_store
  - plan_file 依赖 plan_store、task_store、session_store、文件系统
- 数据库迁移
  - 计划与任务表结构、索引、新增字段（draft_content、breakdown session type 等）

```mermaid
graph LR
PR["plan_routes.go"] --> PStore["plan/store.go"]
PR --> TStore["task/store.go"]
PR --> Bus["bus.go"]
PR --> Agent["breakdown.go"]
TR["task_routes.go"] --> TStore
TR --> PStore
TR --> Bus
PI["plan_integration.go"] --> TStore
PI --> PStore
PI --> Git["git 集成"]
PF["plan_file.go"] --> PStore
PF --> TStore
PF --> Bus
```

图示来源
- [internal/server/plan_routes.go:1-120](file://internal/server/plan_routes.go#L1-L120)
- [internal/server/task_routes.go:1-120](file://internal/server/task_routes.go#L1-L120)
- [internal/server/plan_integration.go:1-163](file://internal/server/plan_integration.go#L1-L163)
- [internal/server/plan_file.go:1-79](file://internal/server/plan_file.go#L1-L79)
- [internal/plan/store.go:1-153](file://internal/plan/store.go#L1-L153)
- [internal/task/store.go:1-251](file://internal/task/store.go#L1-L251)
- [internal/agent/breakdown.go:1-191](file://internal/agent/breakdown.go#L1-L191)
- [internal/bus/bus.go:1-71](file://internal/bus/bus.go#L1-L71)

章节来源
- [internal/db/006_plan_task.sql:1-49](file://internal/db/006_plan_task.sql#L1-L49)
- [internal/db/031_plan_draft_content.sql:1-6](file://internal/db/031_plan_draft_content.sql#L1-L6)
- [internal/db/032_breakdown_session_type.sql:1-11](file://internal/db/032_breakdown_session_type.sql#L1-L11)

## 性能考虑
- 拆解与任务执行均使用超时控制，避免长时间占用资源
- 任务 Claim 使用原子更新，减少并发竞争与重复执行
- Git 操作加全局互斥，避免并发 worktree/branch 操作导致的数据竞争
- 事件总线采用缓冲通道，过载时丢弃事件并计数，降低阻塞风险
- 计划文件同步仅在必要节点触发，避免频繁 IO

[本节为通用指导，不直接分析具体文件]

## 故障排查指南
- 计划无法锁定
  - 确认规划 Agent 已通过 `submit_plan` / `edit_plan` 保存方案，并等待当前修订结束
- 任务拆解失败
  - 查看 breakdown_status 与 breakdown_warnings；必要时点击“重试 Breakdown”，系统将清理残留 pending 任务
- 集成合并失败
  - 检查 integration_merge_error 与 integration_merge_pending；确认所有任务已完成且无失败的链合并，再重试“重试集成合并”
- 任务无法启动
  - 确认计划已锁定、依赖任务已完成、任务未被重复启动
- 任务卡住
  - 服务重启时会把 in_progress 任务标记为 failed；可在 UI 上重置并重试
- 文档导出为空
  - 确认已有 `submit_plan` / `edit_plan` 保存的草稿；聊天回复不会作为文档回退内容

章节来源
- [internal/server/plan_routes.go:215-257](file://internal/server/plan_routes.go#L215-L257)
- [internal/server/plan_routes.go:259-308](file://internal/server/plan_routes.go#L259-L308)
- [internal/server/plan_routes.go:310-383](file://internal/server/plan_routes.go#L310-L383)
- [internal/server/task_routes.go:236-456](file://internal/server/task_routes.go#L236-L456)
- [internal/task/store.go:204-251](file://internal/task/store.go#L204-L251)

## 结论
计划管理 API 围绕“计划—任务—执行—集成”的主线设计，具备完善的锁定与重试机制、稳健的中断处理、实时的状态同步以及便捷的文档导出能力。通过链式分支与默认分支的合并策略，既保证了多任务协作的可追溯性，又简化了最终集成的操作流程。

[本节为总结，不直接分析具体文件]

## 附录：API 参考与错误处理

### 计划相关
- 列出计划
  - 方法：GET
  - 路径：/plans
  - 响应：计划数组
  - 错误：500 内部错误
- 创建计划
  - 方法：POST
  - 路径：/plans
  - 请求体：{ directory?, title?, model? }
  - 响应：计划对象
  - 错误：400 无效请求体、500 内部错误
- 获取计划
  - 方法：GET
  - 路径：/plans/:planID
  - 响应：计划对象
  - 错误：404 不存在、500 内部错误
- 更新计划
  - 方法：PATCH
  - 路径：/plans/:planID
  - 请求体：{ title?, model? }
  - 响应：计划对象
  - 错误：400 无效请求体、404 不存在、500 内部错误
- 删除计划
  - 方法：DELETE
  - 路径：/plans/:planID
  - 响应：204 无内容
  - 错误：500 内部错误
- 锁定计划
  - 方法：POST
  - 路径：/plans/:planID/lock
  - 响应：计划对象
  - 错误：400 已锁定/缺少持久化方案、404 不存在、500 内部错误
- 中止计划
  - 方法：POST
  - 路径：/plans/:planID/abort
  - 响应：204 无内容
  - 错误：404 不存在
- 重试任务拆解
  - 方法：POST
  - 路径：/plans/:planID/retry-breakdown
  - 响应：计划对象
  - 错误：400 非锁定/已在进行中/未失败、404 不存在、500 内部错误
- 重试集成合并
  - 方法：POST
  - 路径：/plans/:planID/retry-integration-merge
  - 响应：计划对象
  - 错误：400 非锁定/任务未完成/存在失败链合并/无任务、500 内部错误
- 获取计划文档
  - 方法：GET
  - 路径：/plans/:planID/document
  - 响应：{ content, path, updatedAt }
  - 错误：404 不存在、500 内部错误
- 导出计划文档
  - 方法：GET
  - 路径：/plans/:planID/export
  - 响应：text/markdown 附件
  - 错误：404 不存在、500 内部错误

章节来源
- [internal/server/plan_routes.go:25-52](file://internal/server/plan_routes.go#L25-L52)
- [internal/server/plan_routes.go:54-116](file://internal/server/plan_routes.go#L54-L116)
- [internal/server/plan_routes.go:118-182](file://internal/server/plan_routes.go#L118-L182)
- [internal/server/plan_routes.go:184-213](file://internal/server/plan_routes.go#L184-L213)
- [internal/server/plan_routes.go:215-257](file://internal/server/plan_routes.go#L215-L257)
- [internal/server/plan_routes.go:259-308](file://internal/server/plan_routes.go#L259-L308)
- [internal/server/plan_routes.go:310-383](file://internal/server/plan_routes.go#L310-L383)
- [internal/server/plan_routes.go:455-469](file://internal/server/plan_routes.go#L455-L469)
- [internal/server/plan_routes.go:1150-1212](file://internal/server/plan_routes.go#L1150-L1212)

### 任务相关
- 列出任务
  - 方法：GET
  - 路径：/plans/:planID/tasks
  - 响应：任务数组
  - 错误：500 内部错误
- 批量创建任务
  - 方法：POST
  - 路径：/plans/:planID/tasks
  - 请求体：{ tasks: [{ title, description?, effort?, complexity?, dependencies?, orderIndex? }] }
  - 响应：任务数组
  - 错误：400 无效请求体、404 不存在、500 内部错误
- 获取任务
  - 方法：GET
  - 路径：/tasks/:taskID
  - 响应：任务对象
  - 错误：404 不存在、500 内部错误
- 更新任务
  - 方法：PATCH
  - 路径：/tasks/:taskID
  - 请求体：{ title?, description?, effort?, complexity?, status?, branchName? }
  - 响应：任务对象
  - 错误：400 无效枚举/状态转换非法、404 不存在、500 内部错误
- 启动任务
  - 方法：POST
  - 路径：/tasks/:taskID/start
  - 请求体：{ reasoningMode? }
  - 响应：任务对象
  - 错误：400 已启动/非 pending/依赖未完成/计划未锁定、404 不存在、500 内部错误

章节来源
- [internal/server/task_routes.go:35-123](file://internal/server/task_routes.go#L35-L123)
- [internal/server/task_routes.go:125-234](file://internal/server/task_routes.go#L125-L234)
- [internal/server/task_routes.go:236-285](file://internal/server/task_routes.go#L236-L285)

### 事件总线（SSE）
- 常用事件
  - plan.created、plan.updated、plan.deleted、plan.locked
  - plan.breakdown.started、plan.breakdown.completed、plan.breakdown.failed
  - plan.integration_merge.failed、plan.integration_merge.completed
  - task.created、task.updated、task.started、task.completed
  - message.updated、message.part.updated
- 事件属性示例
  - plan.locked: { planId }
  - plan.breakdown.started: { planId }
  - plan.breakdown.failed: { planId, reason }
  - plan.integration_merge.failed: { planId, error }
  - task.completed: { ...task 对象 }

章节来源
- [internal/bus/bus.go:35-51](file://internal/bus/bus.go#L35-L51)
- [internal/server/plan_routes.go:113-116](file://internal/server/plan_routes.go#L113-L116)
- [internal/server/plan_routes.go:179-182](file://internal/server/plan_routes.go#L179-L182)
- [internal/server/plan_routes.go:211-213](file://internal/server/plan_routes.go#L211-L213)
- [internal/server/plan_routes.go:254-257](file://internal/server/plan_routes.go#L254-L257)
- [internal/server/plan_routes.go:302-308](file://internal/server/plan_routes.go#L302-L308)
- [internal/server/plan_routes.go:846-861](file://internal/server/plan_routes.go#L846-L861)
- [internal/server/plan_routes.go:768-772](file://internal/server/plan_routes.go#L768-L772)
- [internal/server/task_routes.go:121-123](file://internal/server/task_routes.go#L121-L123)
- [internal/server/task_routes.go:232-234](file://internal/server/task_routes.go#L232-L234)
- [internal/server/task_routes.go:454-456](file://internal/server/task_routes.go#L454-L456)