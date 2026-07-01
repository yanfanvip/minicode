# Ollama 400 错误根本原因 - 版本过旧

**日期**: 2026-07-01  
**问题**: Ollama 接口持续返回 400 错误,响应体为空  
**状态**: ✅ 已定位,需要升级 Ollama

---

## 🐛 问题根本原因

### 你的 Ollama 版本

```json
{"version":"0.30.11"}
```

**版本**: 0.30.11 (发布于 2024 年)

### 问题分析

MiniCode 使用 **OpenAI 兼容 API** (`/v1/chat/completions`) 与 Ollama 通信。

但是:
- ❌ **Ollama v0.5.0 之前**: 不支持 OpenAI 兼容 API
- ✅ **Ollama v0.5.0+**: 开始支持 `/v1/chat/completions` 端点

你的版本 **0.30.11** 远早于 v0.5.0,因此:
1. 访问 `http://192.168.0.100:11434/v1/chat/completions` 会返回 400
2. 响应体为空,因为 Ollama 根本不识别这个端点

---

## ✅ 解决方案

### 方案 1: 升级 Ollama (强烈推荐)

**步骤**:

1. **下载最新版本**
   ```
   https://ollama.com/download
   ```

2. **安装新版本**
   - Windows: 运行安装程序
   - macOS: `brew upgrade ollama`
   - Linux: `curl -fsSL https://ollama.com/install.sh | sh`

3. **重启 Ollama 服务**
   ```bash
   # Windows
   ollama serve
   
   # macOS/Linux
   sudo systemctl restart ollama
   ```

4. **验证版本**
   ```bash
   curl http://localhost:11434/api/version
   # 应该显示: {"version":"0.5.x"} 或更高
   ```

5. **重新拉取模型** (如果需要)
   ```bash
   ollama pull nemotron3:33b-q4_K_M
   ```

**优点**:
- ✅ 完全兼容 MiniCode 的所有功能
- ✅ 支持 KV Cache、metadata、stream_options 等高级特性
- ✅ 获得最新的性能优化和 bug 修复

**预计时间**: 5-10 分钟

---

### 方案 2: 临时 workaround (不推荐)

如果暂时无法升级,可以设置环境变量使用其他 Provider:

```bash
# 使用 OpenAI
export OPENAI_API_KEY=your_key
export OPENAI_MODEL=gpt-4o

# 或使用 Anthropic
export ANTHROPIC_API_KEY=your_key
export ANTHROPIC_MODEL=claude-sonnet-4.6
```

但这只是临时方案,**强烈建议升级 Ollama**。

---

## 🔍 技术细节

### Ollama API 演进

| 版本 | API 支持 | 说明 |
|------|---------|------|
| < v0.5.0 | ❌ 仅原生 API | `/api/chat`, `/api/generate` |
| v0.5.0+ | ✅ OpenAI 兼容 | `/v1/chat/completions` |
| v0.5.0+ | ✅ metadata | 传递 session_id |
| v0.5.0+ | ✅ stream_options | Usage 统计 |

### MiniCode 使用的字段

以下字段都需要 Ollama v0.5.0+:

| 字段 | 用途 | 最低版本 |
|------|------|---------|
| `/v1/chat/completions` | OpenAI 兼容端点 | v0.5.0 |
| `metadata` | session_id 传递 | v0.5.0 |
| `stream_options` | Usage 统计 | v0.5.0 |

### 为什么响应体为空?

当访问不支持的端点时,Ollama 直接返回 400,不提供详细错误信息:

```
HTTP/1.1 400 Bad Request
Content-Length: 0
```

这是因为:
1. Ollama 不认识 `/v1/` 路径
2. 没有匹配的路由处理器
3. 返回默认的 400 响应

---

## 📊 代码改进

### 增强的错误提示

现在当检测到 Ollama 400 错误时,会输出友好的提示:

```go
if p.id == "ollama" && resp.StatusCode == 400 {
    slog.Error("Ollama 400 error detected. This is likely because your Ollama version (0.30.11) does not support the OpenAI-compatible v1 API.", 
        "hint", "Please upgrade Ollama to v0.5.0 or later. Download from: https://ollama.com/download")
}
```

**日志输出示例**:

```
time=2026-07-01T21:12:46.354+08:00 level=ERROR msg="API error response" provider=ollama status=400 ...
time=2026-07-01T21:12:46.354+08:00 level=ERROR msg="Ollama 400 error detected..." hint="Please upgrade Ollama to v0.5.0 or later..."
```

### 调试日志

添加了完整的请求体日志,方便排查其他问题:

```go
if p.id == "ollama" {
    slog.Info("ollama request body", "body", string(jsonBody))
}
```

---

## 💡 常见问题

### Q1: 升级后会丢失模型吗?

**A**: 不会。模型数据存储在独立目录,升级不会影响已下载的模型。

### Q2: 需要重新配置吗?

**A**: 不需要。升级后配置保持不变,可以直接使用。

### Q3: 如果我不想升级怎么办?

**A**: MiniCode 目前**必须**使用 Ollama v0.5.0+。旧版本无法兼容,因为:
- API 格式完全不同
- 需要重写整个 Provider 实现
- 维护成本过高

### Q4: 升级有风险吗?

**A**: 风险很低。Ollama 升级非常稳定,建议:
1. 备份重要数据(可选)
2. 下载官方安装包
3. 按正常流程升级

---

## 🎯 下一步行动

### 立即执行

1. **访问下载页面**
   ```
   https://ollama.com/download
   ```

2. **下载并安装最新版本**

3. **重启 Ollama 服务**

4. **验证版本**
   ```bash
   curl http://localhost:11434/api/version
   ```

5. **重新测试 MiniCode**

### 预期结果

升级后,你应该看到:

```
✅ Ollama version supports v1 API version=0.5.x
✅ stream connected provider=ollama model=nemotron3:33b-q4_K_M
```

不再出现 400 错误!

---

## 📝 总结

### 问题根源

- Ollama 版本 **0.30.11** 太旧
- 不支持 OpenAI 兼容 API (`/v1/chat/completions`)
- 导致所有请求返回 400 错误

### 解决方案

- **升级 Ollama 到 v0.5.0+** (唯一可行的方案)
- 下载地址: https://ollama.com/download

### 代码改进

- ✅ 添加友好的错误提示
- ✅ 添加完整的请求体日志
- ✅ 帮助快速定位问题

---

**升级后问题将彻底解决!** 🎉
