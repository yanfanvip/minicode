# MEMORY.md 示例

复制到 **`.minicode/MEMORY.md`**。Agent 在每次 loop 启动时自动加载并注入 L0（KV Cache 友好）。

记录跨会话、不易从代码直接看出的**项目事实**（非行为规则——行为规则见 `.minicode/AGENT.md` 或内置 `internal/prompt/AGENT.md`）。

## 包职责速查

- `internal/agent` — RunLoop、prompt、压缩、orientation
- `internal/tool` — 全部 agent 工具
- `internal/provider` — LLM 与 cache_control
- `internal/docindex` — 文档索引（仅 .md/.pdf 等，不含 .go）
- `internal/callgraph` — 源码符号图

## 索引与工具

- 文档索引、调用图不会自动构建；需要时手动构建或用 callgraph sync 动作同步，未就绪时看 L0「项目定向」
- `project_context(action=doc_tree)` = 已索引**文档**树，不含 Go 源码；源码用 `callgraph search`
- `doc_retrieve` 内联笔记摘录；`notebook` 沉淀任务中的架构/流程要点
- L0「项目定向」在 RunLoop 启动时注入；更完整信息用 `project_context(action=overview)`

## 开发命令

```bash
go test ./internal/agent/...
```

## 陷阱

- 探索顺序见 `.minicode/AGENT.md`（无则使用内置默认）；勿 glob 全库摸底
- 工具输出有字节上限（read 6KB、doc_retrieve 6KB 等），大文件用 offset/limit
- `.minicode/MEMORY.md` 放事实；行为规则放 `.minicode/AGENT.md`；单会话状态用 agentic memory
