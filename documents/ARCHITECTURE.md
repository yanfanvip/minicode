# MiniCode 架构总览

本文档为 Agent 与开发者提供单一架构入口，纳入文档索引后可通过 `doc_search` 一次命中。

## 分层结构

| 目录 | 职责 |
|------|------|
| `internal/agent/` | Agent 循环、prompt 构建、上下文压缩、memory 集成 |
| `internal/tool/` | 工具注册与实现（read、grep、callgraph、doc_search 等） |
| `internal/provider/` | LLM 适配（OpenAI、Anthropic 等）与 KV Cache 断点 |
| `internal/session/` | 会话与消息持久化、压缩事件 |
| `internal/server/` | HTTP API、workspace 池、路由 |
| `internal/docindex/` | 文档索引、embedding、section notes 同步 |
| `internal/callgraph/` | 源码符号与调用关系静态分析 |
| `internal/memory/` | Agentic Memory 图谱与语义召回 |
| `internal/note/` | 项目笔记（含索引自动生成的摘要） |
| `web/` | SolidJS 前端 |

## 核心运行路径

```
用户消息 → RunAgentLoop (loop.go)
  → buildSystemPrompt (L0 BaseSystem)
  → PlanContext / 压缩 (L1 SessionSummary)
  → StreamChat (provider)
  → 工具执行 → 循环
```

## 常见改动入口

| 需求 | 首选文件 |
|------|----------|
| Agent 行为 / system prompt | `internal/agent/agent.go`, `prompt_builder.go`, `loop.go` |
| 新增或修改工具 | `internal/tool/*.go`, `internal/server/workspace_pool.go` |
| LLM 调用 / KV Cache | `internal/provider/openai.go`, `anthropic.go` |
| HTTP API | `internal/server/*_routes.go` |
| 文档索引 | `internal/docindex/`, `internal/indexer/` |
| 调用图 | `internal/callgraph/`, `internal/tool/callgraph.go` |
| 前端 | `web/src/` |

## 索引与导航能力分工

| 问题类型 | 使用能力 |
|----------|----------|
| 架构 / 设计文档在哪 | `doc_search`（subdir=documents） |
| 文档某节讲了什么 | `read .minicode/notes/<id>.md`（索引自动摘要） |
| 函数 / 类型在哪 | `callgraph search`（**.go 不在 docindex**） |
| 文档目录树 | `codebase_map`（仅已索引文档，不含源码） |
| 跨会话项目事实 | `MEMORY.md`（L0 自动注入） |
| 历史会话决策 | `memory_recall` + Agentic Memory |

## 构建与测试

```bash
go test ./internal/agent/...
go test ./internal/tool/...
```

文档索引与调用图需在 Web UI 对应页面手动构建后，doc_search / callgraph 方可生效。
