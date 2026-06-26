<div align="center">

# MiniCode

**本地运行的智能编码工作台 — 上下文工程、Plan 并行交付、知识图谱记忆**

单个 Go 二进制 + 内嵌 Web UI，代码留在本机。支持 Claude、GPT、OpenRouter、Ollama 等模型，可在设置中随时切换。

<br/>

[![Release](https://img.shields.io/github/v/release/prasenjeet-symon/minicode?label=Release&style=flat)](https://github.com/prasenjeet-symon/minicode/releases)
[![License](https://img.shields.io/github/license/prasenjeet-symon/minicode?label=License&color=green)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![SolidJS](https://img.shields.io/badge/SolidJS-1.9-2F2E82?logo=solidjs&logoColor=white)](https://www.solidjs.com)

<br/>

[快速开始](#快速开始) · [功能概览](#功能概览) · [安装](#安装) · [配置](#配置) · [使用方式](#使用方式) · [数据目录](documents/DataDirectory.md)

</div>

---

## 快速开始

```bash
go build

# 启动（默认 http://localhost:9595）
minicode
```

首次启动若无已配置的模型提供商，会进入**引导向导**完成 API Key 配置与校验。

---

## 功能概览

| 能力 | 说明 |
| --- | --- |
| **Chat / Agent 双模式** | 首页与会话页提供 **Chat**（只读，可查阅代码库）与 **Agent**（完整读写与执行）。Plan 不在编码会话中切换，见下方 Plan 模式。 |
| **Plan 模式** | 在 Web UI 的 **Plan** 页面（`/plan`）描述目标、锁定计划、拆解任务并在 Kanban 上并行执行，自动提交并创建 PR。 |
| **上下文工程** | 通过知识图谱 `memory_recall`、调用图按需召回、历史压缩等方式，长会话显著降低 Token 消耗并提高相关性。 |
| **Agent 记忆** | Topic → Concept → Fact 层级 + 向量检索，跨会话保留代码库与决策上下文（在 **设置 → 通用 → Agent 记忆** 中启用）。 |
| **调用图 / 文档索引** | 函数级调用关系可视化；支持 PDF 与 30+ 种源码文件的语义索引与 `codebase_map` 导航。 |
| **多模型提供商** | Anthropic、OpenAI、OpenRouter、Ollama；支持自定义 OpenAI 兼容接口，保存后**热重载**无需重启。 |
| **权限与安全** | 写文件、编辑、bash 等危险操作需逐项批准；只读工具自动放行。 |
| **单二进制自托管** | 内嵌 SolidJS 前端，无额外服务端依赖；支持 Docker 与 `--data-dir` 统一数据目录。 |

---

## 与其他工具对比

| | MiniCode | Cursor | Claude Code | Copilot | Aider |
| --- | --- | --- | --- | --- | --- |
| **界面** | 浏览器（任意编辑器） | VS Code 分支 | 终端 | IDE 插件 | 终端 |
| **自托管** | 单二进制 | 依赖云 | 仅云 | 仅云 | 开源 |
| **并行任务** | Git worktree + 自动 PR | 云 Agent | 子 Agent | 单 Agent | 顺序执行 |
| **Plan** | Kanban + 依赖图 + 并行 | Agents 窗口 | Architect | 提示词 | `/architect` |
| **持久记忆** | 知识图谱 + 调用图 | 会话级 | CLAUDE.md | 无 | 无 |
| **模型选择** | 多提供商 + 本地 Ollama | 内置 + 自定义 | 仅 Claude | 微软托管 | 任意端点 |
| **许可证** | MIT | 专有 | 专有 | 专有 | Apache-2.0 |

---

## 配置

MiniCode 从环境变量与 Web **设置 → 模型** 读取提供商配置；Key 保存后立即生效（热重载）。

### AI 提供商（环境变量）

| 变量 | 提供商 |
| --- | --- |
| `ANTHROPIC_API_KEY` | Anthropic（Claude） |
| `OPENAI_API_KEY` | OpenAI（GPT） |
| `OPENROUTER_API_KEY` | OpenRouter |
| `OLLAMA_BASE_URL` | Ollama（如 `http://localhost:11434/v1`） |

### Ollama（本地免费）

```bash
ollama serve
minicode
```

### Agent 记忆

在 **设置 → 通用 → Agent 记忆** 中启用，并选择 Embedding 提供商（内置 / OpenAI / OpenRouter / Ollama 等）。内置模型首次使用时约下载 90MB 权重。

### 网页搜索（可选）

在 **设置 → 通用** 中启用，或设置：

```bash
export MINICODE_SEARCH_ENABLED=true
```

需安装 Node.js，并按 Homebrew 安装提示配置 search-bridge 与 Playwright Chromium。

### 统一数据目录

详见 [documents/DataDirectory.md](documents/DataDirectory.md)。

```bash
minicode serve --data-dir /var/lib/minicode
# 或
export MINICODE_DATA_DIR=/var/lib/minicode
```

### 日志

| 变量 | 说明 |
| --- | --- |
| `MINICODE_LOG_LEVEL` | `debug` / `info` / `warn` / `error` |
| `MINICODE_LOG_FORMAT` | `json` 或文本 |

---

## 使用方式

### 启动服务

```bash
minicode              # 默认端口 9595
minicode serve -p 3000
minicode serve --data-dir /var/lib/minicode
```

> **注意：** `minicode plan` 已废弃，Plan 请在 Web UI 的 **Plan** 页面使用。

### Chat 与 Agent

在首页或 `/session/:id` 的输入框旁切换模式：

- **Chat** — 对话问答，可读代码库（read / glob / grep / codebase_map 等），不可写入或执行 shell。
- **Agent** — 完整编码 Agent，可读写文件、运行命令、调用全部工具。

### Plan 模式

1. 打开 **Plan**（`/plan`），新建计划并描述目标。
2. 与规划 Agent 讨论方案，满意后**锁定计划**。
3. 系统自动拆解为带依赖与工作量（S/M/L/XL）的任务，展示在 Kanban 看板。
4. 并行或按依赖执行任务；完成后自动 commit、push 并创建 GitHub PR。
5. 已归档计划保存在 `.minicode/archives/`（或 `--data-dir` 下的 `archives/`）。

并行任务遵循**文件归属**规则：不并行修改同一文件，链式任务共享分支以减少冲突。

### 命令行一次性执行

```bash
minicode run "解释这个仓库的目录结构"
```

### 文档索引

```bash
minicode index              # 扫描工作区 PDF 与源码并建立语义索引
minicode index --model gpt-4o-mini
```

索引结果可在 **文档索引** 页面查看；Agent 可通过 `codebase_map` 按主题浏览项目结构（参见 [AGENT.md](AGENT.md)）。

---

## 系统要求

| 项目 | 要求 |
| --- | --- |
| 操作系统 | macOS、Linux、Windows |
| Go | 1.26+（仅 `go install` / 源码构建时需要） |
| Git | 2.34+（Plan 模式 worktree 需要） |
| 内存 | 建议 ≥ 512 MB 可用 |
| LLM | 至少一个 API Key，或本地 Ollama |

---

## 架构概览

```
┌─────────────┐     REST + SSE      ┌──────────────┐
│  Web UI     │ ◄────────────────► │  Go Server   │
│  (SolidJS)  │                    │  (port 9595) │
└─────────────┘                    └──────┬───────┘
                                          │
                    ┌─────────────────────┼─────────────────────┐
                    ▼                     ▼                     ▼
            ┌─────────────┐    ┌─────────────┐    ┌──────────────┐
            │ Agent Loop  │    │  SQLite DB  │    │ LLM Provider │
            └─────────────┘    └─────────────┘    └──────────────┘
                    │
        ┌───────────┼───────────┐
        ▼           ▼           ▼
  Knowledge    Call Graph   Search Bridge
    Graph      (代码关系)    (网页搜索)
```

| 组件 | 职责 |
| --- | --- |
| Agent Loop | 流式对话 + 工具执行（bash、read、write、edit、memory_recall、callgraph、deep_search 等） |
| Session Store | 会话、Plan、任务、权限等 SQLite 持久化 |
| Git Worktrees | Plan 任务隔离分支，支持并行与自动 PR |
| Knowledge Graph | Agent 记忆与向量检索 |
| Call Graph | 函数级调用关系 |
| Search Bridge | Playwright 无头浏览器网页检索（可选） |

---


## 富文本输出

Agent 可在对话中渲染：

| 格式 | 用途 |
| --- | --- |
| Mermaid | 流程图、架构图、时序图 |
| LaTeX | 数学公式 |
| Plotly | 交互图表 |
| HTML/CSS/JS | 沙箱 iframe 内的交互内容 |

---

## 开发与构建

```bash
# 开发：后端
make dev

# 开发：前端（Vite :5173）
make dev-web

# 完整构建
make build

# 测试
make test
```