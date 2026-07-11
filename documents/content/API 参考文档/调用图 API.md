# 调用图 API

<cite>
**本文引用的文件**
- [internal/server/callgraph_routes.go](file://internal/server/callgraph_routes.go)
- [internal/server/callgraph_build.go](file://internal/server/callgraph_build.go)
- [internal/callgraph/types.go](file://internal/callgraph/types.go)
- [internal/callgraph/builder.go](file://internal/callgraph/builder.go)
- [internal/callgraph/store.go](file://internal/callgraph/store.go)
- [internal/callgraph/extract.go](file://internal/callgraph/extract.go)
- [internal/callgraph/scanner.go](file://internal/callgraph/scanner.go)
- [internal/callgraph/sync.go](file://internal/callgraph/sync.go)
- [internal/db/019_callgraph.sql](file://internal/db/019_callgraph.sql)
- [internal/db/020_callgraph_config.sql](file://internal/db/020_callgraph_config.sql)
- [internal/db/021_callgraph_agent_config.sql](file://internal/db/021_callgraph_agent_config.sql)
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
10. [附录](#附录)

## 简介
本文件面向“调用图”功能的后端 API，覆盖以下能力：
- 构建与增量同步：全量构建、单文件增量更新、构建状态监控
- 查询与搜索：节点列表、节点详情（含调用方与被调用方）、边关系、全文检索
- 模型配置：为工作区设置调用图相关模型偏好
- 可视化数据格式：统一响应体定义，便于前端渲染
- 配置与调优：扫描范围、语言过滤、批量写入、深度限制等

## 项目结构
调用图功能由三层组成：
- HTTP 路由层：暴露 REST 接口，负责参数校验、权限与工作区解析、结果序列化
- 业务编排层：启动后台构建任务、进度上报、事件广播
- 存储与分析层：静态分析提取符号与引用、持久化到数据库、提供查询与搜索

```mermaid
graph TB
Client["客户端"] --> Routes["HTTP 路由<br/>callgraph_routes.go"]
Routes --> BuildCtrl["构建控制<br/>callgraph_build.go"]
BuildCtrl --> Builder["构建器<br/>builder.go"]
Builder --> Extract["提取器<br/>extract.go"]
Builder --> Store["存储层<br/>store.go"]
Store --> DB["SQLite 表<br/>019_callgraph.sql"]
Routes --> Store
```

图表来源
- [internal/server/callgraph_routes.go:1-325](file://internal/server/callgraph_routes.go#L1-L325)
- [internal/server/callgraph_build.go:1-177](file://internal/server/callgraph_build.go#L1-L177)
- [internal/callgraph/builder.go:1-315](file://internal/callgraph/builder.go#L1-L315)
- [internal/callgraph/extract.go:1-162](file://internal/callgraph/extract.go#L1-L162)
- [internal/callgraph/store.go:1-453](file://internal/callgraph/store.go#L1-L453)
- [internal/db/019_callgraph.sql:1-37](file://internal/db/019_callgraph.sql#L1-L37)

章节来源
- [internal/server/callgraph_routes.go:1-325](file://internal/server/callgraph_routes.go#L1-L325)
- [internal/server/callgraph_build.go:1-177](file://internal/server/callgraph_build.go#L1-L177)
- [internal/callgraph/builder.go:1-315](file://internal/callgraph/builder.go#L1-L315)
- [internal/callgraph/extract.go:1-162](file://internal/callgraph/extract.go#L1-L162)
- [internal/callgraph/store.go:1-453](file://internal/callgraph/store.go#L1-L453)
- [internal/db/019_callgraph.sql:1-37](file://internal/db/019_callgraph.sql#L1-L37)

## 核心组件
- 类型与常量
  - 节点种类 NodeKind、边类型 CallType、节点 CallNode、边 CallEdge、查询结果 CalleeOfResult/CallerOfResult
- 构建器 Builder
  - 收集源文件、解析符号与引用、去重建边、批量写入
- 存储层 Store
  - 节点增删改查、边批量插入、调用者/被调用者查询、可达性分析、模糊搜索、统计
- 提取器 Extract
  - 基于 Tree-sitter 的语法树解析，按语言分发到具体提取逻辑
- 扫描器 Scanner
  - 遍历目录、跳过无关目录与文件、识别可解析语言
- 同步器 Sync
  - 单文件增量重建，保持跨文件边稳定

章节来源
- [internal/callgraph/types.go:1-119](file://internal/callgraph/types.go#L1-L119)
- [internal/callgraph/builder.go:1-315](file://internal/callgraph/builder.go#L1-L315)
- [internal/callgraph/store.go:1-453](file://internal/callgraph/store.go#L1-L453)
- [internal/callgraph/extract.go:1-162](file://internal/callgraph/extract.go#L1-L162)
- [internal/callgraph/scanner.go:1-73](file://internal/callgraph/scanner.go#L1-L73)
- [internal/callgraph/sync.go:1-30](file://internal/callgraph/sync.go#L1-L30)

## 架构总览
调用图从源码到可视化的端到端流程如下：

```mermaid
sequenceDiagram
participant C as "客户端"
participant R as "路由层<br/>callgraph_routes.go"
participant B as "构建控制<br/>callgraph_build.go"
participant G as "构建器<br/>builder.go"
participant X as "提取器<br/>extract.go"
participant S as "存储层<br/>store.go"
participant D as "数据库<br/>019_callgraph.sql"
C->>R : "POST /api/callgraph/build"
R->>B : "StartCallGraphBuild(dir, rebuild)"
B->>G : "Run(ctx)"
G->>X : "ExtractFile(每个源文件)"
X-->>G : "符号定义与引用"
G->>S : "UpsertNode/AddEdgesBatch"
S->>D : "INSERT/ON CONFLICT"
B-->>C : "202 Accepted"
C->>R : "GET /api/callgraph/build/status"
R-->>C : "{running,directory}"
C->>R : "GET /api/callgraph/nodes|edges|search|detail/ : id"
R->>S : "ListNodes/ListEdges/SearchNodes/CalleesOf/CallersOf"
S->>D : "SELECT ..."
S-->>R : "结构化结果"
R-->>C : "JSON 响应"
```

图表来源
- [internal/server/callgraph_routes.go:59-115](file://internal/server/callgraph_routes.go#L59-L115)
- [internal/server/callgraph_build.go:12-101](file://internal/server/callgraph_build.go#L12-L101)
- [internal/callgraph/builder.go:37-77](file://internal/callgraph/builder.go#L37-L77)
- [internal/callgraph/extract.go:42-89](file://internal/callgraph/extract.go#L42-L89)
- [internal/callgraph/store.go:210-243](file://internal/callgraph/store.go#L210-L243)
- [internal/db/019_callgraph.sql:1-37](file://internal/db/019_callgraph.sql#L1-L37)

## 详细组件分析

### HTTP 路由与响应模型
- 模型配置
  - GET /api/callgraph/model：获取当前工作区的模型配置
  - POST /api/callgraph/model：设置模型（支持 directory 指定工作区）
- 构建管理
  - GET /api/callgraph/build/status：返回是否正在构建及目标目录
  - POST /api/callgraph/build：触发构建，支持 rebuild 标志；若已有任务运行则返回 alreadyRunning
- 查询与搜索
  - GET /api/callgraph/stats：返回节点与边的数量
  - GET /api/callgraph/nodes?package=&kind=：列出节点，支持包与种类过滤
  - GET /api/callgraph/edges：列出所有边
  - GET /api/callgraph/detail/:nodeID：节点详情，包含调用者与调用目标摘要
  - GET /api/callgraph/search?q=：在 symbol/doc/signature 中模糊匹配
- 响应体
  - CallNodeResponse、CallEdgeResponse、CallNodeSummary、CallNodeDetailResponse

```mermaid
classDiagram
class CallNodeResponse {
+int64 id
+string directory
+string package
+string symbol
+string filePath
+int line
+string kind
+string signature
+string doc
}
class CallEdgeResponse {
+int64 id
+int64 callerId
+int64 calleeId
+string callType
}
class CallNodeSummary {
+int64 id
+string package
+string symbol
+string filePath
+int line
+string kind
+string doc
+string callType
}
class CallNodeDetailResponse {
+CallNodeResponse node
+CallNodeSummary[] callees
+CallNodeSummary[] callers
}
```

图表来源
- [internal/server/callgraph_routes.go:276-325](file://internal/server/callgraph_routes.go#L276-L325)

章节来源
- [internal/server/callgraph_routes.go:14-55](file://internal/server/callgraph_routes.go#L14-L55)
- [internal/server/callgraph_routes.go:59-115](file://internal/server/callgraph_routes.go#L59-L115)
- [internal/server/callgraph_routes.go:119-272](file://internal/server/callgraph_routes.go#L119-L272)
- [internal/server/callgraph_routes.go:276-325](file://internal/server/callgraph_routes.go#L276-L325)

### 构建与状态监控
- 入口
  - StartCallGraphBuild：确保并发安全，标记 running/directory，后台 goroutine 执行
  - runCallGraphBuild：优先走语义构建（如可用），否则使用传统 Builder.Run
  - EnsureCallGraphBuilt：首次访问时自动补建（当节点数为空且启用）
- 状态查询
  - handleCallGraphBuildStatus：返回 running 与 directory
- 构建结果
  - 通过日志与可选事件总线发布完成事件

```mermaid
flowchart TD
Start(["请求构建"]) --> CheckRunning{"是否已有构建?"}
CheckRunning --> |是| ReturnAlready["返回 alreadyRunning"]
CheckRunning --> |否| Launch["后台启动构建"]
Launch --> Mode{"是否启用语义构建?"}
Mode --> |是| Semantic["Semantic.Build(...)"]
Mode --> |否| Legacy["Builder.Run(...)"]
Semantic --> Done["清理并广播完成事件"]
Legacy --> Done
Done --> End(["结束"])
```

图表来源
- [internal/server/callgraph_build.go:12-101](file://internal/server/callgraph_build.go#L12-L101)
- [internal/server/callgraph_build.go:128-177](file://internal/server/callgraph_build.go#L128-L177)
- [internal/server/callgraph_routes.go:59-115](file://internal/server/callgraph_routes.go#L59-L115)

章节来源
- [internal/server/callgraph_build.go:12-101](file://internal/server/callgraph_build.go#L12-L101)
- [internal/server/callgraph_build.go:103-177](file://internal/server/callgraph_build.go#L103-L177)
- [internal/server/callgraph_routes.go:59-115](file://internal/server/callgraph_routes.go#L59-L115)

### 节点与边操作（Store）
- 节点
  - UpsertNode：按 (directory, package, symbol) 唯一键去重更新
  - GetNode/GetNodeBySymbol：按 ID 或三元组定位
  - ListNodesByDirectory：支持 package/kind 过滤
  - DeleteNode/DeleteNodesByFile/DeleteNodesByDirectory：级联删除边
- 边
  - AddEdge/AddEdgesBatch：按 (directory, caller_id, callee_id, call_type) 唯一键去重
- 查询
  - CalleesOf/CallersOf：返回边信息+对方节点
  - ReachableFrom：BFS 可达性分析，默认最大深度 20
  - SearchNodes：对 symbol/doc/signature 进行大小写不敏感 LIKE 匹配，按精确度排序
  - Stats：统计节点与边数量

```mermaid
flowchart TD
A["SearchNodes(directory, query, limit)"] --> P["构造 pattern = %query%"]
P --> Q["SQL: WHERE directory=? AND (LOWER(symbol) LIKE ? OR LOWER(doc) LIKE ? OR LOWER(signature) LIKE ?)"]
Q --> O["ORDER BY 精确匹配优先, 然后 package,symbol"]
O --> L["LIMIT limit"]
L --> R["返回 []CallNode"]
```

图表来源
- [internal/callgraph/store.go:347-380](file://internal/callgraph/store.go#L347-L380)

章节来源
- [internal/callgraph/store.go:24-188](file://internal/callgraph/store.go#L24-L188)
- [internal/callgraph/store.go:190-340](file://internal/callgraph/store.go#L190-L340)
- [internal/callgraph/store.go:341-416](file://internal/callgraph/store.go#L341-L416)

### 构建器与提取器
- 构建器 Builder
  - Run：CollectSourceFiles -> 逐个 ExtractFile -> ingestFiles
  - ingestFiles：先 UpsertNode，再根据引用解析目标并 addEdge，最后 AddEdgesBatch
  - SyncFile：单文件增量重建，保留未变更符号的 ID，避免跨文件边断裂
- 提取器 Extract
  - ExtractFile：按语言分发到具体提取函数，生成 SymbolDef/SymbolRef
  - packageName：Go 包名解析，其他语言回退为路径片段
  - callTypeFromReference：reference.call -> direct，其余 -> uses
- 扫描器 Scanner
  - CollectSourceFiles：跳过 node_modules/vendor/.git 等目录
  - IsSourceFile：排除 .min.js/.min.css、lock 文件、测试文件等

```mermaid
classDiagram
class Builder {
+Run(ctx) *BuildResult
+IngestFiles(extracted) *BuildResult
-ingestFiles(extracted) *BuildResult
}
class Store {
+UpsertNode(n) *CallNode
+AddEdgesBatch(edges) error
+CalleesOf(id) []CalleeOfResult
+CallersOf(id) []CallerOfResult
+ReachableFrom(id,maxDepth) []CallNode
+SearchNodes(dir,query,limit) []CallNode
+Stats(dir) (nodes,edges,error)
}
class Extractor {
+ExtractFile(absPath,root) *FileSymbols
}
class Scanner {
+CollectSourceFiles(root) []string
+IsSourceFile(path) bool
}
Builder --> Store : "读写"
Builder --> Extractor : "解析"
Builder --> Scanner : "发现源文件"
```

图表来源
- [internal/callgraph/builder.go:25-77](file://internal/callgraph/builder.go#L25-L77)
- [internal/callgraph/builder.go:152-233](file://internal/callgraph/builder.go#L152-L233)
- [internal/callgraph/extract.go:42-89](file://internal/callgraph/extract.go#L42-L89)
- [internal/callgraph/scanner.go:24-73](file://internal/callgraph/scanner.go#L24-L73)
- [internal/callgraph/store.go:24-188](file://internal/callgraph/store.go#L24-L188)

章节来源
- [internal/callgraph/builder.go:1-315](file://internal/callgraph/builder.go#L1-L315)
- [internal/callgraph/extract.go:1-162](file://internal/callgraph/extract.go#L1-L162)
- [internal/callgraph/scanner.go:1-73](file://internal/callgraph/scanner.go#L1-L73)

### 数据库模式
- 表
  - call_node：节点主键自增，(directory, package, symbol) 唯一
  - call_edge：(directory, caller_id, callee_id, call_type) 唯一，外键级联删除
- 索引
  - 针对 directory、package、kind、caller_id、callee_id 建立索引以优化查询

章节来源
- [internal/db/019_callgraph.sql:1-37](file://internal/db/019_callgraph.sql#L1-L37)

### 模型配置
- 表
  - callgraph_config：按 directory 记录 model 字段
- API
  - GET/POST /api/callgraph/model：读取/设置模型

章节来源
- [internal/db/020_callgraph_config.sql:1-9](file://internal/db/020_callgraph_config.sql#L1-L9)
- [internal/server/callgraph_routes.go:14-55](file://internal/server/callgraph_routes.go#L14-L55)

## 依赖分析
- 组件耦合
  - 路由层仅依赖 Store 与响应模型，职责清晰
  - 构建控制层协调 Builder 与可选的语义构建，并通过事件总线通知
  - 构建器强依赖 Store 与 Extract/Scanner
- 外部依赖
  - SQLite（通过 db.DB）
  - Tree-sitter 语法库（gotreesitter）

```mermaid
graph LR
Routes["routes.go"] --> Store["store.go"]
Routes --> BuildCtrl["callgraph_build.go"]
BuildCtrl --> Builder["builder.go"]
Builder --> Extract["extract.go"]
Builder --> Scanner["scanner.go"]
Store --> DB["019_callgraph.sql"]
```

图表来源
- [internal/server/callgraph_routes.go:1-325](file://internal/server/callgraph_routes.go#L1-L325)
- [internal/server/callgraph_build.go:1-177](file://internal/server/callgraph_build.go#L1-L177)
- [internal/callgraph/builder.go:1-315](file://internal/callgraph/builder.go#L1-L315)
- [internal/callgraph/extract.go:1-162](file://internal/callgraph/extract.go#L1-L162)
- [internal/callgraph/scanner.go:1-73](file://internal/callgraph/scanner.go#L1-L73)
- [internal/callgraph/store.go:1-453](file://internal/callgraph/store.go#L1-L453)
- [internal/db/019_callgraph.sql:1-37](file://internal/db/019_callgraph.sql#L1-L37)

## 性能考虑
- 构建阶段
  - 批量写入：边采用事务内预编译语句批量插入，减少锁竞争与往返开销
  - 去重策略：边与节点均基于唯一键去重，避免重复计算
  - 源文件过滤：跳过大型无关目录与文件，降低 I/O 与解析成本
- 查询阶段
  - 索引利用：directory/package/kind/caller/callee 索引加速筛选与关联
  - 搜索限制：SearchNodes 默认 limit=50，可按需调整
  - 可达性分析：ReachableFrom 默认最大深度 20，防止爆炸式展开
- 增量更新
  - 单文件重建：SyncFile 保留未变符号 ID，避免跨文件边重建
- 建议
  - 大仓库建议分模块构建或按需刷新
  - 高频搜索场景可对常用关键词做缓存（应用层）
  - 合理设置 limit/maxDepth 平衡实时性与资源占用

[本节为通用指导，无需代码来源]

## 故障排查指南
- 构建失败
  - 检查日志中的错误与警告，关注 extract 失败的文件路径
  - 确认目录权限与磁盘空间
- 边缺失或断裂
  - 确认是否使用了单文件增量重建；必要时执行全量重建
  - 检查是否存在未解析的引用（resolveCallTarget 回退逻辑）
- 搜索结果不准确
  - 确认 query 大小写与通配符行为；注意 LIKE 的性能与索引命中
- 并发冲突
  - 构建互斥已内置，再次触发会返回 alreadyRunning；等待或传入 rebuild=true 强制重建

章节来源
- [internal/server/callgraph_build.go:39-101](file://internal/server/callgraph_build.go#L39-L101)
- [internal/callgraph/builder.go:51-77](file://internal/callgraph/builder.go#L51-L77)
- [internal/callgraph/builder.go:265-300](file://internal/callgraph/builder.go#L265-L300)
- [internal/callgraph/store.go:210-243](file://internal/callgraph/store.go#L210-L243)

## 结论
调用图 API 提供了从源码到可视化的完整链路：稳定的构建流程、高效的存储与查询、灵活的搜索与配置。通过合理的过滤、批量写入与索引设计，可在大规模工程中保持良好性能。结合前端可视化组件，可实现交互式代码导航与影响面分析。

[本节为总结，无需代码来源]

## 附录

### API 清单与说明
- 模型配置
  - GET /api/callgraph/model
    - 响应：{model: string}
  - POST /api/callgraph/model
    - 请求体：{directory?: string, model: string}
    - 响应：{model: string}
- 构建管理
  - GET /api/callgraph/build/status
    - 响应：{running: boolean, directory: string}
  - POST /api/callgraph/build
    - 请求体：{directory?: string, rebuild?: boolean}
    - 响应：202 {running: boolean, directory: string} 或 {alreadyRunning: true}
- 查询与搜索
  - GET /api/callgraph/stats
    - 响应：{nodes: number, edges: number}
  - GET /api/callgraph/nodes?package=&kind=
    - 响应：CallNodeResponse[]
  - GET /api/callgraph/edges
    - 响应：CallEdgeResponse[]
  - GET /api/callgraph/detail/:nodeID
    - 响应：CallNodeDetailResponse
  - GET /api/callgraph/search?q=
    - 响应：CallNodeResponse[]

章节来源
- [internal/server/callgraph_routes.go:14-55](file://internal/server/callgraph_routes.go#L14-L55)
- [internal/server/callgraph_routes.go:59-115](file://internal/server/callgraph_routes.go#L59-L115)
- [internal/server/callgraph_routes.go:119-272](file://internal/server/callgraph_routes.go#L119-L272)
- [internal/server/callgraph_routes.go:276-325](file://internal/server/callgraph_routes.go#L276-L325)

### 数据类型与枚举
- 节点种类 NodeKind
  - function/method/constructor/init/type/interface/enum/const/variable/module/macro
- 边类型 CallType
  - direct/dynamic/interface/callback/async/implements/extends/overrides/instantiates/contains/aliases/imports/uses/reads/writes/decorates/throws

章节来源
- [internal/callgraph/types.go:8-72](file://internal/callgraph/types.go#L8-L72)

### 可视化数据格式
- 节点
  - id/directory/package/symbol/filePath/line/kind/signature/doc
- 边
  - id/callerId/calleeId/callType
- 详情
  - node + callees[] + callers[]，其中每条摘要包含 id/package/symbol/filePath/line/kind/doc/callType

章节来源
- [internal/server/callgraph_routes.go:276-325](file://internal/server/callgraph_routes.go#L276-L325)

### 集成示例（概念流程）
- 前端页面加载后：
  - 调用 /api/callgraph/build/status 检查是否已有构建
  - 若无构建或需要刷新，调用 /api/callgraph/build 触发构建
  - 轮询 /api/callgraph/build/status 直至 running=false
  - 拉取 /api/callgraph/nodes 与 /api/callgraph/edges 渲染图
  - 点击节点后调用 /api/callgraph/detail/:id 展示上下文
  - 使用 /api/callgraph/search?q= 实现快速定位

[本节为概念流程，无需代码来源]