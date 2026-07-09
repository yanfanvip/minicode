# 上下文压缩诊断指南

## 问题描述

用户报告:上下文压缩似乎运行了,但是上下文长度并未减少。

## 可能的原因

### 1. Token估算不准确

**位置**: [context_budget.go#L157-L162](file://d:\workspaces\minicode/internal/agent/context_budget.go#L157-L162)

```go
func estimateTextTokens(s string) int {
    if s == "" {
        return 0
    }
    return len(s)/4 + 1  // ❌ 粗糙的估算
}
```

**问题**:
- 使用 `len(s)/4 + 1` 估算token,对于中文可能不准确
- 中文通常1个字符=1-2个token,但这个公式假设4字节=1个token
- 可能导致 `TokensBefore` 和 `TokensAfter` 的估算偏差

### 2. SessionSummary 持续增长

**位置**: [compaction.go#L39-L48](file://d:\workspaces\minicode/internal/agent/compaction.go#L39-L48)

```go
func mergeCompactionSummary(existing, delta string) string {
    // ...
    return capCompactionSummaryText(existing + "\n\n---\n\n" + delta)
}
```

**问题**:
- 每次压缩都会将新的摘要追加到 `SessionSummary`
- 虽然有 `MaxSessionSummaryChars = 32000` 的限制
- 但如果摘要本身很长,即使消息减少了,总token数可能没减少

### 3. BaseSystem 过大

**位置**: [loop.go#L426](file://d:\workspaces\minicode/internal/agent/loop.go#L426)

```go
system := buildSystemPrompt(agent, workDir, dataDir, memoryEnabled, lr.CallGraphEnabled, 
    agentMDContent, memoryMDContent, mcpTools, vpW, vpH)
```

**问题**:
- `AGENT.md` (最大32KB) + `MEMORY.md` (最大64KB) = 96KB
- 加上MCP工具描述等,System Prompt可能非常大
- 即使消息被压缩,System部分仍然很大

### 4. 压缩策略配置不当

**位置**: [context_budget.go](file://d:\workspaces\minicode/internal/agent/context_budget.go)

需要检查:
- `SoftLimitTokens` 是否设置过高
- `HardLimitTokens` 是否接近 Context Window
- `RecentBudgetTokens` 是否保留太多消息

## 诊断步骤

### 步骤1: 启用详细日志

重启服务后,观察以下日志输出:

#### ✅ 压缩执行日志
```
✅ 上下文压缩已执行
  session: ses_xxx
  reason: soft-limit-llm / hard-limit-truncate
  messages_before: XX
  tokens_before: XXXX
  tokens_after: XXXX
  reduction: XX.X%
```

**检查点**:
- `reduction` 应该 > 0%
- 如果 reduction ≈ 0%,说明压缩无效
- `messages_before` 应该 > `messages_after`

#### 📤 发送请求日志
```
📤 即将发送压缩后的请求
  session: ses_xxx
  actual_messages_count: XX
  session_summary_len: XXXX
  base_system_len: XXXX
```

**检查点**:
- `actual_messages_count` 应该比压缩前少
- `session_summary_len` 如果很大(>20KB),说明摘要过长
- `base_system_len` 如果很大(>50KB),说明System Prompt过大

#### ❌ 未压缩日志
```
❌ 未执行上下文压缩
  session: ses_xxx
  tokens: XXXX
  softLimit: XXXX
  hardLimit: XXXX
```

**检查点**:
- 如果 `tokens < softLimit`,说明未达到压缩阈值
- 可能需要降低 `SoftLimitTokens`

### 步骤2: 检查实际API调用

查看Provider层的Debug日志:

```
streaming chat request
  provider: xxx
  model: xxx
  body_bytes: XXXXX
  kv_cache: enabled/disabled
```

**检查点**:
- `body_bytes` 应该在压缩后明显减小
- 如果 `body_bytes` 没有减少,说明压缩未生效

### 步骤3: 分析压缩前后的对比

手动计算:

```
压缩前总大小 = BaseSystem + SessionSummary + Messages + Tools
压缩后总大小 = BaseSystem + SessionSummary' + Messages' + Tools
```

**预期**:
- `Messages'` 应该明显小于 `Messages`
- `SessionSummary'` 可能大于 `SessionSummary`(因为追加了新摘要)
- 总体应该减少

**如果未减少,可能原因**:
1. `SessionSummary` 增长抵消了 `Messages` 的减少
2. `BaseSystem` 占比太大,压缩消息效果不明显
3. Token估算不准确,实际减少了但估算没体现

## 解决方案

### 方案1: 优化Token估算(推荐)

**文件**: [context_budget.go](file://d:\workspaces\minicode/internal/agent/context_budget.go)

改进 `estimateTextTokens` 函数,使用更准确的估算:

```go
func estimateTextTokens(s string) int {
    if s == "" {
        return 0
    }
    // 更准确的估算: 中文约1.5 token/字符,英文约0.25 token/字符
    // 简化: 使用 UTF-8 字符数 * 1.3 作为估算
    runes := []rune(s)
    return int(float64(len(runes)) * 1.3) + 1
}
```

### 方案2: 限制 SessionSummary 增长

**文件**: [compaction.go](file://d:\workspaces\minicode/internal/agent/compaction.go)

当前已有 `capCompactionSummaryText` 限制为32KB,但可以:

1. **降低限制**: 从32KB降至16KB或20KB
2. **智能截断**: 保留最近的摘要,丢弃较早的
3. **定期清理**: 每N次压缩后重新生成完整摘要

### 方案3: 优化 System Prompt

**文件**: [loop.go](file://d:\workspaces\minicode/internal/agent/loop.go)

1. **缓存 AGENT.md/MEMORY.md**: ✅ 已实现
2. **精简 MCP 工具描述**: 使用简短描述
3. **条件加载**: 只在需要时加载大型配置

### 方案4: 调整压缩阈值

**文件**: [context_budget.go](file://d:\workspaces\minicode/internal/agent/context_budget.go)

根据模型调整 `ModelContextProfile`:

```go
// 示例: 对于 128K context window 的模型
profile := &ModelContextProfile{
    ContextWindowTokens: 128000,
    SoftLimitTokens:     80000,  // 62.5% 触发软限制
    HardLimitTokens:     110000, // 86% 触发硬限制
}
```

**建议比例**:
- SoftLimit: 60-70% of ContextWindow
- HardLimit: 85-90% of ContextWindow

### 方案5: 增强压缩策略

**文件**: [compaction.go](file://d:\workspaces\minicode/internal/agent/compaction.go)

1. **更激进的截断**: 减少 `RecentBudgetTokens`
2. **强制LLM摘要**: 即使失败也尝试,不要fallback到简单截断
3. **多轮压缩**: 如果一次压缩不够,进行多次

## 立即行动

### 1. 重启服务并测试

```bash
# 重启 minicode 服务
./minicode.exe

# 进行长时间对话(20+轮)
# 观察日志输出
```

### 2. 收集日志

查找以下关键日志:
- `✅ 上下文压缩已执行`
- `📤 即将发送压缩后的请求`
- `calling LLM` (包含 tokensEst)

### 3. 分析问题

根据日志判断:
- 压缩是否真的执行了?
- 消息数量是否减少了?
- Token估算是否准确?
- SessionSummary 是否过大?

### 4. 应用修复

根据诊断结果选择上述方案之一或多个组合应用。

## 监控指标

建议添加以下监控:

1. **压缩率**: `(TokensBefore - TokensAfter) / TokensBefore * 100%`
   - 目标: > 20%
   
2. **SessionSummary 占比**: `len(SessionSummary) / TotalTokens * 100%`
   - 目标: < 30%
   
3. **BaseSystem 占比**: `len(BaseSystem) / TotalTokens * 100%`
   - 目标: < 40%

4. **实际API请求大小**: `body_bytes`
   - 应该与估算值接近

## 相关文件

- [internal/agent/loop.go](file://d:\workspaces\minicode/internal/agent/loop.go) - 主循环和压缩调用
- [internal/agent/compaction.go](file://d:\workspaces\minicode/internal/agent/compaction.go) - 压缩逻辑
- [internal/agent/context_budget.go](file://d:\workspaces\minicode/internal/agent/context_budget.go) - Token估算和预算
- [internal/agent/token_opt.go](file://d:\workspaces\minicode/internal/agent/token_opt.go) - 工具输出优化
- [internal/provider/openai.go](file://d:\workspaces\minicode/internal/provider/openai.go) - API请求构建

## 总结

上下文压缩"运行但未减少"的可能原因:

1. ✅ **Token估算不准确** - 最可能的原因
2. ⚠️ **SessionSummary 持续增长** - 次要原因
3. ⚠️ **BaseSystem 过大** - 可能原因
4. ❌ **压缩策略配置不当** - 需要检查

通过新增的详细日志,可以准确诊断问题所在,然后应用相应的修复方案。
