# Docker 容器化部署

<cite>
**本文引用的文件**   
- [main.go](file://main.go)
- [go.mod](file://go.mod)
- [README.md](file://README.md)
- [internal/cli/root.go](file://internal/cli/root.go)
- [internal/cli/datadir.go](file://internal/cli/datadir.go)
- [internal/paths/paths.go](file://internal/paths/paths.go)
- [internal/server/server.go](file://internal/server/server.go)
- [internal/db/db.go](file://internal/db/db.go)
- [web/vite.config.ts](file://web/vite.config.ts)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖分析](#依赖分析)
7. [性能考虑](#性能考虑)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录](#附录)

## 简介
本指南面向在容器中部署 MiniCode 的用户与运维工程师，提供完整的镜像构建方案、容器编排示例、数据持久化策略、环境变量最佳实践、网络与反向代理集成、以及监控与日志收集建议。MiniCode 为单二进制应用，内嵌前端静态资源，默认监听 TCP 端口或 Unix 域套接字，支持通过 --data-dir 统一全局数据目录，并通过 SQLite 进行会话与配置持久化。

## 项目结构
- 后端入口：main.go 调用 CLI 执行器，CLI 负责解析参数与环境变量并启动 HTTP 服务。
- 服务器：internal/server 实现 HTTP 路由、工作区管理、数据库初始化、进程信号处理等。
- 路径与数据：internal/paths 定义全局与工作区数据目录、SQLite 文件位置、Unix Socket 路径等。
- 数据库：internal/db 使用嵌入式 SQL 迁移工具自动升级 SQLite 数据库。
- 前端：web 目录包含 SolidJS 前端源码与 Vite 构建配置；生产镜像中由 Go 嵌入静态资源。

```mermaid
graph TB
A["main.go<br/>程序入口"] --> B["internal/cli/root.go<br/>CLI 命令与参数解析"]
B --> C["internal/server/server.go<br/>HTTP 服务与工作区管理"]
C --> D["internal/paths/paths.go<br/>全局/工作区路径与文件定位"]
C --> E["internal/db/db.go<br/>SQLite 打开与迁移"]
F["web/vite.config.ts<br/>开发期代理到后端 9595"] -.-> C
```

图示来源
- [main.go:1-13](file://main.go#L1-L13)
- [internal/cli/root.go:1-122](file://internal/cli/root.go#L1-L122)
- [internal/server/server.go:1-120](file://internal/server/server.go#L1-L120)
- [internal/paths/paths.go:1-80](file://internal/paths/paths.go#L1-L80)
- [internal/db/db.go:1-43](file://internal/db/db.go#L1-L43)
- [web/vite.config.ts:1-22](file://web/vite.config.ts#L1-L22)

章节来源
- [main.go:1-13](file://main.go#L1-L13)
- [README.md:15-40](file://README.md#L15-L40)

## 核心组件
- CLI 与参数
  - 支持 --port、--data-dir、--type（tcp/sockets）、--socket-path、--webroot。
  - 支持 MINICODE_DATA_DIR、MINICODE_TYPE、MINICODE_WEBROOT、MINICODE_SOCKET_PATH 等环境变量覆盖。
- 服务器
  - 启动时创建全局配置目录与数据库，加载 LLM 提供商、工具注册、Agent Loop 运行器等。
  - 监听 TCP 或 Unix 域套接字，优雅关闭，自动尝试可用端口。
- 路径与数据
  - 全局根目录默认 <cwd>/.global，可通过 --data-dir 或 MINICODE_DATA_DIR 覆盖。
  - 工作区状态位于 <workspace>/.minicode，包含 minicode.db、memory.db、notes、archives、worktrees 等。
  - 内置 Embedding 模型缓存目录 lightpanda 浏览器缓存目录均可通过环境变量覆盖。
- 数据库
  - 使用 SQLite，开启 WAL 模式与外键约束，启动时自动执行嵌入的迁移脚本。

章节来源
- [internal/cli/root.go:35-48](file://internal/cli/root.go#L35-L48)
- [internal/cli/datadir.go:17-41](file://internal/cli/datadir.go#L17-L41)
- [internal/paths/paths.go:38-117](file://internal/paths/paths.go#L38-L117)
- [internal/server/server.go:113-175](file://internal/server/server.go#L113-L175)
- [internal/db/db.go:22-43](file://internal/db/db.go#L22-L43)

## 架构总览
MiniCode 以单二进制提供服务，Web UI 与 API 同进程运行。生产环境推荐通过反向代理暴露 /api 与静态资源，或使用子路径前缀 --webroot 配合代理规则。

```mermaid
graph TB
subgraph "客户端"
U["浏览器/移动端"]
end
subgraph "反向代理(可选)"
Nginx["Nginx/Caddy/Traefik"]
end
subgraph "MiniCode 容器"
S["Go 服务<br/>TCP:9595 或 Unix Socket"]
DB["SQLite 文件<br/>config.db / minicode.db / memory.db"]
Cache["缓存目录<br/>embed-model / lightpanda"]
end
U --> Nginx
Nginx --> S
S --> DB
S --> Cache
```

图示来源
- [internal/server/server.go:237-285](file://internal/server/server.go#L237-L285)
- [internal/paths/paths.go:60-117](file://internal/paths/paths.go#L60-L117)

## 详细组件分析

### 镜像构建方案（Dockerfile）
目标：构建最小化生产镜像，仅包含编译后的二进制与必要运行时库。

- 基础镜像
  - 选择轻量 Linux 发行版（如 alpine），确保具备基本系统库。
- 构建阶段
  - 安装 Node.js 与 Go 工具链，先构建前端静态资源，再交叉编译 Go 二进制。
  - 将 web/dist 产物与 Go 源码一起编译，使前端静态资源嵌入二进制。
- 运行阶段
  - 仅复制最终二进制，设置非 root 用户运行，暴露端口或准备 Unix Socket。
- 健康检查
  - 通过 HTTP 探针访问 /health 或根路径返回 200 作为健康检查。

参考要点（来自代码与文档）
- 前端构建输出目录为 web/dist，Go 构建需该目录存在。
- 默认监听端口 9595，可通过 --port 覆盖。
- 支持 --webroot 子路径前缀，便于反向代理挂载。
- 支持 --type sockets 与 --socket-path，适合与反向代理通过 Unix Socket 通信。

章节来源
- [README.md:422-478](file://README.md#L422-L478)
- [internal/cli/root.go:35-48](file://internal/cli/root.go#L35-L48)
- [internal/server/server.go:237-285](file://internal/server/server.go#L237-L285)

### 镜像构建流程（步骤说明）
- 准备前端构建环境
  - 安装 Node.js 18+，进入 web 目录执行依赖安装与构建，产出 web/dist。
- 编译后端
  - 安装 Go 1.26+，确保 CGO_ENABLED=0 以生成静态二进制（如需）。
  - 执行 go build 生成可执行文件。
- 打包镜像
  - 使用多阶段构建，将最终二进制放入运行镜像。
  - 设置工作目录、环境变量、健康检查与启动命令。

章节来源
- [README.md:422-478](file://README.md#L422-L478)
- [web/vite.config.ts:8-12](file://web/vite.config.ts#L8-L12)

### 容器编排配置（docker-compose.yml 示例）
- 服务定义
  - 服务名：minicode
  - 镜像：自定义构建镜像
  - 端口映射：宿主机端口 -> 容器 9595（若使用 TCP）
  - 数据卷：挂载全局数据目录与工作区目录
  - 环境变量：注入 LLM 密钥、日志级别、数据目录等
- 反向代理集成
  - 使用 Nginx/Caddy/Traefik 将 /api 转发至 minicode 服务
  - 或通过 --webroot 子路径前缀，将 /app/minicode 映射到容器内部路径

章节来源
- [internal/cli/root.go:35-48](file://internal/cli/root.go#L35-L48)
- [internal/server/server.go:237-285](file://internal/server/server.go#L237-L285)
- [README.md:190-218](file://README.md#L190-L218)

### 数据持久化配置
- 全局数据目录
  - 默认 <cwd>/.global，可通过 --data-dir 或 MINICODE_DATA_DIR 指定。
  - 包含 config.db、mcp.json、embed-model、lightpanda、minicode.sock 等。
- 工作区数据目录
  - 每个知识库位于 <workspace>/.minicode，包含 minicode.db、memory.db、notes、archives、worktrees 等。
- 挂载策略
  - 将宿主机的全局目录与工作区目录分别挂载到容器内对应路径，确保重启后数据不丢失。
  - 注意权限：容器内运行用户需对挂载目录有读写权限。

章节来源
- [internal/cli/datadir.go:17-41](file://internal/cli/datadir.go#L17-L41)
- [internal/paths/paths.go:55-117](file://internal/paths/paths.go#L55-L117)
- [README.md:367-410](file://README.md#L367-L410)

### 环境变量配置最佳实践
- 数据与监听
  - MINICODE_DATA_DIR：指定全局数据目录
  - MINICODE_TYPE：监听类型 tcp 或 sockets
  - MINICODE_SOCKET_PATH：Unix Socket 路径（仅 socket 模式）
  - MINICODE_WEBROOT：Web 与 API 的路径前缀
- 日志
  - MINICODE_LOG_LEVEL：debug/info/warn/error
  - MINICODE_LOG_FORMAT：json 或文本
- 搜索与缓存
  - MINICODE_SEARCH_ENABLED：启用网页搜索
  - MINICODE_EMBED_MODEL_DIR：覆盖内置 Embedding 模型缓存目录
  - MINICODE_LIGHTPANDA_DIR：覆盖 Lightpanda 缓存目录
- LLM 提供商
  - ANTHROPIC_API_KEY、OPENAI_API_KEY、OPENROUTER_API_KEY、OLLAMA_BASE_URL、OLLAMA_API_KEY、OPENAI_COMPAT_API_KEY、OPENAI_COMPAT_BASE_URL

章节来源
- [internal/cli/root.go:51-79](file://internal/cli/root.go#L51-L79)
- [internal/paths/paths.go:104-117](file://internal/paths/paths.go#L104-L117)
- [README.md:222-262](file://README.md#L222-L262)

### 网络配置与反向代理集成
- TCP 模式
  - 默认监听 9595，可通过 --port 修改。
  - 反向代理将 /api 与静态资源转发到容器服务。
- Unix Socket 模式
  - 使用 --type sockets 与 --socket-path，反向代理通过本地套接字连接，避免端口冲突。
- 子路径前缀
  - 使用 --webroot 指定前缀，例如 /app/minicode，便于在同一域名下多应用共存。

```mermaid
sequenceDiagram
participant Client as "客户端"
participant Proxy as "反向代理"
participant Server as "MiniCode 服务"
participant FS as "文件系统(SQLite/缓存)"
Client->>Proxy : "请求 /api/... 或 /app/minicode/..."
Proxy->>Server : "转发到 TCP : 9595 或 Unix Socket"
Server->>FS : "读取/写入 config.db / minicode.db / memory.db"
Server-->>Proxy : "响应 JSON/HTML/SSE"
Proxy-->>Client : "返回响应"
```

图示来源
- [internal/server/server.go:237-285](file://internal/server/server.go#L237-L285)
- [internal/paths/paths.go:60-117](file://internal/paths/paths.go#L60-L117)

章节来源
- [internal/server/server.go:237-285](file://internal/server/server.go#L237-L285)
- [internal/cli/root.go:35-48](file://internal/cli/root.go#L35-L48)

### 容器监控与日志收集
- 日志
  - 通过 MINICODE_LOG_LEVEL 与 MINICODE_LOG_FORMAT 控制日志级别与格式。
  - 建议使用 json 格式以便日志聚合工具解析。
- 健康检查
  - 基于 HTTP 探针访问根路径或专用健康端点，返回 200 表示服务正常。
- 指标与监控
  - 当前未暴露 Prometheus 指标端点，可通过外部日志系统与容器编排平台进行可用性监控。

章节来源
- [internal/cli/root.go:51-79](file://internal/cli/root.go#L51-L79)
- [README.md:506-515](file://README.md#L506-L515)

## 依赖分析
- 运行时依赖
  - Go 标准库与第三方库（SQLite、Cobra、WebSocket、PTY 等）。
  - 生产镜像无需 Node.js 与 Go 工具链，仅需系统基础库。
- 构建依赖
  - Node.js 18+ 用于前端构建，Go 1.26+ 用于后端编译。

```mermaid
graph LR
A["Go 二进制"] --> B["SQLite(WAL)"]
A --> C["HTTP 服务(TCP/Socket)"]
A --> D["嵌入式前端静态资源"]
A --> E["MCP 工具桥接(可选)"]
```

图示来源
- [go.mod:1-21](file://go.mod#L1-L21)
- [internal/db/db.go:22-43](file://internal/db/db.go#L22-L43)
- [internal/server/server.go:113-175](file://internal/server/server.go#L113-L175)

章节来源
- [go.mod:1-21](file://go.mod#L1-L21)
- [internal/db/db.go:22-43](file://internal/db/db.go#L22-L43)

## 性能考虑
- 并发与锁
  - 服务器对 Git 操作、索引任务等进行序列化，避免并发写损坏元数据。
- 数据库
  - SQLite 开启 WAL 模式提升并发读性能，busy_timeout 降低锁等待失败概率。
- 内存与缓存
  - Embedding 模型与 Lightpanda 缓存目录可独立挂载，避免重复下载。
- 反向代理
  - 合理设置超时与缓冲，避免长连接（SSE）被代理层提前断开。

章节来源
- [internal/server/server.go:78-86](file://internal/server/server.go#L78-L86)
- [internal/db/db.go:22-43](file://internal/db/db.go#L22-L43)

## 故障排查指南
- 端口占用
  - 服务会自动尝试下一个可用端口，查看日志中的“address already in use”提示。
- 数据目录权限
  - 确认容器运行用户对挂载的全局与工作区目录具有读写权限。
- 日志级别与格式
  - 调整 MINICODE_LOG_LEVEL 与 MINICODE_LOG_FORMAT 获取更详细的诊断信息。
- 反向代理配置
  - 检查 /api 与静态资源的转发规则，确保 WebSocket 与 SSE 正确透传。

章节来源
- [internal/server/server.go:250-269](file://internal/server/server.go#L250-L269)
- [internal/cli/root.go:51-79](file://internal/cli/root.go#L51-L79)

## 结论
通过单二进制与内嵌前端的设计，MiniCode 非常适合容器化部署。结合 docker-compose 与反向代理，可实现高可用与易维护的生产环境。重点在于正确配置数据持久化、环境变量与网络策略，并根据需要启用日志与监控能力。

## 附录
- 快速启动
  - 使用默认端口 9595 启动服务，浏览器访问 http://localhost:9595。
- 开发调试
  - 前端开发服务器默认代理 /api 到 localhost:9595，便于本地联调。

章节来源
- [README.md:15-40](file://README.md#L15-L40)
- [web/vite.config.ts:13-22](file://web/vite.config.ts#L13-L22)