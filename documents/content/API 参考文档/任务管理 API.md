# 任务管理 API

<cite>
**本文引用的文件**   
- [task_routes.go](file://internal/server/task_routes.go)
- [routes.go](file://internal/server/routes.go)
- [task.go](file://internal/task/task.go)
- [store.go](file://internal/task/store.go)
- [plan.go](file://internal/plan/plan.go)
- [006_plan_task.sql](file://internal/db/006_plan_task.sql)
- [015_chain_branch.sql](file://internal/db/015_chain_branch.sql)
- [033_plan_integration_merge_error.sql](file://internal/db/033_plan_integration_merge_error.sql)
- [bus.go](file://internal/bus/bus.go)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与并发特性](#性能与并发特性)
8. [实时监控与进度跟踪](#实时监控与进度跟踪)
9. [错误处理策略](#错误处理策略)
10. [最佳实践](#最佳实践)
11. [常见问题排查](#常见问题排查)
12. [结论](#结论)

## 简介
本文件面向任务管理 API，覆盖任务的创建、启动、完成、失败、重试、重新执行等接口；详细说明任务链合并机制、任务状态管理与转换规则、错误处理策略；并提供任务执行的实时监控与进度跟踪方案。文档同时给出最佳实践与常见问题解决方案，帮助使用者稳定高效地集成与运维。

## 项目结构
任务管理相关代码主要分布在以下模块：
- HTTP 路由与控制器：负责解析请求、校验参数、调用领域逻辑并返回响应
- 任务领域模型与存储：定义任务数据结构、状态常量以及持久化操作
- 计划（Plan）模型：提供任务所属计划的上下文信息
- 数据库迁移脚本：定义 plan 与 task 表结构及后续扩展字段
- 事件总线：用于发布任务生命周期事件，供前端或外部系统订阅

```mermaid
graph TB
Client["客户端"] --> Router["HTTP 路由<br/>/api/tasks/{taskID}/*"]
Router --> TaskCtrl["任务控制器<br/>handle*Task*"]
TaskCtrl --> Store["任务存储<br/>Store"]
TaskCtrl --> PlanModel["计划模型<br/>Plan"]
TaskCtrl --> GitOps["Git 操作封装"]
TaskCtrl --> Bus["事件总线<br/>Bus.Publish"]
Store --> DB["SQLite 数据库"]
```

图表来源
- [routes.go:120-131](file://internal/server/routes.go#L120-L131)
- [task_routes.go:1-800](file://internal/server/task_routes.go#L1-L800)
- [store.go:1-251](file://internal/task/store.go#L1-L251)
- [plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

章节来源
- [routes.go:120-131](file://internal/server/routes.go#L120-L131)
- [task_routes.go:1-800](file://internal/server/task_routes.go#L1-L800)
- [store.go:1-251](file://internal/task/store.go#L1-L251)
- [plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 核心组件
- 任务模型与状态
  - 任务包含标识、关联计划、会话、父任务、标题、描述、工作量、复杂度、状态、依赖、分支名、链分支、工作树路径、PR 信息、顺序索引、时间戳等字段
  - 状态包括：待处理、进行中、已完成、失败
  - 工作量等级：S、M、L、XL
  - 复杂度等级：low、medium、high
- 任务存储
  - 提供创建、查询、列表、更新、原子认领、重置失败/已完成、标记卡住任务为失败等能力
  - 支持按计划列出任务并按依赖就绪性筛选可执行任务
- 计划模型
  - 提供计划状态（开放/锁定）、推理模式、集成合并错误与挂起标志等上下文
- 事件总线
  - 发布任务生命周期事件，如创建、开始、完成、失败、重试等

章节来源
- [task.go:1-48](file://internal/task/task.go#L1-L48)
- [store.go:1-251](file://internal/task/store.go#L1-L251)
- [plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 架构总览
任务管理 API 的端到端流程如下：
- 客户端通过 REST 接口触发任务操作
- 控制器进行权限与工作区校验、参数校验与状态机检查
- 控制器调用任务存储进行持久化变更
- 控制器协调 Git 工作树、分支、PR 等操作
- 控制器通过事件总线发布任务事件，供前端实时展示

```mermaid
sequenceDiagram
participant C as "客户端"
participant R as "路由层"
participant T as "任务控制器"
participant S as "任务存储"
participant G as "Git 操作"
participant B as "事件总线"
C->>R : POST /api/plans/{planID}/tasks
R->>T : handleCreateTasks
T->>S : Create(批量)
T->>T : 分配链分支
T->>B : Publish("task.created")
T-->>C : 201 Created
C->>R : POST /api/tasks/{taskID}/start
R->>T : handleStartTask
T->>S : Claim(原子)
T->>G : 创建工作树/分支
T->>B : Publish("task.started")
T-->>C : 200 OK
C->>R : POST /api/tasks/{taskID}/complete
R->>T : handleCompleteTask
T->>S : UpdateStatus(completed)
T->>T : completeTask(链合并或独立 PR)
T->>B : Publish("task.completed")
T-->>C : 200 OK
```

图表来源
- [routes.go:120-131](file://internal/server/routes.go#L120-L131)
- [task_routes.go:1-800](file://internal/server/task_routes.go#L1-L800)
- [store.go:1-251](file://internal/task/store.go#L1-L251)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 详细组件分析

### 任务数据模型与状态机
- 任务字段说明
  - id、planId、sessionId、parentTaskId、title、description、effort、complexity、status、dependencies、branchName、chainBranch、worktreePath、prUrl、prNumber、prError、orderIndex、createdAt、updatedAt
- 状态转换规则
  - pending → in_progress
  - in_progress → completed | failed
  - completed → 无出边
  - failed → pending
- 依赖就绪条件
  - 仅当所有依赖任务状态均为 completed 时，任务才可被自动启动

```mermaid
stateDiagram-v2
[*] --> 待处理
待处理 --> 进行中 : "启动/认领成功"
进行中 --> 已完成 : "完成"
进行中 --> 失败 : "失败/超时/异常"
失败 --> 待处理 : "重试/重置"
```

图表来源
- [task.go:1-48](file://internal/task/task.go#L1-L48)
- [task_routes.go:143-234](file://internal/server/task_routes.go#L143-L234)
- [store.go:124-152](file://internal/task/store.go#L124-L152)

章节来源
- [task.go:1-48](file://internal/task/task.go#L1-L48)
- [task_routes.go:143-234](file://internal/server/task_routes.go#L143-L234)
- [store.go:124-152](file://internal/task/store.go#L124-L152)

### 任务存储与原子操作
- 关键方法
  - Create、Get、ListByPlan、Update、UpdateStatus、Delete
  - GetReadyTasks：按依赖计算可执行任务集合
  - Claim：原子将 pending 且未分配 session 的任务转为 in_progress，并写入 session_id、branch_name、worktree_path
  - ResetFailed、ResetCompleted：原子清理运行时状态并回退到 pending
  - FailStuckTasks：服务启动时将 in_progress 恢复为 failed，便于清理资源
- 设计要点
  - 使用 SQL WHERE 条件保证并发安全
  - 依赖 JSON 序列化/反序列化为数组

```mermaid
flowchart TD
Start(["Claim 入口"]) --> CheckPending["检查任务是否 pending 且无 session"]
CheckPending --> |否| ReturnFalse["返回 false已被认领"]
CheckPending --> |是| UpdateRow["UPDATE 设置 status=in_progress<br/>写入 session_id/branch/worktree_path"]
UpdateRow --> RowsAffected{"影响行数 > 0 ?"}
RowsAffected --> |是| ReturnTrue["返回 true认领成功"]
RowsAffected --> |否| ReturnFalse
```

图表来源
- [store.go:159-175](file://internal/task/store.go#L159-L175)

章节来源
- [store.go:1-251](file://internal/task/store.go#L1-L251)

### 任务链合并机制
- 概念
  - 链任务共享一个 chainBranch，每个任务在其 worktree 中基于 chainBranch 创建分支，完成后先合并入 chainBranch
  - 当链尾任务完成时，统一推送 chainBranch 并创建单个 PR
  - 独立任务直接创建 PR，不进入链合并流程
- 关键流程
  - 创建任务后根据依赖关系分配 chainBranch
  - 任务完成时：
    - 若为链任务：尝试 mergeChainTask，成功后清理 worktree
    - 若为链尾：异步执行 plan 集成合并与 openChainPR
  - 链合并失败时记录 prError，UI 可重试
- 重试与兜底
  - 提供 /merge 接口手动重试链合并
  - 服务侧在全部任务完成后确保 plan 集成合并

```mermaid
sequenceDiagram
participant T as "任务控制器"
participant S as "任务存储"
participant G as "Git 操作"
participant P as "计划模型"
T->>S : ListByPlan(planID)
T->>T : assignChainBranches(allTasks, plan)
T->>S : Update(保存 chainBranch)
Note over T,G : 任务完成
T->>T : completeTask(t, p)
alt 链任务
T->>T : mergeChainTask(t, p, repoDir)
T->>G : MergeTaskBranch(chainBranch, branchName)
T->>S : Update(清除 prError)
T->>T : isChainTail(t, p)?
alt 是链尾
T->>G : PushBranch(chainBranch)
T->>G : CreatePR(chainBranch, title, body)
end
else 独立任务
T->>G : PushBranch(branchName)
T->>G : CreatePR(branchName, title, body)
end
```

图表来源
- [task_routes.go:112-123](file://internal/server/task_routes.go#L112-L123)
- [task_routes.go:584-713](file://internal/server/task_routes.go#L584-L713)
- [task_routes.go:843-890](file://internal/server/task_routes.go#L843-L890)
- [task_routes.go:1059-1106](file://internal/server/task_routes.go#L1059-L1106)

章节来源
- [task_routes.go:112-123](file://internal/server/task_routes.go#L112-L123)
- [task_routes.go:584-713](file://internal/server/task_routes.go#L584-L713)
- [task_routes.go:843-890](file://internal/server/task_routes.go#L843-L890)
- [task_routes.go:1059-1106](file://internal/server/task_routes.go#L1059-L1106)

### 任务生命周期控制流
- 启动任务
  - 校验任务存在、未被启动、计划已锁定、依赖已完成
  - 创建工作树与分支、创建会话与消息、原子认领任务
  - 后台运行 agent 循环，根据结果自动完成或失败
- 完成任务
  - 仅允许从 in_progress 转 completed
  - 触发链合并或独立 PR 流程，并发布完成事件
- 失败任务
  - 仅允许从 in_progress 转 failed
  - 清理 worktree，发布失败事件
- 重试与重跑
  - 重试：对 failed 任务清理旧分支/工作树，重置状态为 pending，若满足依赖则立即启动
  - 重跑：对 completed 任务执行相同重置与启动流程

```mermaid
sequenceDiagram
participant C as "客户端"
participant R as "路由层"
participant T as "任务控制器"
participant S as "任务存储"
participant G as "Git 操作"
participant B as "事件总线"
C->>R : POST /api/tasks/{taskID}/retry
R->>T : handleRetryTask
T->>T : cleanupTaskGitState(t, repoDir)
T->>S : ResetFailed(id)
T->>T : 校验依赖与计划锁定
T->>T : executeTask(t, p, reasoningMode)
T->>B : Publish("task.retried")
T-->>C : 200 OK
```

图表来源
- [task_routes.go:1157-1275](file://internal/server/task_routes.go#L1157-L1275)
- [store.go:177-202](file://internal/task/store.go#L177-L202)

章节来源
- [task_routes.go:236-456](file://internal/server/task_routes.go#L236-L456)
- [task_routes.go:1009-1057](file://internal/server/task_routes.go#L1009-L1057)
- [task_routes.go:1108-1155](file://internal/server/task_routes.go#L1108-L1155)
- [task_routes.go:1157-1275](file://internal/server/task_routes.go#L1157-L1275)

### 数据库模型与演进
- 初始表结构
  - plan：计划元数据与会话、项目、目录、标题、状态、模型、摘要、时间戳
  - task：任务主键、外键 plan_id、可选 session_id、可选 parent_task_id、标题、描述、工作量、复杂度、状态、依赖 JSON、分支名、PR 信息、顺序索引、时间戳
- 链分支扩展
  - 新增 chain_branch 列，用于链任务共享分支
- 计划集成合并错误
  - 新增 integration_merge_error 列，记录链分支合并到默认分支的错误信息

```mermaid
erDiagram
PLAN {
text id PK
text session_id FK
text project_id
text directory
text title
text status
text model
text compaction_summary
integer time_created
integer time_updated
text integration_merge_error
boolean integration_merge_pending
}
TASK {
text id PK
text plan_id FK
text session_id FK
text parent_task_id FK
text title
text description
text effort
text complexity
text status
text dependencies
text branch_name
text chain_branch
text worktree_path
text pr_url
integer pr_number
text pr_error
integer order_index
integer time_created
integer time_updated
}
PLAN ||--o{ TASK : "拥有"
```

图表来源
- [006_plan_task.sql:1-49](file://internal/db/006_plan_task.sql#L1-L49)
- [015_chain_branch.sql:1-6](file://internal/db/015_chain_branch.sql#L1-L6)
- [033_plan_integration_merge_error.sql:1-6](file://internal/db/033_plan_integration_merge_error.sql#L1-L6)

章节来源
- [006_plan_task.sql:1-49](file://internal/db/006_plan_task.sql#L1-L49)
- [015_chain_branch.sql:1-6](file://internal/db/015_chain_branch.sql#L1-L6)
- [033_plan_integration_merge_error.sql:1-6](file://internal/db/033_plan_integration_merge_error.sql#L1-L6)

## 依赖关系分析
- 组件耦合
  - 控制器依赖任务存储、计划模型、Git 操作与事件总线
  - 存储依赖数据库驱动
- 外部依赖
  - Git 工作树与分支操作
  - GitHub PR 创建与推送
- 潜在环路与风险
  - Git 操作通过互斥锁串行化，避免并发写 .git 目录导致竞争
  - 网络操作（push/PR）设置超时，防止阻塞下游任务自动启动

```mermaid
graph LR
Controller["任务控制器"] --> Store["任务存储"]
Controller --> Plan["计划模型"]
Controller --> Git["Git 操作"]
Controller --> Bus["事件总线"]
Store --> DB["SQLite"]
```

图表来源
- [task_routes.go:1-800](file://internal/server/task_routes.go#L1-L800)
- [store.go:1-251](file://internal/task/store.go#L1-L251)
- [plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

章节来源
- [task_routes.go:1-800](file://internal/server/task_routes.go#L1-L800)
- [store.go:1-251](file://internal/task/store.go#L1-L251)
- [plan.go:1-41](file://internal/plan/plan.go#L1-L41)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 性能与并发特性
- 原子认领与状态更新
  - 使用带条件的 UPDATE 保证并发安全，避免重复启动
- Git 操作串行化
  - 通过互斥锁保护 worktree add/prune/branch 等写操作
- 网络操作超时
  - push/PR 创建限制总时长，避免长时间阻塞
- 自动启动依赖任务
  - 任务完成后扫描 ready 任务并批量启动，提升流水线吞吐

[本节为通用指导，无需特定文件引用]

## 实时监控与进度跟踪
- 事件类型
  - task.created：任务创建完成
  - task.started：任务开始执行
  - task.completed：任务完成
  - task.failed：任务失败
  - task.retried：任务重试/重跑
  - plan.archive.failed：归档计划失败
  - plan.integration_merge.completed：计划集成合并完成
- 订阅方式
  - 通过全局事件总线 SubscribeAll 获取事件流
  - 前端或服务端订阅后渲染任务看板、进度条与通知
- 建议
  - 对事件通道容量与丢弃计数进行监控，避免丢事件
  - 结合 SSE 或 WebSocket 将事件推送到前端

章节来源
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)
- [task_routes.go:112-123](file://internal/server/task_routes.go#L112-L123)
- [task_routes.go:454-456](file://internal/server/task_routes.go#L454-L456)
- [task_routes.go:610-616](file://internal/server/task_routes.go#L610-L616)
- [task_routes.go:1006-1007](file://internal/server/task_routes.go#L1006-L1007)
- [task_routes.go:1272-1274](file://internal/server/task_routes.go#L1272-L1274)

## 错误处理策略
- 启动阶段失败
  - 在工作树/会话创建失败时，清理资源并将任务标记为失败
- 执行阶段失败
  - 捕获 panic、超时与错误，自动标记失败并清理 worktree
- 链合并失败
  - 记录 prError 前缀“chain merge failed:”，保留分支与 worktree 以便修复
  - 提供 /merge 接口重试链合并
- 计划集成合并失败
  - 记录 plan.integrationMergeError，提供 /plans/{planID}/integration/retry 重试
- 状态机校验
  - 更新任务状态时严格校验当前状态与目标状态的合法性

章节来源
- [task_routes.go:966-1007](file://internal/server/task_routes.go#L966-L1007)
- [task_routes.go:1059-1106](file://internal/server/task_routes.go#L1059-L1106)
- [task_routes.go:143-234](file://internal/server/task_routes.go#L143-L234)

## 最佳实践
- 任务拆分与依赖建模
  - 合理划分任务粒度，明确依赖关系，避免长链过深
- 链任务与独立任务的选择
  - 强依赖连续修改的场景优先使用链任务，减少多次 PR 成本
- 重试与重跑
  - 失败任务先修复问题再重试；需要全新环境时使用重跑
- 监控与告警
  - 订阅任务事件，建立看板与告警；关注事件丢弃计数
- 资源清理
  - 失败与取消场景下确保 worktree 与分支清理，避免磁盘占用

[本节为通用指导，无需特定文件引用]

## 常见问题排查
- 任务无法启动
  - 检查计划是否锁定、依赖是否全部完成、是否已被其他 goroutine 认领
- 链合并失败
  - 查看 prError 详情，定位冲突文件；修复后使用 /merge 重试
- 计划集成合并失败
  - 查看 plan.integrationMergeError；使用 /plans/{planID}/integration/retry 重试
- 事件丢失
  - 检查事件通道容量与消费者消费速度，必要时扩容或降级
- 资源残留
  - 检查 worktree 与分支是否存在；必要时手动清理并重启服务以恢复卡住任务

章节来源
- [task_routes.go:236-285](file://internal/server/task_routes.go#L236-L285)
- [task_routes.go:648-713](file://internal/server/task_routes.go#L648-L713)
- [task_routes.go:727-772](file://internal/server/task_routes.go#L727-L772)
- [bus.go:1-71](file://internal/bus/bus.go#L1-L71)

## 结论
任务管理 API 提供了完整的任务生命周期管理能力，并通过链合并机制与事件总线实现了高内聚、低耦合的流水线式执行。借助原子操作、互斥锁与超时控制，系统在并发与稳定性方面具备良好保障。建议在生产环境中配合完善的监控与告警体系，持续优化任务拆分与依赖建模，以获得更高的交付效率与更低的维护成本。