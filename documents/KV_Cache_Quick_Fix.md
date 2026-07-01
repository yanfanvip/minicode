# KV Cache优化 - 快速执行指南

## 🎯 核心问题

**System Prompt不稳定导致KV Cache完全失效!**

```go
// ❌ 当前代码 (internal/agent/loop.go:1675)
now := time.Now().Format("Mon Jan 2 15:04:05 MST 2006")
prompt := fmt.Sprintf(`...Current date: %s`, now)
```

**后果**: 
- Step 1: `Current date: Mon Jul 1 10:00:00 CST 2026`
- Step 2: `Current date: Mon Jul 1 10:00:05 CST 2026` (5秒后)
- **结果**: System prompt hash值改变,KV Cache完全失效!

---

## 🔴 P0修复(立即执行,30分钟)

### 步骤1: 移除时间戳

**文件**: `internal/agent/loop.go`  
**位置**: `buildSystemPrompt` 函数 (约1675行)

```go
// 修改前
func buildSystemPrompt(...) string {
    now := time.Now().Format("Mon Jan 2 15:04:05 MST 2006")
    prompt := fmt.Sprintf(`%s

Working directory: %s
Platform: %s/%s
Current date: %s`, a.System, workDir, runtime.GOOS, runtime.GOARCH, now)
    // ...
}

// 修改后
func buildSystemPrompt(...) string {
    // 删除时间戳相关代码
    prompt := fmt.Sprintf(`%s

Working directory: %s
Platform: %s/%s`, a.System, workDir, runtime.GOOS, runtime.GOARCH)
    // 移除了 "Current date: %s"
    // ... 其余保持不变
}
```

### 步骤2: (可选)将日期注入到User Message

**文件**: `internal/agent/loop.go`  
**位置**: `toProviderMessages` 函数

```go
func toProviderMessages(messages []*session.MessageWithParts, memoryText string) []provider.ModelMessage {
    var result []provider.ModelMessage
    
    for i, msg := range messages {
        providerMsg := provider.ModelMessage{
            Role: msg.Info.Role,
        }
        
        // 如果是第一个user message,添加当前日期
        if i == 0 && msg.Info.Role == "user" {
            currentDate := time.Now().Format("2006-01-02")
            var originalContent string
            json.Unmarshal(msg.Parts[0].Data, &originalContent)
            
            datedContent := fmt.Sprintf("[Current date: %s]\n\n%s", currentDate, originalContent)
            providerMsg.Content, _ = json.Marshal(datedContent)
        } else {
            providerMsg.Content = msg.Parts[0].Data
        }
        
        result = append(result, providerMsg)
    }
    
    return result
}
```

---

## ✅ P0修复后的预期效果

| 指标 | 修复前 | 修复后 | 提升 |
|------|--------|--------|------|
| **KV Cache命中率** | <10% | 30-40% | **3-4倍** |
| **响应时间** | 基准 | -20~30% | 显著降低 |
| **System稳定性** | ❌ 每次变化 | ✅ 完全稳定 | Cache可用 |

**关键收益**: 
- ✅ System prompt在多次请求中完全相同
- ✅ KV Cache可以正常工作
- ✅ 日期信息仍然可用(在user message中)
- ✅ 无需等待其他优化即可看到明显改善

---

## 📋 后续优化路线

### 🟡 P1 - SessionID + Cache Control (1-2天)
- 扩展StreamRequest结构
- 修改OpenAI/Anthropic Provider支持cache_control
- 传递SessionID让Provider识别会话

### 🟢 P2 - 模型感知压缩 (2-3天)
- 根据模型类型采用不同压缩策略
- 使用专用summarizer模型降低成本
- 分离Stable/Dynamic System

### 🔵 P3 - Message连续性 + 监控 (3-5天)
- 优化Message截断策略
- 建立Cache命中率监控
- A/B测试持续优化

---

## 📚 完整文档

详细分析和完整方案请查看:
- [KV_Cache_Optimization_Plan.md](./KV_Cache_Optimization_Plan.md) - 完整优化方案
- [Prompt_Cache_Compatibility_Analysis.md](./Prompt_Cache_Compatibility_Analysis.md) - 兼容性分析

---

## 🚀 立即开始

```bash
# 1. 打开文件
code internal/agent/loop.go

# 2. 找到 buildSystemPrompt 函数 (约1675行)

# 3. 删除这两行:
#    now := time.Now().Format("Mon Jan 2 15:04:05 MST 2006")
#    Current date: %s

# 4. 保存并重新编译
go build

# 5. 测试验证
#    - 启动服务
#    - 进行多轮对话
#    - 观察日志中的cache_read_tokens是否增加
```

---

**版本**: v1.0  
**创建日期**: 2026-07-01  
**优先级**: 🔴 P0 (最高优先级)  
**预计耗时**: 30分钟
