# MiniCode

**本地运行的智能编码工作台 — 上下文工程、Plan 并行交付、知识图谱记忆**

单个 Go 二进制 + 内嵌 Web UI，代码留在本机。支持 Anthropic、OpenAI、OpenRouter、Ollama 及 40+ 模型提供商预设（阿里云百炼、小米 MiMo、火山引擎、DeepSeek、智谱、阶跃星辰、llama.cpp、OpenCode 等），可在设置中随时切换。

> **声明**：本项目**无遥测代码、无后门、无商业组件**，不收集、不上传任何用户数据；全部功能代码开源可审计，仅在你主动配置的模型提供商处产生请求。

![Agent 编码助手](assets/主agent.png)

*Agent 模式：流式对话、工具调用、Token 用量实时可见*

---

## 快速开始

```bash
# 构建（Node.js 18+ 构建前端，Go 1.26+ 编译后端）
(cd web && npm install && npm run build) && go build -o minicode .

# 启动（默认 http://localhost:9595）
./minicode serve --port 9595
```

Windows（PowerShell）：

```powershell
cd web; npm install; npm run build; cd ..
go build -o minicode.exe .
.\minicode.exe serve --port 9595
```

开发时可直接运行：

```bash
go run . serve --port 9595 --webroot /app/minicode
```

首次启动若无已配置的模型提供商，会进入**引导向导**完成 API Key 配置与校验。浏览器打开 **http://localhost:9595** 即可使用。

---

## 界面预览

### Agent 编码助手

Chat / Agent 双模式切换，支持多会话历史与实时 Token 统计，思考档位（关/低/中/高）随时调节。移动端自适应布局。

![桌面端 Agent](assets/主agent.png)
![移动端 Agent](assets/mobile_agent.png)

### Plan 并行交付

在 **Plan** 页面描述目标，与规划 Agent 讨论方案后锁定计划；系统自动拆解任务并在 Kanban 看板上并行执行，完成后自动 commit、push 并创建 PR。

![Plan 计划看板](assets/计划看板.png)
![移动端 Plan 看板](assets/mobile_计划看板.png)

### 项目笔记

Agent 在任务中沉淀的架构、流程、约定笔记，按主题检索复用；支持手动新建与编辑。

![项目笔记](assets/笔记.png)
![笔记详情](assets/笔记详情.png)
![移动端笔记](assets/mobile_笔记.png)

### 文档索引

对 `.txt` / `.md` / `.mdc` / `.rst` 文档按节建立索引与语义检索，Agent 通过 `project_context` 按主题浏览。

![文档索引](assets/文档索引.png)

### 文件浏览器

内置 Monaco 编辑器，左侧目录树 + 右侧 Markdown/代码预览，Agent 可直接读写工作区文件。

![桌面端文件浏览](assets/文件浏览.png)
![移动端文件浏览](assets/mobile_文件浏览.png)

### 缓存与 Token 监控

KV Cache 命中率、Token 用量、上下文压缩事件按会话/模型统计，便于评估上下文工程效果。

![桌面端缓存监控](assets/缓存监控.png)
![移动端缓存监控](assets/mobile_缓存监控.png)

### 内置控制台与指令历史

会话页内置终端（快捷键 `Ctrl` + 反引号键），与 Agent 共享工作区；指令历史侧栏可回看本会话发过的历史指令。

![内置控制台](assets/终端.png)
![指令历史](assets/指令历史.png)

### 设置中心

**常规**：Agent 记忆、Web 搜索、总结模型等工作区级开关。

![通用设置](assets/设置1.png)

**模型**：内置 40+ 模型提供商预设（阿里云百炼、小米 MiMo、智谱、阶跃星辰等），支持 OpenAI 兼容自定义端点，保存后热重载；可按提供商配置「提交思考内容到上下文」与图片缓存策略。

![模型提供商列表](assets/模型提供商.png)
![添加模型提供商](assets/模型设置.png)

**MCP**：与 Cursor 格式兼容，支持本地 stdio 与远程 SSE/HTTP，可视化编辑器 + 高级 JSON 双模式。

![MCP 工具配置](assets/mcp工具.png)

