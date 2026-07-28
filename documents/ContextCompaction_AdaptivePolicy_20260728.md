# 自适应上下文压缩策略

- 日期：2026-07-28
- 范围：Provider 窗口元数据、`internal/agent` 分级压缩、KV Cache 分层编排、监控事件

## 1. 目标

上下文压缩按模型**有效上下文窗口**自动缩放，支持最小 64K、128K、256K、512K、1M
及更大窗口。压缩作用于发送给模型的请求快照，不删除数据库中的原始消息与
`OriginalOutput`，从而保留 UI 历史、重试和审计能力。

## 2. 窗口元数据优先级

统一解析入口：`provider.ResolveContextWindow`。

优先级（高 → 低）：

1. 用户覆盖（`model_preference.context_window_tokens`）
2. Provider 实时元数据（OpenRouter `context_length`、Ollama `/api/show` 等）
3. 精确静态目录（`models_catalog.go`）
4. 模型家族启发式
5. 默认 128K

来源标记：`override` / `provider` / `catalog` / `heuristic` / `default`。
禁止用 `==128000` 哨兵判断“未解析”。

Ollama：有配置时使用 `min(num_ctx, architecture_context_length)`；探测失败保留上次有效记录。

## 3. 分级策略

设模型上下文窗口为 `W`（最小主动管理窗口 64K；低于 64K 仅保留 Provider 超限应急 Force）。

默认比例（64K 与 ≥512K）：`30% / 50% / 70%`，强制目标 `20%W`。  
**128K～511K（含 128K、256K）提高触发点**：`40% / 60% / 80%`，强制目标 `25%W`。

| Tier | 默认水位 | 128K/256K 水位 | 行为 | KV Cache |
|------|----------|----------------|------|----------|
| 0 | `<30%W` | `<40%W` | 字节级零修改 | 完全保留 |
| 1 | `30%～50%W` | `40%～60%W` | 小压缩：最近 N 条保留完整参数；更早只读链整段删除；旧 write 参数折叠 | 尽量保留稳定前缀 |
| 2 | `50%～70%W` | `60%～80%W` | 先小压缩，再 Summary 大压缩并删除已摘要旧轮次 | **允许一次 reset** |
| 3 / Force | `≥70%W` 或 `Force` | `≥80%W` 或 `Force` | 同一 Summary 流程，循环收敛到目标水位 | **允许一次 reset** |

1M 窗口对应 300K / 500K / 700K，强制目标 200K。  
128K 对应约 51K / 77K / 102K → 32K；256K 对应约 102K / 154K / 205K → 64K。

分档始终使用完整请求估算：

```text
BaseSystem + SessionSummary + Messages + ToolSchema + Images
```

### 容量参数表

| 窗口 | Tool Exchange 保留 | 工具 token 预算 | L1 字符上限 |
|------|-------------------|-----------------|------------|
| 64K | 3 | ~8K | ~6K |
| 128K | 4 | ~20K | ~10K |
| 256K | 5 | ~40K | ~16K |
| 512K | 6 | ~80K | ~24K |
| 1M | 8 | ~160K | ~40K |
| >1M | ≤12 | 按比例+硬顶 | 按比例+硬顶 |

## 4. KV Cache 分层编排

请求前缀形态：

```text
[稳定 L0][不可变 SummaryCheckpoint][稳定 RecentTail][仅追加的当前 Turn]
```

- **小压缩**：不创建 summary epoch；同 turn 不二次改写已发送 Tool Result；后台 prune 在 turn 边界且需达到最小回收阈值。
- **大压缩**：允许 cache reset；原子切换 `compaction_epoch`；新 checkpoint 不可变；之后普通对话只追加。
- **关闭**固定“每 2 turn 更新 L1”；Summary 仅 Tier2/3/Force/用户主动 compact。

轻量指标：`stable_prefix_hash`、`stable_prefix_tokens`、`compaction_epoch`、`prefix_hash_changed`、`cache_reset`。

## 5. 强制压缩收敛

每轮截断后重新估算，最多 8 轮，直到约 `20%W` 或只剩协议安全最小上下文。
固定开销本身超过目标时记录 `hard-limit-target-unreachable`。

## 6. 监控口径

`compaction_event` 扩展字段：

- `tier` / `context_window_tokens` / `context_window_source`
- `cache_reset` / `stable_prefix_tokens` / `prefix_hash` / `compaction_epoch`

reason 标签：

- `tool-pruning` / `tool-compression`
- `soft-limit-llm` / `soft-limit-truncate` / `hard-limit-truncate`
- `hard-limit-target-unreachable`

验收：小压缩尽量保留 L0；大压缩允许当次 miss；大压缩后第二及后续普通请求 `stable_prefix_hash` 稳定。

## 7. Token 估算

- ASCII/代码：约 4 字符/token
- CJK：约 1.2 token/字符
- 其他 Unicode：约 0.8 token/字符

## 8. 回滚说明

- 关闭主动分级：将窗口覆盖到 `<64K` 或回退迁移 `044`/`043` 相关列（保留旧 soft-limit 路径不推荐）。
- 仅回退监控：可忽略新增列读取；写入路径依赖迁移 `044_compaction_event_observability.sql`。
- 前端：模型设置中的窗口覆盖清空后恢复 Provider/catalog 解析。

## 9. 测试

- Provider：优先级、显式 128K、OpenRouter `context_length`、Ollama `num_ctx`/`context_length`
- Agent：64K～2M 阈值、Tier1 结构保留、Tier2/3、Force≡Tier3、容量 knobs、prefix hash
- Store：窗口覆盖与 compaction 事件字段持久化
