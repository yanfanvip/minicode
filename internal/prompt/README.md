# Agent / Memory Prompt 资产

本目录存放 MiniCode 的 **内置 prompt 与可复制模板**（非 `documents/` 文档）。

## 文件说明

| 文件 | 类型 | 用途 |
|------|------|------|
| `AGENT.md` | **内置默认（embed）** | 工作区无 `.minicode/AGENT.md` 时，由 `LoadAgentMD` 注入 L0 |
| `AGENT.example.md` | 模板 | 新建项目时复制为 `.minicode/AGENT.md` |
| `MEMORY.example.md` | 模板 | 复制为 `.minicode/MEMORY.md`（本地数据，`.minicode/` 已 gitignore） |

## 运行时路径约定

| 工作区文件 | 加载代码 | 说明 |
|-----------|----------|------|
| `.minicode/AGENT.md` | `internal/agent/agentmd.go` | 优先于内置默认；可覆盖 `internal/prompt/AGENT.md` |
| `.minicode/MEMORY.md` | `internal/agent/memorymd.go` | 仅工作区 `.minicode/`；**无内置默认**（每人本地维护） |

根目录遗留的 `AGENT.md` / `MEMORY.md` 会在首次加载时自动迁入 `.minicode/`。

`MEMORY.md` **不要**放进本目录或 `documents/`——它是运行时数据，不是模板。

## 初始化新项目

```bash
mkdir -p .minicode
cp internal/prompt/AGENT.example.md .minicode/AGENT.md
cp internal/prompt/MEMORY.example.md .minicode/MEMORY.md
```

修改 `.minicode/` 下文件后需**重启 MiniCode 服务**以刷新 L0 缓存。
