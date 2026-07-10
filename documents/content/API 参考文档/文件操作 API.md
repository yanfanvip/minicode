# 文件操作 API

<cite>
**本文引用的文件**
- [internal/server/files_routes.go](file://internal/server/files_routes.go)
- [internal/server/routes.go](file://internal/server/routes.go)
- [internal/files/list.go](file://internal/files/list.go)
- [internal/files/stat.go](file://internal/files/stat.go)
- [internal/files/read.go](file://internal/files/read.go)
- [internal/files/search.go](file://internal/files/search.go)
- [internal/files/path.go](file://internal/files/path.go)
- [internal/files/types.go](file://internal/files/types.go)
- [internal/files/skip.go](file://internal/files/skip.go)
- [internal/files/language.go](file://internal/files/language.go)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与容量限制](#性能与容量限制)
8. [路径安全与权限](#路径安全与权限)
9. [最佳实践与优化建议](#最佳实践与优化建议)
10. [故障排查指南](#故障排查指南)
11. [结论](#结论)

## 简介
本文件操作 API 提供只读的文件浏览能力，包括：
- 目录枚举：列出工作区下指定路径的即时子项
- 文件统计：获取文件大小、修改时间、是否二进制、是否需要确认预览等元信息
- 内容读取：按行分页读取文本文件内容，支持语言识别与大文件保护
- 文件搜索：基于文件名（不区分大小写）在工作区内进行快速检索

API 设计遵循“最小暴露”原则，仅允许读取与浏览，不提供写入或执行能力。所有路径访问均经过严格的安全校验，防止路径穿越与越权访问。

## 项目结构
文件相关功能由服务端路由层与内部文件处理模块组成：
- 路由层负责解析请求参数、调用业务逻辑并返回 JSON 响应
- 文件处理模块实现路径解析、目录遍历、文件检测、内容读取与搜索等核心逻辑

```mermaid
graph TB
Client["客户端"] --> HTTP["HTTP 服务器<br/>/api/files/*"]
HTTP --> Routes["文件路由处理器<br/>files_routes.go"]
Routes --> List["目录枚举<br/>list.go"]
Routes --> Stat["文件统计<br/>stat.go"]
Routes --> Read["内容读取<br/>read.go"]
Routes --> Search["文件搜索<br/>search.go"]
List --> Path["路径解析与安全<br/>path.go"]
Stat --> Path
Read --> Path
Search --> Skip["跳过目录规则<br/>skip.go"]
Read --> Lang["语言识别<br/>language.go"]
```

图示来源
- [internal/server/routes.go:164-170](file://internal/server/routes.go#L164-L170)
- [internal/server/files_routes.go:10-84](file://internal/server/files_routes.go#L10-L84)
- [internal/files/list.go:9-60](file://internal/files/list.go#L9-L60)
- [internal/files/stat.go:21-56](file://internal/files/stat.go#L21-L56)
- [internal/files/read.go:9-86](file://internal/files/read.go#L9-L86)
- [internal/files/search.go:12-69](file://internal/files/search.go#L12-L69)
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)
- [internal/files/skip.go:3-27](file://internal/files/skip.go#L3-L27)
- [internal/files/language.go:49-60](file://internal/files/language.go#L49-L60)

章节来源
- [internal/server/routes.go:164-170](file://internal/server/routes.go#L164-L170)
- [internal/server/files_routes.go:10-84](file://internal/server/files_routes.go#L10-L84)

## 核心组件
- 目录枚举：返回指定路径下的直接子项，包含名称、相对路径、是否为目录、大小（文件）、是否可展开（目录）等信息
- 文件统计：轻量级元数据查询，无需读取完整文件；自动检测二进制文件，并根据大小决定是否需用户确认预览
- 内容读取：按行分页读取文本文件，支持 offset/limit 控制返回范围；大文件与二进制文件有专门处理策略
- 文件搜索：基于文件名模糊匹配，忽略大小写，默认限制结果数量，避免全量扫描带来的性能问题
- 路径安全：统一的路径解析与校验，拒绝路径穿越与符号链接逃逸
- 语言识别：根据扩展名推断语法高亮语言标识，便于前端渲染

章节来源
- [internal/files/list.go:9-60](file://internal/files/list.go#L9-L60)
- [internal/files/stat.go:11-56](file://internal/files/stat.go#L11-L56)
- [internal/files/read.go:9-86](file://internal/files/read.go#L9-L86)
- [internal/files/search.go:12-69](file://internal/files/search.go#L12-L69)
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)
- [internal/files/types.go:3-35](file://internal/files/types.go#L3-L35)
- [internal/files/skip.go:3-27](file://internal/files/skip.go#L3-L27)
- [internal/files/language.go:49-60](file://internal/files/language.go#L49-L60)

## 架构总览
以下序列图展示典型请求从客户端到后端处理的流程，以“获取文件内容”为例：

```mermaid
sequenceDiagram
participant C as "客户端"
participant S as "HTTP 服务器"
participant R as "文件路由处理器"
participant F as "文件处理模块"
participant FS as "文件系统"
C->>S : GET /api/files/content?path=...&offset=...&limit=...&confirm=...
S->>R : 分发到 handleGetFileContent
R->>F : ReadContent(workspaceRoot, relPath, offset, limit, confirmed)
F->>FS : Stat(绝对路径)
FS-->>F : 文件信息
alt 超过最大可读大小
F-->>R : Content{tooLarge=true}
else 二进制文件
F-->>R : Content{binary=true}
else 需要确认预览
F-->>R : Content{needsConfirm=true}
else 正常文本
F->>FS : ReadFile(绝对路径)
FS-->>F : 字节数据
F-->>R : Content{content, totalLines, truncated, ...}
end
R-->>C : JSON 响应
```

图示来源
- [internal/server/files_routes.go:38-66](file://internal/server/files_routes.go#L38-L66)
- [internal/files/read.go:9-86](file://internal/files/read.go#L9-L86)
- [internal/files/stat.go:58-72](file://internal/files/stat.go#L58-L72)

## 详细组件分析

### 目录枚举接口
- 端点：GET /api/files/entries
- 参数：
  - path：可选，目标相对路径（空表示工作区根）
- 行为：
  - 解析并校验路径，确保在 workspace 内
  - 检查目标为目录
  - 读取即时子项，排序规则：目录优先，其次按名称字母序
  - 对目录标记 expandable=false 若属于不可展开目录集合
  - 对文件返回 size（来自 DirEntry.Info）
- 错误：
  - 路径无效或不在工作区内
  - 目标不是目录
  - 系统 IO 错误

章节来源
- [internal/server/files_routes.go:10-20](file://internal/server/files_routes.go#L10-L20)
- [internal/files/list.go:9-60](file://internal/files/list.go#L9-L60)
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)
- [internal/files/skip.go:3-27](file://internal/files/skip.go#L3-L27)

### 文件统计接口
- 端点：GET /api/files/stat
- 参数：
  - path：必填，目标相对路径
- 行为：
  - 解析并校验路径
  - 检查目标为文件
  - 返回 size、modTime、binary、needsConfirm、tooLarge
  - 通过采样前若干字节判断二进制文件
- 错误：
  - 路径无效或不在工作区内
  - 目标是目录
  - 系统 IO 错误

章节来源
- [internal/server/files_routes.go:22-36](file://internal/server/files_routes.go#L22-L36)
- [internal/files/stat.go:21-56](file://internal/files/stat.go#L21-L56)
- [internal/files/stat.go:58-97](file://internal/files/stat.go#L58-L97)
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)

### 文件内容读取接口
- 端点：GET /api/files/content
- 参数：
  - path：必填，目标相对路径
  - offset：可选，起始行索引（从 0 开始），负数视为 0
  - limit：可选，返回行数上限，0 表示尽可能返回（受 MaxReadBytes 限制）
  - confirm：可选，true/1 表示已确认预览大文件
- 行为：
  - 解析并校验路径
  - 检查目标为文件
  - 若 size > MaxReadBytes：返回 tooLarge=true，同时尝试检测 binary
  - 若为二进制：返回 binary=true，不返回 content
  - 若 size > ConfirmPreviewBytes 且未确认：返回 needsConfirm=true
  - 否则读取文件并按行分割，计算 totalLines，按 offset/limit 切片返回 content，必要时标记 truncated
  - 根据路径推断 language
- 错误：
  - 路径无效或不在工作区内
  - 目标是目录
  - 系统 IO 错误

章节来源
- [internal/server/files_routes.go:38-66](file://internal/server/files_routes.go#L38-L66)
- [internal/files/read.go:9-86](file://internal/files/read.go#L9-L86)
- [internal/files/types.go:3-35](file://internal/files/types.go#L3-L35)
- [internal/files/language.go:49-60](file://internal/files/language.go#L49-L60)

### 文件搜索接口
- 端点：GET /api/files/search
- 参数：
  - q：必填，搜索关键词（文件名包含匹配，不区分大小写）
  - limit：可选，结果数量上限，默认 50
- 行为：
  - 清理并规范化 workspaceRoot
  - 使用 WalkDir 遍历工作区，跳过不可展开目录
  - 对每个文件比较其小写名称是否包含小写关键词
  - 记录相对路径（统一斜杠）、size、expandable=false
  - 达到 limit 时提前终止遍历
- 错误：
  - 未提供搜索关键词
  - 遍历过程中发生系统错误

章节来源
- [internal/server/files_routes.go:68-84](file://internal/server/files_routes.go#L68-L84)
- [internal/files/search.go:12-69](file://internal/files/search.go#L12-L69)
- [internal/files/skip.go:3-27](file://internal/files/skip.go#L3-L27)

### 路径安全与解析
- 统一入口：ResolveWorkspacePath
- 关键规则：
  - 规范化 workspaceRoot 与 relPath，去除首尾斜杠，统一斜杠方向
  - 禁止显式 .. 片段
  - 拼接后计算相对根路径，拒绝超出工作区的结果
  - 通过 EvalSymlinks 解析真实路径，再次校验是否逃逸工作区
- 输出：
  - 绝对路径用于系统 IO
  - 标准化相对路径用于返回给前端

章节来源
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)
- [internal/files/path.go:54-72](file://internal/files/path.go#L54-L72)

### 数据结构与常量
- Entry：目录/文件条目，包含 name、path、isDir、size、expandable
- Content：分页内容结果，包含 path、language、content、totalLines、offset、limit、truncated、binary、size、modTime、tooLarge、needsConfirm
- 常量：
  - ConfirmPreviewBytes：触发确认预览的大小阈值
  - MaxReadBytes：单次读取的最大文件大小
  - DefaultLineLimit：默认行限制（当前代码中未强制使用）

章节来源
- [internal/files/types.go:3-35](file://internal/files/types.go#L3-L35)

## 依赖关系分析
- 路由层依赖文件处理模块，文件处理模块依赖操作系统文件系统
- 路径解析是各接口的共同前置步骤，保证一致性与安全性
- 搜索与列表会用到“不可展开目录”规则，减少无关目录的遍历开销
- 语言识别仅用于内容读取时的元数据标注，不影响读取逻辑

```mermaid
graph LR
Routes["routes.go<br/>注册 /api/files/*"] --> FilesRoutes["files_routes.go<br/>具体处理器"]
FilesRoutes --> List["list.go"]
FilesRoutes --> Stat["stat.go"]
FilesRoutes --> Read["read.go"]
FilesRoutes --> Search["search.go"]
List --> Path["path.go"]
Stat --> Path
Read --> Path
Search --> Skip["skip.go"]
Read --> Lang["language.go"]
```

图示来源
- [internal/server/routes.go:164-170](file://internal/server/routes.go#L164-L170)
- [internal/server/files_routes.go:10-84](file://internal/server/files_routes.go#L10-L84)
- [internal/files/list.go:9-60](file://internal/files/list.go#L9-L60)
- [internal/files/stat.go:21-56](file://internal/files/stat.go#L21-L56)
- [internal/files/read.go:9-86](file://internal/files/read.go#L9-L86)
- [internal/files/search.go:12-69](file://internal/files/search.go#L12-L69)
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)
- [internal/files/skip.go:3-27](file://internal/files/skip.go#L3-L27)
- [internal/files/language.go:49-60](file://internal/files/language.go#L49-L60)

## 性能与容量限制
- 大文件保护
  - 超过 MaxReadBytes 的文件不会返回内容，仅返回 tooLarge 标志
  - 超过 ConfirmPreviewBytes 但未超 MaxReadBytes 的文件，在未确认时仅返回 needsConfirm 标志
- 二进制检测
  - 通过读取前若干字节并进行零字节与非打印字符比例判定，避免误判大文件
- 分页读取
  - 按行分割并依据 offset/limit 切片，减少内存占用与传输体积
- 搜索限制
  - 默认 limit=50，达到上限即停止遍历，降低全量扫描成本
- 目录跳过
  - 常见大型或生成目录被标记为不可展开，避免无意义递归

章节来源
- [internal/files/types.go:3-10](file://internal/files/types.go#L3-L10)
- [internal/files/read.go:34-52](file://internal/files/read.go#L34-L52)
- [internal/files/stat.go:58-97](file://internal/files/stat.go#L58-L97)
- [internal/files/search.go:12-69](file://internal/files/search.go#L12-L69)
- [internal/files/skip.go:3-27](file://internal/files/skip.go#L3-L27)

## 路径安全与权限
- 路径穿越防护
  - 显式拒绝包含 .. 的相对路径片段
  - 拼接后计算相对根路径，拒绝任何逃逸工作区的结果
- 符号链接逃逸防护
  - 通过解析真实路径再次校验，确保最终访问仍在工作区内
- 只读约束
  - 所有接口均为只读，不涉及写入或执行

章节来源
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)
- [internal/files/path.go:54-72](file://internal/files/path.go#L54-L72)

## 最佳实践与优化建议
- 前端交互
  - 先调用 stat 接口获取 needsConfirm 与 tooLarge，再决定是否请求 content
  - 使用 offset/limit 分页加载，避免一次性拉取大量内容
  - 对 large file 提示用户确认后再请求内容
- 搜索体验
  - 将 q 输入去空白并实时过滤，结合 debounce 减少请求频率
  - 合理设置 limit，避免过多结果导致 UI 卡顿
- 目录浏览
  - 首次加载根目录，按需展开子目录，避免一次性枚举深层结构
  - 利用 expandable 字段判断是否可继续展开
- 编码与语言
  - 语言识别基于扩展名，对于无扩展名或特殊命名文件可能回退为纯文本
  - 二进制文件不会返回内容，前端应显示相应提示

[本节为通用指导，不直接分析具体文件]

## 故障排查指南
- 常见错误
  - 路径无效或不在工作区内：检查 path 参数是否正确，是否存在 .. 或符号链接逃逸
  - 目标是目录而非文件：确认 path 指向的是文件
  - 未提供必要参数：如 stat 与 content 缺少 path，search 缺少 q
  - 系统 IO 错误：检查文件权限、磁盘状态、路径是否存在
- 调试建议
  - 先调用 entries 验证目录结构
  - 使用 stat 确认文件大小与类型
  - 对大文件先确认 preview，再请求 content
  - 观察返回的 tooLarge、binary、needsConfirm 标志，调整前端逻辑

章节来源
- [internal/server/files_routes.go:10-84](file://internal/server/files_routes.go#L10-L84)
- [internal/files/path.go:9-52](file://internal/files/path.go#L9-L52)

## 结论
该文件操作 API 提供了安全、高效、只读的文件浏览能力，涵盖目录枚举、文件统计、内容读取与文件搜索四大场景。通过统一的路径解析与安全检查、合理的容量限制与分页机制、以及针对二进制与大文件的保护策略，确保了系统的稳定性与用户体验。建议前端结合 stat 与分页策略进行交互设计，以获得更流畅的浏览体验。