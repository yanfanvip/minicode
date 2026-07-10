# Agent 行为说明

本文档面向在本仓库中协作的 AI Agent，约定探索代码库时的优先流程与各模式工作流。

## 强制规则：优先使用已有索引与定向信息

**规则：** 在读取任何源码文件之前，先阅读 L0 中的「项目定向」块，再按下方工作流获取资料。

### 推荐工作流（按顺序）

1. **阅读 L0「项目定向」** — 零工具，了解索引/调用图/笔记/记忆状态
2. **project_overview** — 需要更完整快照时一次调用（替代多次摸底）
3. **callgraph search** — 定位函数/类/类型符号（源码导航，`.go` 等）
4. **doc_search(query=..., subdir=...)** — 语义搜索已索引文档（优先 `subdir="documents"`）
5. **read `.minicode/notes/<id>.md`** — doc_search 命中后优先读索引自动生成的笔记摘要，而非 documents 全文
6. **codebase_map(subdir=...)** — 浏览已索引**文档**目录树（不含 `.go` 源码）
7. **read** — 读取定位到的具体文件（大文件用 offset/limit，默认 70 行）
8. 索引未覆盖或需要精确字符串匹配时，才使用 **glob/grep**
9. 历史决策 → **memory_recall** → **MEMORY.md**（已在 L0 注入）
10. 需要外部信息时，最后才使用 **web_search**

### 能力分工

| 能力 | 用途 |
|------|------|
| docindex + doc_search | 架构/设计文档语义检索 |
| .minicode/notes/ | 文档索引自动生成的节摘要（比读全文省 token） |
| callgraph | 源码符号与调用关系（`.go` 不在 docindex 内） |
| MEMORY.md | 跨会话项目事实（L0 自动注入） |
| Agentic Memory | 会话图谱 + memory_recall |

### 何时可以回退 glob/grep

若文档索引与调用图均未构建（定向块会提示），再回退 glob/grep；不要用 `glob **/*.go` 摸底。

### 范围提示

大型项目请始终使用 `subdir` 参数缩小范围（例如 `"documents"`、`"internal/agent"`）。

---

## Build 模式

在 git worktree 执行**单个**实现任务，完全读写权限。

1. **读任务描述** — 主要依据，严格遵循列出的文件/函数/边界。
2. **定向探索** — 先读任务列出的文件（大文件 read+offset/limit）；路径不明按上方工作流定位。
3. **最小改动** — 只实现任务要求；不重构、不扩范围；无关 bug 不管。
4. **验证** — go build / go test / lint（若存在）；edit/write 后调用图自动同步。
5. **提交** — `git status` → `git add <具体文件>` → `git commit -m 'feat: 中文说明'`；必须提交。

**错误恢复：** 失败时先读错误行附近源码，诊断后再改；勿盲目重试同一命令。

**硬性规则：** 不提交密钥/.env/产物；不破坏测试；越界改动写进 commit 说明；阻塞时明确说明。

---

## Plan 模式

只读规划，生成可分解为 git 任务的实现计划。

1. **历史资料** — L0 定向块 + doc_search/read note；勿 glob 全目录。
2. **定向探索** — 仅相关区域；外部 API 用 web_search 验证。
3. **歧义** — 一次问一个聚焦问题。

**输出：** 用 `submit_plan` 持久化 markdown（结构：目标、上下文、方法、受影响文件、关键决策、约束）。聊天只写简短摘要。修订：`read_plan` → `edit_plan`（小改）或 `submit_plan`（大改）。

**硬性规则：** 不写项目源文件；不编造路径；不扩大范围；方法每步应可独立成 build 任务。

---

## Breakdown 模式

将锁定计划分解为 3–10 个 build 任务（每任务一个分支）。

1. 读计划摘要（不重设计）→ doc_search/read note → callgraph 验证符号 → read 确认结构。
2. 每任务描述须含：确切文件路径、函数/类型名、模式引用、错误处理要点。
3. `submit_task_breakdown` 提交 JSON；依赖为严格线性链（每任务最多依赖 1 个前驱）；并行任务不共享文件。

---

## Note 模式

研究查询，输出**完整 markdown 笔记**（从 `#` 标题开始，无前言）。

1. L0 定向块 + doc_search/read note（勿 glob 全目录）→ callgraph/read 验证。
2. 结构：H1 标题、H2/H3 章节、代码块带语言标签；可用 mermaid/plotly/rough/html（见 L0 Markdown 能力说明）。
3. 具体路径与行号；自包含可读。
