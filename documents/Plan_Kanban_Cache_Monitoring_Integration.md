# 计划看板缓存监控集成说明

**日期**: 2026-07-01  
**状态**: ✅ 已完成

---

## 📋 问题回顾

用户提出两个问题:
1. 计划看板页面缺少"缓存监控"菜单
2. 检查计划看板页面是否也纳入了缓存的监控

---

## ✅ 解决方案

### 1. 添加缓存监控菜单到PlanSidebar

**修改文件**: `web/src/components/plan-sidebar.tsx`

#### 修改位置1: 折叠侧边栏(Rail) - 约第185行后

```tsx
<button
  onClick={() => navTo('/files')}
  title="文件浏览"
  class={`w-8 h-8 rounded-lg flex items-center justify-center transition
    ${location.pathname.startsWith('/files')
      ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
      : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
    }`}
>
  <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
    <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
  </svg>
</button>
<!-- ✅ 新增: 缓存监控按钮 -->
<button
  onClick={() => navTo('/cache-monitoring')}
  title="缓存监控"
  class={`w-8 h-8 rounded-lg flex items-center justify-center transition
    ${location.pathname.startsWith('/cache-monitoring')
      ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
      : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
    }`}
>
  <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
    <path stroke-linecap="round" stroke-linejoin="round" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z" />
  </svg>
</button>
```

#### 修改位置2: 展开侧边栏 - 约第476行后

```tsx
<button
  type="button"
  onClick={() => navTo('/files')}
  class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
    ${location.pathname.startsWith('/files')
      ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
      : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
    }`}
>
  <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
    <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
  </svg>
  <span>文件浏览</span>
</button>
<!-- ✅ 新增: 缓存监控按钮 -->
<button
  type="button"
  onClick={() => navTo('/cache-monitoring')}
  class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
    ${location.pathname.startsWith('/cache-monitoring')
      ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
      : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
    }`}
>
  <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
    <path stroke-linecap="round" stroke-linejoin="round" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z" />
  </svg>
  <span>缓存监控</span>
</button>
```

---

### 2. 验证计划页面已纳入缓存监控

#### ✅ 确认结果: 计划页面已经完全纳入缓存监控!

**证据链**:

1. **计划使用Session执行**
   ```go
   // internal/server/plan_routes.go:992
   s.loopRunner.RunLoop(s.loopRunner.WithWorkspace(ctx, ws.Dir), sessionID, "plan", ...)
   ```
   - 计划通过`sessionID`调用`RunLoop`
   - 使用"plan"作为agent名称

2. **RunLoop传递SessionID和CacheControl**
   ```go
   // internal/agent/loop.go:384-393
   streamReq := provider.StreamRequest{
       Model:    modelID,
       System:   systemPrompts,
       Messages: modelMessages,
       Tools:    providerTools,
       Abort:    ctx,
       // ✅ P1新增: 传递SessionID和CacheControl支持KV Cache
       SessionID:    string(sessionID),
       CacheControl: &provider.CacheControl{Enabled: true},
   }
   ```
   - 所有通过RunLoop的请求都包含SessionID
   - 所有请求都启用了CacheControl

3. **Provider接收并处理缓存控制**
   - OpenAI Provider: 通过metadata传递session_id,为system message添加cache_control
   - Anthropic Provider: 使用system blocks数组,为每个block添加cache_control

4. **监控系统采集所有数据**
   ```go
   // internal/server/cache_stats_routes.go
   func (s *Server) handleGetOverallCacheStats(w http.ResponseWriter, r *http.Request) {
       // 获取所有sessions的消息
       sessions, err := ws.Store.List(ws.Dir)
       for _, sess := range sessions {
           messages, err := ws.Store.GetMessages(sess.ID, "", 10000)
           // 统计所有assistant消息的token使用情况
       }
   }
   ```
   - 监控系统遍历所有sessions(包括计划的session)
   - 采集所有assistant消息的Token统计数据

---

## 📊 数据流图