**技能（Skills）**：`<data-dir>/skills` 下的指令包（含 `SKILL.md` 入口），系统提示词只列名称与路径，Agent 按需读取；支持本地路径、网络 zip 与上传安装。

![技能设置](assets/技能.png)

**关于**：版本、构建信息与许可证。

![关于](assets/关于.png)

---

## 功能概览

| 能力 | 说明 |
| ---- | ---- |
| **Chat / Agent 双模式** | 首页与会话页提供 **Chat**（只读，可查阅代码库）与 **Agent**（完整读写与执行）。Plan 不在编码会话中切换，见 [Plan 模式](#plan-模式)。 |
| **Plan 模式** | 在 Web UI 的 **Plan** 页面（`/plan`）描述目标、锁定计划、拆解任务并在 Kanban 上并行执行，自动提交并创建 PR。 |
| **上下文工程** | 通过知识图谱 `memory_recall`、历史压缩、长思考分级压缩等方式，长会话显著降低 Token 消耗并提高相关性。 |
| **Agent 记忆** | Topic → Concept → Fact 层级 + 向量检索，跨会话保留代码库与决策上下文（在 **设置 → 通用 → Agent 记忆** 中启用）。 |
| **项目笔记** | Agent 沉淀的架构/流程/约定笔记（支持手动新建编辑），全文检索 + 向量检索。 |
| **文档索引** | 对 `.txt` / `.md` / `.mdc` / `.rst` 文档分节索引，`project_context` 按主题浏览项目结构。 |
| **技能（Skills）** | 全局技能目录安装指令包，Agent 在任务相关时按需读取 `SKILL.md`。 |
| **缓存监控** | KV Cache 命中率、Token 用量、压缩事件可视化，按会话与模型维度统计。 |
| **多模型提供商** | Anthropic、OpenAI、OpenRouter、Ollama 及 40+ 预设；支持自定义 OpenAI 兼容接口，保存后**热重载**无需重启；思考档位四档统一（关/低/中/高）。 |
| **MCP 工具扩展** | 通过 `mcp.json` 接入外部 MCP 服务器，工具名格式 `服务器ID__工具名`。 |
| **内置控制台** | Web 页面内置终端（快捷键 `Ctrl` + 反引号键），与 Agent 共享工作区，支持多标签。 |
| **单二进制自托管** | 内嵌 SolidJS 前端与本地 Embedding 运行时（模型 + ONNX Runtime），无额外服务端依赖；支持 Docker 与 `--data-dir` 统一数据目录。 |

---

## 系统要求

| 项目 | 要求 |
| ---- | ---- |
| 操作系统 | macOS、Linux、Windows |
| Go | 1.26+（仅源码构建时需要） |
| Node.js | 18+（仅源码构建前端时需要） |
| Git | 2.34+（Plan 模式 worktree 需要） |
| 内存 | 建议 ≥ 512 MB 可用 |
| LLM | 至少一个 API Key，或本地 Ollama |

---

## 命令行参数

### 命令总览

```
minicode [命令] [选项]
```

| 命令 | 说明 |
| ---- | ---- |
| `serve` | 启动 MiniCode 服务（默认命令） |

Agent 对话、Plan 规划、任务执行、文档索引等能力均在 **Web UI** 中操作；CLI 仅用于启动服务。

### `minicode serve`

启动 Web 服务，默认监听 `http://localhost:9595`。

```bash
minicode serve [选项]
```

| 选项 | 短写 | 默认值 | 说明 |
| ---- | ---- | ------ | ---- |
| `--port` | `-p` | `9595` | TCP 监听端口（`--type=sockets` 时忽略） |
| `--data-dir` | `-D` | `<cwd>/.global` | 全局配置与缓存目录（见 [全局数据目录](#全局数据目录-data-dir)） |
| `--type` | | `tcp` | 监听方式：`tcp`（HTTP）或 `sockets`（Unix 域套接字） |
| `--socket-path` | | `<data-dir>/minicode.sock` | Unix 套接字文件路径（仅 `--type=sockets` 时生效） |
| `--webroot` | | 空 | Web UI 与 API 的路径前缀（如 `/app/minicode`） |
| `--version` | `-v` | | 打印版本号并退出 |

```bash
# 默认启动（TCP，http://localhost:9595）
minicode serve

# 指定端口
minicode serve -p 3000

# 指定数据目录
minicode serve --data-dir /var/lib/minicode

# Unix 域套接字模式
minicode serve --type sockets
minicode serve --type sockets --socket-path /run/minicode/minicode.sock

# 挂载到路径前缀（适合反向代理子路径部署）
minicode serve --webroot /app/minicode
```

文档索引请在 Web UI 的**文档索引**页面触发；Agent 可通过 `project_context` 按主题浏览项目结构。

### 环境变量

#### LLM 提供商

| 变量 | 提供商 |
| ---- | ------ |
| `ANTHROPIC_API_KEY` | Anthropic（Claude） |
| `OPENAI_API_KEY` | OpenAI（GPT） |
| `OPENAI_BASE_URL` | OpenAI 自定义兼容接口地址 |
| `OPENROUTER_API_KEY` | OpenRouter |
| `OLLAMA_BASE_URL` | Ollama（如 `http://localhost:11434/v1`） |
| `OLLAMA_API_KEY` | Ollama API Key（可选） |
| `OPENAI_COMPAT_API_KEY` | 自定义 OpenAI 兼容接口 Key（见 Web UI **设置 → 模型**） |
| `OPENAI_COMPAT_BASE_URL` | 自定义 OpenAI 兼容接口 Base URL |

#### 数据目录

| 变量 | 说明 |
| ---- | ---- |
| `MINICODE_DATA_DIR` | 统一数据目录（等同于 `--data-dir`） |
| `MINICODE_SOCKET_PATH` | Unix 套接字文件路径（等同于 `--socket-path`，仅 socket 模式） |
| `MINICODE_TYPE` / `MINICODE_WEBROOT` | 等同于 `--type` / `--webroot` |
| `MINICODE_EMBED_MODEL_DIR` | 覆盖内置 Embedding 模型缓存目录 |
| `MINICODE_EMBED_MODEL` | 覆盖远程 Embedding 模型名称（如 `text-embedding-3-large`） |
| `MINICODE_MEMORY_DB_PATH` | 覆盖 Agent 记忆数据库路径（默认 `~/.minicode/memory.db`） |
| `MINICODE_ORT_LIB` | 覆盖 ONNX Runtime 动态库路径（默认内嵌释放 / 程序同目录） |
| `MINICODE_ORT_ARENA` | 设为 `0`/`false`/`off` 关闭 ORT BFCArena，降低常驻内存（约省 45MB） |
| `MINICODE_EMBED_MAXPROCS` | 本地 Embedding 计算的线程数上限 |

#### 日志

| 变量 | 说明 |
| ---- | ---- |
| `MINICODE_LOG_LEVEL` | `debug` / `info` / `warn` / `error` |
| `MINICODE_LOG_FORMAT` | `json` 或文本 |

#### 性能与上下文

| 变量 | 说明 |
| ---- | ---- |
| `MINICODE_PPROF` | 设为 `1` 启用 Go pprof 诊断端点（默认 `127.0.0.1:6060`），也可指定 `host:port`；默认关闭 |
| `GOGC` | Go GC 百分比（默认 50，优先降低内存峰值） |
| `GOMEMLIMIT` | Go 内存软上限（默认 4GiB） |
| `MINICODE_TOOL_READ_KEEP_WINDOW` | 保留未压缩的最近 N 条工具结果（默认 5） |
| `MINICODE_TOOL_MAX_UNCOMPRESSED_BYTES` | 超过该字节数的 read 结果会被压缩（默认 12288） |
| `MINICODE_TOOL_RESULT_TOKEN_BUDGET` | 工具结果总 Token 预算，超出时压缩最旧结果（默认 80000） |
| `MINICODE_TOOL_WRITE_COMPRESS` | 设为 `0`/`false` 关闭 write 工具结果摘要（默认开启） |

#### 网页搜索（可选）

启用后 Agent 可调用 `browser_search`（**每条用户消息限 1 次**）：并发查询百度/搜狗/360/必应(cn.bing.com)，合并去重排序返回最多 20 条结果，并自动抓取最相关的 3 个页面。纯 HTTP 抓取 + 解析，内置实现，无需第三方服务、无需 API Key。

| 变量 | 说明 |
| ---- | ---- |
| `MINICODE_SEARCH_ENABLED` | `true` 启用网页搜索（等同 **设置 → 通用 → 启用 Web 搜索**） |

在 **设置 → 通用** 中打开开关即可。详见 [网页搜索配置](#网页搜索可选)。

#### MCP（Model Context Protocol，可选）

通过 MCP 协议接入外部工具服务器，扩展 Agent 工具集。配置格式与 **Cursor** 相同，支持**多台 MCP 服务器**；推荐在 Web **设置 → MCP** 中编辑，或直接编辑 JSON 文件。

| 配置文件 | 说明 |
| -------- | ---- |
| `<global-root>/mcp.json` | 全局 MCP 配置（默认 `<cwd>/.global/mcp.json`） |

Agent 中工具名格式为 `服务器ID__工具名`（如 `bing-search__bing_search`）。

> 内置 **网页搜索**（`browser_search`，每条用户消息 1 次）由 **设置 → 通用** 单独管理，与下方 MCP 示例无关。

跨平台推荐配置（Linux / macOS / Windows 通用）：

```json
{
  "mcpServers": {
    "bing-search": {
      "command": "npx",
      "args": ["-y", "bing-cn-mcp"]
    },
    "remote-api": {
      "url": "https://example.com/mcp",
      "headers": { "Authorization": "Bearer YOUR_TOKEN" }
    }
  }
}
```

也可在 **设置 → MCP** 中使用可视化编辑器配置本地（stdio）与远程（SSE/HTTP）服务器，无需手写 JSON。

工具清单（含服务器 instructions）缓存在 `<global-root>/mcp-catalog.json` 并保持固定：新增或修改服务器配置时自动拉取该服务器的工具清单，删除的服务器会被清理，其余情况下新对话不会重建缓存；服务器端工具变化后可在 **设置 → MCP** 点击「更新」重新拉取并保存（Agent 实际连接时若发现变化也会自动更新缓存）。

Windows 上若 `npx` 不在 PATH 中，可使用 `cmd /c` 包装（与 Cursor 一致）：

```json
{
  "mcpServers": {
    "bing-search": {
      "command": "cmd",
      "args": ["/c", "npx", "-y", "bing-cn-mcp"]
    }
  }
}
```

首次连接 `npx` 包时可能需要下载依赖（最多等待 90s）。若报 `transport closed`，请在终端先执行一次 `npx -y bing-cn-mcp` 完成缓存，并确认 Node.js 在启动 `minicode serve` 时的 PATH 中可用。MCP 在首次使用时按需连接，不会在启动时阻塞服务。

以下为**旧版环境变量**兜底（无已启用的 `mcp.json` 服务器时生效）：

| 变量 | 说明 |
| ---- | ---- |
| `MINICODE_MCP_ENABLED` | `true` 启用 MCP 工具桥接 |
| `MINICODE_MCP_COMMAND` | MCP 服务器命令（默认 `ogden`） |
| `MINICODE_MCP_ARGS` | MCP 服务器参数，空格分隔（默认 `mcp`） |
| `MINICODE_MCP_ENV` | 额外环境变量，空格分隔（如 `KEY1=val1 KEY2=val2`） |

---

## 配置

MiniCode 从环境变量与 Web **设置 → 模型** 读取提供商配置；Key 保存后立即生效（热重载）。

### Agent 记忆

在 **设置 → 通用 → Agent 记忆** 中启用，并选择 Embedding 提供商（内置 / OpenAI / OpenRouter / Ollama 等）。内置模型首次使用时约下载 90MB 权重。

切换 Embedding 提供商或模型后会自动重建向量索引。

### 网页搜索（可选）

在 **设置 → 通用 → 启用 Web 搜索** 中打开开关，或设置环境变量 `MINICODE_SEARCH_ENABLED=true`。

启用后 Agent 可调用 **`browser_search`**（**每条用户消息 1 次**）：并发查询百度、搜狗、360、必应中国站（cn.bing.com），合并去重后按相关度排序返回 **20 条**结果，并并行抓取 **最相关的 3 个**页面正文。

基于纯 HTTP 请求 + 静态 HTML 解析实现，内置于程序本身，不依赖任何第三方服务或浏览器引擎，也不需要 API Key；代价是看不到需要 JavaScript 渲染才会出现的内容。

---

## 使用方式

### Chat 与 Agent

在首页或 `/session/:id` 的输入框旁切换模式：

- **Chat** — 对话问答，可读代码库（read / glob / grep 等），不可写入或执行 shell。
- **Agent** — 完整编码 Agent，可读写文件、运行命令、调用全部工具。

### Plan 模式

1. 打开 **Plan**（`/plan`），新建计划并描述目标。
2. 与规划 Agent 讨论方案，满意后**锁定计划**。
3. 系统自动拆解为带依赖与工作量（S/M/L/XL）的任务，展示在 Kanban 看板。
4. 并行或按依赖执行任务；完成后自动 commit、push 并创建 GitHub PR。
5. 已归档计划保存在 `<项目>/.minicode/archives/`。

并行任务遵循**文件归属**规则：不并行修改同一文件，链式任务共享分支以减少冲突。

### 项目笔记与文档索引

- **项目笔记**（`/notes`）：Agent 在任务中通过 `notebook` 沉淀的架构/流程/约定笔记，支持手动新建、编辑与删除，按主题检索复用。
- **文档索引**（`/docindex`）：对 `.txt` / `.md` / `.mdc` / `.rst` 文档分节索引；Agent 通过 `project_context` 按主题浏览项目结构。

### 技能（Skills）

在 **设置 → 技能** 中安装指令包（含 `SKILL.md` 入口），安装目录为 `<data-dir>/skills/`。系统提示词只包含每个技能的名称、一句话描述与入口路径，Agent 在任务相关时自行 `read` 加载。

### 内置控制台与指令历史

- 会话页点击 **控制台** 按钮（或按 `Ctrl` + 反引号键）打开内置终端，与 Agent 共享工作区。
- 点击 **指令历史** 图标可回看当前会话发过的历史指令。

---

## 全局数据目录（`--data-dir`）

全局配置与共享缓存默认保存在**启动目录下的 `.global/`**（可用 `--data-dir` 或 `MINICODE_DATA_DIR` 覆盖）。**项目数据**（会话、笔记、Agent 记忆等）始终保存在各知识库的 `<项目>/.minicode/` 下。

### 用法

```bash
# 默认：全局数据在 ./.global/，项目数据在当前目录/.minicode/
minicode serve

# 自定义全局目录
minicode serve --data-dir /var/lib/minicode/global

export MINICODE_DATA_DIR=/var/lib/minicode/global
minicode serve
```

### 目录结构

**全局（`<cwd>/.global/` 或 `--data-dir`）**

```
.global/
  config.db         # 全局配置（Provider API Key、模型开关、Memory/Search 设置等）
  mcp.json          # MCP 服务器配置（全局）
  mcp-catalog.json  # 工具清单缓存
  projects.json     # 已知项目列表
  skills/           # 技能（Skills）安装目录
  embed-model/      # 本地 Embedding 模型缓存
  minicode.sock     # Unix socket 模式下的套接字
```

**按项目（`<workspace>/.minicode/`）**

```
<workspace>/.minicode/
  minicode.db       # 会话、概述、笔记、Plan、Task、文档索引、记忆图谱（memory.db 同库）
  plan/             # 计划 Markdown
  archives/         # 已归档计划
  worktrees/        # Plan 模式 Git worktree
  chain-merges/     # 链式合并临时 worktree
```

单进程可通过 `?workspace=` 切换多个知识库；全局设置与 MCP 对所有 workspace 生效，业务数据各自隔离。

### Embedding 配置

启动时**不会**预下载 ONNX 模型。在 **设置 → 通用 → Agent 记忆** 中选择 Embedding 提供商：

- 远程提供商需在 **设置 → 模型** 中配置 API Key（与聊天模型共用）
- 内置模型（bge-small-zh-v1.5）仅在首次使用时下载约 90MB 权重；Linux 发布二进制已内嵌运行时模型与 ONNX Runtime，无需额外下载
- 可通过 `MINICODE_EMBED_MODEL_DIR` 环境变量覆盖内置模型缓存目录

---

## 编译构建

依赖：**Node.js 18+**（前端）、**Go 1.26+**（后端）。

### 一键打包（全部平台）

```bash
# Linux / macOS / Git Bash
./build.sh

# Windows（CMD / PowerShell）
build.bat
```

产物输出到 `dist/`（6 个平台，见下表）。32 位 Linux（`arm`/`386`）因 hugot 嵌入模型依赖暂不支持交叉编译。

> Linux 发布二进制在 `build.sh` 中会把本地 Embedding 运行时（int8 `model.onnx` 与 `libonnxruntime.so`）暂存到 `internal/bundle/assets/` 并经 `go:embed` 内嵌，运行时优先使用内嵌副本（ORT 库释放到缓存目录），因此单文件即可运行、无需额外部署模型与动态库。

### 本机单平台

```bash
cd web && npm install && npm run build && cd ..
go build -o minicode .
```

Windows：

```powershell
cd web; npm install; npm run build; cd ..
go build -o minicode.exe .
```

### 手动交叉编译

先构建前端，再逐平台执行（`CGO_ENABLED=0`）：

```bash
cd web && npm install && npm run build && cd ..
mkdir -p dist

GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -o dist/minicode-linux-amd64 .
GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -o dist/minicode-linux-arm64 .
GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -o dist/minicode-darwin-amd64 .
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -o dist/minicode-darwin-arm64 .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o dist/minicode-windows-amd64.exe .
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -o dist/minicode-windows-arm64.exe .
```

| GOOS | GOARCH | 输出文件 |
| ---- | ------ | -------- |
| linux | amd64 | `dist/minicode-linux-amd64` |
| linux | arm64 | `dist/minicode-linux-arm64` |
| darwin | amd64 | `dist/minicode-darwin-amd64` |
| darwin | arm64 | `dist/minicode-darwin-arm64` |
| windows | amd64 | `dist/minicode-windows-amd64.exe` |
| windows | arm64 | `dist/minicode-windows-arm64.exe` |

> 前端 `web/dist` 必须存在，否则 Go 无法嵌入 UI。交叉编译无需 C 工具链。

---

## 开发调试

### 后端开发

```bash
go run . serve --port 9595
```

### 前端开发

```bash
cd web && npm run dev
```

前端开发服务器启动后，需要后端同时运行。前端默认代理 API 请求到 `localhost:9595`。

### 运行测试

```bash
go test ./...
```

### 调试技巧

```bash
# 开启 debug 日志
MINICODE_LOG_LEVEL=debug minicode serve

# JSON 格式日志（便于日志聚合工具解析）
MINICODE_LOG_FORMAT=json MINICODE_LOG_LEVEL=debug minicode serve

# 使用 .env 文件（自动加载）
echo "ANTHROPIC_API_KEY=sk-xxx" > .env
minicode serve
```

### 清理构建产物

```bash
rm -f minicode minicode.exe
rm -rf web/dist dist
```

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
        ┌───────────┴───────────┐
        ▼                       ▼
  Knowledge Graph        Search Bridge
   (Agent 记忆)           (网页搜索)
```

| 组件 | 职责 |
| ---- | ---- |
| Agent Loop | 流式对话 + 工具执行（bash、read、write、edit、memory_recall、browser_search 等） |
| Session Store | 会话、Plan、任务、权限等 SQLite 持久化 |
| Git Worktrees | Plan 任务隔离分支，支持并行与自动 PR |
| Knowledge Graph | Agent 记忆与向量检索 |
| Search | 内置 browser_search（百度/搜狗/360/必应中国站，纯 HTTP 抓取 + 解析，无第三方服务） |

---

## 富文本输出

Agent 可在对话中渲染：

| 格式 | 用途 |
| ---- | ---- |
| Mermaid | 流程图、架构图、时序图 |
| LaTeX | 数学公式 |
| Plotly | 交互图表 |
| HTML/CSS/JS | 沙箱 iframe 内的交互内容 |

---

## 许可证

本项目以 [ogcode v0.9.1](https://github.com/prasenjeet-symon/ogcode/tree/v0.9.1) 为基线，采用标准 [MIT License](LICENSE)。

本项目**无遥测代码、无后门、无商业组件**。
