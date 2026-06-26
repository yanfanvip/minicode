# 统一数据目录（--data-dir）

## 用途

通过启动参数 `--data-dir` 或环境变量 `MINICODE_DATA_DIR` 指定 MiniCode 的统一数据根目录，将全局配置、数据库与业务数据集中存放，便于 Docker 挂载、备份与迁移。

## 用法

```bash
# 启动服务
minicode serve --data-dir /var/lib/minicode

# 或使用环境变量
export MINICODE_DATA_DIR=/var/lib/minicode
minicode serve

# 其他命令同样支持
minicode plan --data-dir /var/lib/minicode
minicode run --data-dir /var/lib/minicode "explain this repo"
minicode index --data-dir /var/lib/minicode
```

未指定时保持原有行为：

- 工作区数据：`<项目>/.minicode/`
- 全局配置：`~/.minicode/config.db`、`~/.minicode/memory.db`

## 目录结构（指定 --data-dir 时）

```
<data-dir>/
  config.db       # 全局配置（Provider API Key、Memory、Search、Call Graph Agent 等）
  minicode.db       # 工作区数据库（会话、Call Graph、Doc Index、Notes 元数据、Plan、Task）
  memory.db       # Agentic Memory 知识图谱
  notes/          # 笔记 Markdown 文件
  archives/       # 已归档计划
  worktrees/      # Plan 模式 Git worktree
  chain-merges/   # 链式合并临时 worktree
  embed-model/    # 本地 embedding 模型缓存
```

## API

`GET /api/path` 与 `GET /api/config` 响应中会包含 `state` / `stateDir`；启用统一目录时额外返回 `dataDir` 字段。

## 实现

## Embedding 配置

启动时**不再**预下载 ONNX 模型。在 **设置 → 通用 → Agent 记忆** 中：

- 选择 Embedding 提供商：内置 / OpenAI / OpenRouter / Ollama / OpenAI 兼容 / 自定义
- 远程提供商需在 **设置 → 模型** 中配置 API Key（与聊天模型共用）
- 内置模型（bge-small-zh-v1.5）仅在首次使用时从 [hf-mirror.com](https://hf-mirror.com/) 下载约 90MB 权重

切换 Embedding 提供商或模型后会自动重建向量索引。