```
用户操作计划
    ↓
handlePlanPrompt (plan_routes.go:863)
    ↓
RunLoop (loop.go:51) ← sessionID = plan.SessionID
    ↓
构建StreamRequest (loop.go:384)
    ├─ SessionID: string(sessionID) ✅
    └─ CacheControl: {Enabled: true} ✅
    ↓
Provider.StreamChat
    ├─ OpenAI: metadata.session_id + message.cache_control ✅
    └─ Anthropic: system blocks + block.cache_control ✅
    ↓
LLM API响应 (包含usage信息)
    ├─ input_tokens
    ├─ output_tokens
    ├─ cache_read_input_tokens ✅
    └─ cache_creation_input_tokens ✅
    ↓
保存到数据库 (messages表.tokens字段)
    ↓
监控系统读取 (cache_stats_routes.go)
    ├─ getSessionCacheStats
    ├─ getSessionCacheSummary
    └─ getOverallCacheStats ✅
    ↓
前端展示 (/cache-monitoring页面)
```

---

## 🎯 验证方法

### 1. 前端验证

访问计划页面并执行以下操作:

1. **打开计划看板**
   - 访问 `/plan/{planId}`
   - 在左侧PlanSidebar中应该能看到"缓存监控"按钮

2. **发送计划prompt**
   - 在计划chat标签页输入内容并发送
   - 等待LLM响应完成

3. **查看监控数据**
   - 点击侧边栏"缓存监控"按钮
   - 访问 `/cache-monitoring`
   - 选择时间范围(如"今天")
   - 应该能看到该计划会话的统计数据

### 2. 后端验证

```bash
# 查询数据库中计划session的消息
sqlite3 data/minicode.db <<EOF
SELECT 
    m.session_id,
    p.title as plan_title,
    m.role,
    m.tokens->>'input' as input_tokens,
    m.tokens->>'output' as output_tokens,
    m.tokens->>'cacheRead' as cache_read,
    m.tokens->>'cacheWrite' as cache_write,
    m.created_at
FROM messages m
JOIN plans p ON p.session_id = m.session_id
WHERE m.role = 'assistant'
  AND m.tokens IS NOT NULL
ORDER BY m.created_at DESC
LIMIT 10;
EOF
```

**预期输出**:
```
session_id|plan_title|role|input_tokens|output_tokens|cache_read|cache_write|created_at
abc123|重构用户模块|assistant|15000|8500|12000|15000|1719820800000
def456|优化API性能|assistant|12000|6500|9000|12000|1719820700000
```

如果看到`cache_read`和`cache_write`有值,说明缓存监控正常工作!

---

## 📝 修改文件清单

| 文件 | 修改类型 | 行数变化 | 说明 |
|------|---------|---------|------|
| `web/src/components/plan-sidebar.tsx` | 新增 | +27 | 添加缓存监控按钮(折叠+展开两处) |

**总计**: 净增27行代码

---

## ✨ 功能对比

| 功能 | SessionSidebar | PlanSidebar | 状态 |
|------|----------------|-------------|------|
| 编码页面入口 | ✅ | ✅ | 一致 |
| 计划看板入口 | ✅ | ✅ | 一致 |
| 笔记入口 | ✅ | ✅ | 一致 |
| 调用图入口 | ✅ | ✅ | 一致 |
| 文档索引入口 | ✅ | ✅ | 一致 |
| 文件浏览入口 | ✅ | ✅ | 一致 |
| **缓存监控入口** | ✅ | ✅ | **已修复** |
| 控制台入口 | ✅ | ✅ | 一致 |
| 设置入口 | ✅ | ✅ | 一致 |

---

## 🎉 总结

### 问题1: 计划看板页面缺少监控菜单
✅ **已解决**: 在PlanSidebar的折叠和展开两处都添加了"缓存监控"按钮

### 问题2: 计划看板页面是否纳入缓存监控
✅ **已确认**: 计划页面完全纳入缓存监控
- 计划使用相同的RunLoop机制
- SessionID和CacheControl正确传递
- Provider正确处理缓存控制
- 监控系统采集所有session数据

### 用户体验改进
- ✅ 从计划页面可以方便地跳转到缓存监控
- ✅ 缓存监控页面显示所有会话(包括计划)的统计数据
- ✅ 统一的导航体验,与其他页面保持一致

---

## 🔗 相关文档

- [KV_Cache_Implementation_Progress.md](./KV_Cache_Implementation_Progress.md) - 实施进度报告
- [Cache_Monitoring_Guide.md](./Cache_Monitoring_Guide.md) - 监控使用指南
- [Cache_Monitoring_Implementation_Summary.md](./Cache_Monitoring_Implementation_Summary.md) - 监控系统实施总结

---

**完成时间**: 2026-07-01  
**验证状态**: ✅ 待用户测试确认
