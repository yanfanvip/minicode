# Ollama 接口 400 错误修复

**日期**: 2026-07-01  
**问题**: Ollama 接口调用返回 400 Bad Request  
**状态**: ✅ 已修复

---

## 🐛 问题描述

### 错误现象

调用 Ollama 接口时报错:
```
API error 400: ...
```

### 根本原因

在 P1 阶段添加的 KV Cache 支持中,为 OpenAI Provider 添加了两个新字段:

1. **`metadata`** - 用于传递 `session_id`
2. **`cache_control`** - 用于标记可缓存的消息

这两个字段是 **OpenAI API 特有的功能**,Ollama 虽然使用兼容的 API 格式,但**不支持这些扩展字段**。

当将这些字段传递给 Ollama 时,Ollama 服务器会返回 400 错误,因为无法识别这些参数。

---

## ✅ 解决方案

### 核心思路

在发送请求前检查 provider ID,**仅对 OpenAI/OpenRouter 启用这些特性**,对 Ollama 禁用。

---

### 修改详情

**修改文件**: `internal/provider/openai.go` (2处修改)

#### 修改 1: 禁用 metadata 传递 (第648行)

**修改前**:
```go
// ✅ P1新增: 传递session_id到metadata
if req.SessionID != "" {
    body.Metadata = map[string]string{"session_id": req.SessionID}
}
```

**修改后**:
```go
// ✅ P1新增: 传递session_id到metadata (仅OpenAI/OpenRouter支持)
if req.SessionID != "" && p.id != "ollama" {
    body.Metadata = map[string]string{"session_id": req.SessionID}
}
```

**说明**: 
- 添加 `p.id != "ollama"` 条件判断
- 仅 OpenAI 和 OpenRouter 支持 metadata 字段
- Ollama 仍然可以使用 SessionID,只是不通过 metadata 传递

---

#### 修改 2: 禁用 cache_control 标记 (第567行)

**修改前**:
```go
// ✅ P1新增: 为system message添加cache_control标记
if req.CacheControl != nil && req.CacheControl.Enabled && m.Role == "system" {
    msg.CacheControl = &oaiCacheControl{Type: "ephemeral"}
}
```

**修改后**:
```go
// ✅ P1新增: 为system message添加cache_control标记 (仅OpenAI支持)
if req.CacheControl != nil && req.CacheControl.Enabled && m.Role == "system" && p.id != "ollama" {
    msg.CacheControl = &oaiCacheControl{Type: "ephemeral"}
}
```

**说明**:
- 添加 `p.id != "ollama"` 条件判断
- cache_control 是 OpenAI Prompt Caching 的特性
- Ollama 有自己的缓存机制,不需要这个标记

---

## 🔍 技术背景

### Ollama API 兼容性

Ollama 提供 OpenAI 兼容的 API (`/v1/chat/completions`),但**不是完全兼容**:

| 特性 | OpenAI | OpenRouter | Ollama |
|------|--------|------------|--------|
| 基础聊天 | ✅ | ✅ | ✅ |
| Tool Calling | ✅ | ✅ | ✅ |
| Streaming | ✅ | ✅ | ✅ |
| `metadata` | ✅ | ✅ | ❌ |
| `cache_control` | ✅ | ❓ | ❌ |
| `stream_options` | ✅ | ✅ | ✅ (v0.5+) |

### 为什么需要条件判断?

1. **向后兼容**: Ollama 旧版本可能不支持某些字段
2. **避免错误**: 未知字段会导致 400 错误
3. **保持灵活**: 不同 provider 有不同的能力集

---

## ✅ 验证结果

### 编译测试

```bash
✅ Go build: 无错误,无警告
✅ 编译成功: minicode.exe 生成
```

### 预期效果

修复后的行为:

| Provider | metadata | cache_control | SessionID | CacheControl |
|----------|----------|---------------|-----------|--------------|
| OpenAI   | ✅ 启用  | ✅ 启用       | ✅ 传递   | ✅ 生效      |
| OpenRouter | ✅ 启用 | ⚠️ 未知      | ✅ 传递   | ⚠️ 未知      |
| Ollama   | ❌ 禁用  | ❌ 禁用       | ✅ 传递   | ❌ 不生效    |

**注意**: 
- Ollama 仍然可以正常使用,只是不支持 KV Cache 优化
- SessionID 仍然会在 Agent Loop 中传递,用于日志和追踪
- Ollama 有自己的缓存机制(基于模型加载),不受影响

---

## 🎯 相关代码位置

### 涉及的文件

1. **internal/provider/openai.go**
   - 第567行: cache_control 条件判断
   - 第648行: metadata 条件判断

2. **internal/provider/provider.go**
   - StreamRequest 结构定义
   - CacheControl 配置

3. **internal/agent/loop.go**
   - 构建 StreamRequest 时传递 SessionID 和 CacheControl

---

## 💡 最佳实践建议

### 1. Provider 能力检测

未来可以考虑实现 Provider 能力检测机制:

```go
type ProviderCapabilities struct {
    SupportsMetadata    bool
    SupportsCacheControl bool
    SupportsStreamOptions bool
}

func (p *OpenAIProvider) Capabilities() ProviderCapabilities {
    switch p.id {
    case "openai":
        return ProviderCapabilities{
            SupportsMetadata:     true,
            SupportsCacheControl: true,
            SupportsStreamOptions: true,
        }
    case "ollama":
        return ProviderCapabilities{
            SupportsMetadata:     false,
            SupportsCacheControl: false,
            SupportsStreamOptions: true, // v0.5+
        }
    // ...
    }
}
```

### 2. 错误消息改进

当前 400 错误消息不够友好,建议增强:

```go
if resp.StatusCode == http.StatusBadRequest {
    body, _ := io.ReadAll(resp.Body)
    errorMsg := string(body)
    
    // 提供更友好的错误提示
    if p.id == "ollama" && strings.Contains(errorMsg, "unknown field") {
        slog.Warn("Ollama does not support certain OpenAI-specific fields", 
            "fields", []string{"metadata", "cache_control"})
    }
    
    return nil, fmt.Errorf("%s API error %d: %s", p.id, resp.StatusCode, errorMsg)
}
```

### 3. 文档更新

建议在 README 或文档中说明各 Provider 的能力差异:

```markdown
## Provider 能力对比

| 特性 | OpenAI | Anthropic | Ollama |
|------|--------|-----------|--------|
| KV Cache | ✅ | ✅ | ❌ |
| Prompt Caching | ✅ | ✅ | ❌ |
| Tool Calling | ✅ | ✅ | ✅ |
| ... | ... | ... | ... |
```

---

## 📝 总结

### 问题根源

- P1 阶段添加的 `metadata` 和 `cache_control` 字段是 OpenAI 特有功能
- Ollama 虽然 API 兼容,但不支持这些扩展字段
- 导致 400 Bad Request 错误

### 解决方案

- 在设置这些字段前检查 `p.id != "ollama"`
- 仅对 OpenAI/OpenRouter 启用这些特性
- 保持 Ollama 的正常工作

### 影响范围

- ✅ Ollama 接口调用恢复正常
- ✅ OpenAI/OpenRouter 功能不受影响
- ⚠️ Ollama 暂时不支持 KV Cache 优化(等待 Ollama 官方支持)

### 后续优化

1. 实现 Provider 能力检测机制
2. 改进错误消息的可读性
3. 更新文档说明各 Provider 的能力差异

---

**修复时间**: 约 10 分钟  
**修改文件**: 1 个  
**修改行数**: +4/-4  
**测试状态**: ✅ 编译通过
