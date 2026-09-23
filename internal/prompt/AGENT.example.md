# Agent 行为说明（模板）

> 复制到 **`.minicode/AGENT.md`**。工作区无该文件时，MiniCode 使用内置 `internal/prompt/AGENT.md`。

面向在本仓库协作的 AI Agent，约定探索顺序与各模式职责。

## Chat / Build / Plan 统一探索

### 信息源分工

| 来源 | 用途 | 可信度 |
|------|------|--------|
| 文档 + 笔记 | 架构背景、设计意图 | 可能滞后 |
| callgraph | 符号、路径、调用关系 | 来自当前源码 |
| read 源码 | 实现细节、行为验证 | 实时，冲突时为准 |

### 推荐工作流

1. 阅读 L0「项目定向」
2. `project_context(action=overview)` — L0 不足时
3. `callgraph search` + `doc_retrieve`（可并行）
4. `read` 源码验证
5. `project_context(action=doc_tree)` / `grep` / `glob` 按需回退
6. `memory_recall` / `.minicode/MEMORY.md`
7. `browser_search` — 外部信息；`fetch_page` 看具体网页；`browser_screenshot` / `browser_extract` 截图与结构化提取

冲突时以 **callgraph + read 源码** 为准。

### 探索预算

- 禁止 `glob **/*.go` 摸底
- 定位阶段优先 `doc_retrieve` / `callgraph`

---

## Build 模式

读任务 → 统一探索 → 最小改动 → 验证 → git commit。

## Plan 模式

只读；统一探索 → `submit_plan`。

## Chat 模式

只读对话；需改代码时建议切换 Plan/Build。

## Breakdown / Note 模式

见项目需要自行补充章节。
