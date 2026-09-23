# Agent 行为说明

本文档面向在本仓库中协作的 AI Agent，约定探索代码库时的优先流程与各模式工作流。

## Chat / Build / Plan 统一探索

**三种模式使用同一套探索顺序与信息源分工**；差异仅在模式职责（Chat 只读、Plan 只写计划、Build 可改代码）。

### 信息源分工

| 来源 | 用途 | 可信度 |
|------|------|--------|
| 文档 + 笔记 | 架构背景、设计意图 | 可能滞后 |
| callgraph | 符号存在性、路径、签名、调用关系 | 来自当前源码（**工作区打开或 Agent 启动时自动构建**） |
| read 源码 | 实现细节、行为验证 | 实时，冲突时为准 |

### 推荐工作流（按顺序）

1. **阅读 L0「项目定向」** — 零工具，了解索引/调用图/笔记/记忆状态
2. **project_context(action=overview)** — L0 不足时一次完整快照
3. **doc_retrieve** + **callgraph search** — 可并行；doc_retrieve 检索文档+笔记内容（含路径和标签），适合架构/流程问题；callgraph search 定位具体符号
4. **read 源码** — 验证实现；涉及行为或实现细节时必须 read（大文件用 offset/limit）
5. **project_context(action=doc_tree, subdir=...)** — 浏览已索引**文档**目录树（不含 `.go`）
6. 索引未覆盖或需精确字符串时，回退 **glob/grep**
7. 历史决策 → **memory_recall** → **`.minicode/MEMORY.md`**（L0 已注入）
8. 外部信息 → **browser_search**（查看具体网页用 **fetch_page**；截图/结构化提取用 **browser_screenshot** / **browser_extract**）

### 文档与代码不一致

1. **doc_retrieve** 输出含文件路径和标签，可定位源码位置
2. 实现/行为问题 → **read 源码** 确认
3. 冲突时以 **callgraph + read 源码** 为准

### 知识沉淀（任务执行中）

发现以下知识且**代码/callgraph 难以体现**时，用 **notebook** 写精简笔记（≤600 字，bullet 为主）：

| 类别 | 示例 |
|------|------|
| `architecture` | 模块分层、组件职责、数据流 |
| `flow` | 请求/任务生命周期、探索顺序、发布流程 |
| `convention` | 设计意图、冲突裁决规则、非显而易见的约定 |

- 同一 `category` + `topic` **更新**而非重复创建
- **callgraph 可查的实现细节**不写笔记；极短跨会话事实写 **`.minicode/MEMORY.md`**
- 深度研究报告仍用 **Note 模式**（完整 markdown）

### 探索预算

- 禁止 `glob **/*.go` 或全仓库 read 摸底
- 同一轮新 read 源文件 ≤5 个
- 定位阶段优先 **doc_retrieve** / **callgraph**（勿重复 read 笔记）
- doc_retrieve 已内联带路径和标签的内容摘录；具体实现细节用 read 源码验证

### 范围提示

大型项目请使用 `subdir` 缩小范围（如 `"documents"`、`"internal/agent"`）。

---

## Build 模式

在 git worktree 执行**单个**实现任务，完全读写权限。探索流程见上文「统一探索」。

1. **读任务描述** — 主要依据，严格遵循列出的文件/函数/边界。
2. **统一探索** — 含 doc_retrieve + read 源码验证；路径不明按统一工作流定位。
3. **最小改动** — 只实现任务要求；不重构、不扩范围。
4. **验证** — go build / go test / lint；edit/write 后调用图自动同步。
5. **提交** — `git status` → `git add <具体文件>` → `git commit -m 'feat: 中文说明'`。

**硬性规则：** 不提交密钥/.env/产物；不破坏测试；实现以源码与测试为准。

---

## Plan 模式

只读规划。探索流程见上文「统一探索」（含 doc_retrieve + read 源码验证）。

1. **统一探索** — L0 + doc_retrieve + callgraph + read 源码确认受影响区域。
2. **歧义** — 一次问一个聚焦问题；外部 API 用 browser_search 验证。
3. **首次输出** — `submit_plan`（目标、上下文、方法、受影响文件、关键决策、约束）；聊天只写摘要。
4. **后续追问** — 已有方案时必须先 `read_plan`。用户要求调整时，在完整原方案上用 `edit_plan`（小改）或 `submit_plan`（大改），不得把本轮聊天回答保存成方案；用户仅询问或讨论时只回复，不修改方案。缺关键信息时必须调用 `ask_user`（带选项），禁止只在思考/聊天中空问。

**硬性规则：** 方案文档是后续实施的唯一依据，聊天回复不是方案；不写项目源文件；不编造路径；受影响文件须经 callgraph/read 源码验证；禁止 bash/编译/改文件/git；实现仅在用户锁定后由看板 Build 任务完成。

---

## Chat 模式

只读对话。探索流程见上文「统一探索」。

- 清晰准确回答；实现/行为类问题必须 read 源码确认。
- 需改代码时建议切换 Plan 或 Build。

---

## Breakdown 模式

将锁定计划分解为 3–10 个 build 任务（每任务一个分支）。**只拆分，不实现。**

1. 读计划摘要 → doc_retrieve → callgraph 验证符号 → read 源码确认结构。
2. 每任务描述须含：确切文件路径、函数/类型名、模式引用、错误处理要点。
3. `submit_task_breakdown` 提交 JSON；依赖为严格线性链。

**硬性规则：** 禁止在本会话改代码、跑构建或 git 提交；实现由后续独立 Build 任务会话完成。

---

## Note 模式

研究查询，输出**完整 markdown 笔记**（从 `#` 标题开始，无前言）。

1. L0 定向块 + doc_retrieve → callgraph/read 源码验证。
2. 结构：H1 标题、H2/H3 章节、代码块带语言标签。
3. 具体路径与行号；自包含可读。
