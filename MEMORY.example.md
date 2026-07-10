# MEMORY.md 示例

复制为项目根目录 `MEMORY.md` 后由 Agent L0 自动加载（KV Cache 友好）。记录跨会话、不易从代码直接看出的项目知识。

## 包职责速查

- `internal/agent` — RunLoop、prompt、压缩、orientation
- `internal/tool` — 全部 agent 工具
- `internal/provider` — LLM 与 cache_control
- `internal/docindex` — 文档索引（仅 .md/.pdf 等，不含 .go）
- `internal/callgraph` — 源码符号图

## 索引与工具

- 文档索引、调用图需在 **Web UI** 构建；未构建时 doc_search/callgraph 无结果，勿 glob 全库摸底
- `codebase_map` = 已索引**文档**树，不含 Go 源码；源码用 `callgraph search`
- `doc_search` 命中后优先读 `.minicode/notes/*.md` 节摘要，再考虑 read 源文档
- L0「项目定向」块在 RunLoop 启动时注入；更完整信息用 `project_overview` 工具

## 开发命令

```bash
go test ./internal/agent/...
```

## 陷阱

- AGENT.md 与 prompt_builder 探索顺序已统一，勿再 doc-first 与 callgraph-first 混用
- 工具输出有字节上限（read 6KB、doc_search 4KB 等），大文件用 offset/limit
- MEMORY.md 放事实；行为规则放 AGENT.md；单会话状态用 agentic memory
