# KV Cache 监控系统使用指南

## 📊 功能概览

KV Cache监控系统提供实时的缓存命中率跟踪和Token用量统计,帮助开发者优化LLM调用性能。

---

## 🎯 核心指标

### 1. 总体统计 (Overall Stats)

| 指标 | 说明 | 计算公式 |
|------|------|---------|
| **总请求数** | 选定时间范围内的API请求总数 | - |
| **平均缓存命中率** | 所有请求的平均cache hit rate | `Σ(cacheRead/inputTokens) / 请求数` |
| **总Token用量** | 输入+输出的Token总数 | `totalInputTokens + totalOutputTokens` |

### 2. 缓存详细统计

- **缓存读取 (Cache Read)**: 从缓存中直接读取的Token数量
- **缓存写入 (Cache Write)**: 首次请求时写入缓存的Token数量  
- **未命中 (Cache Miss)**: 需要重新计算的Token数量 = `inputTokens - cacheRead`

### 3. 模型使用排行

按模型维度统计:
- 请求次数
- 输入 Token
- 输出 Token
- 缓存读取 Token
- 思考 Token
- 平均缓存命中率

### 4. 小时分布图

可视化展示一天24小时的请求分布和缓存命中率趋势:
- 🟢 绿色: 高命中率 (≥70%)
- 🟡 黄色: 中等命中率 (40-70%)
- ⚪ 灰色: 低命中率 (<40%)

---

## 🔧 API接口

### 1. 获取整体统计数据

```http
GET /api/cache-stats/overall?range={timeRange}
```

**参数:**
- `range`: 时间范围 (`today`, `week`, `month`, `all`)

**响应示例:**
```json
{
  "totalSessions": 15,
  "totalRequests": 234,
  "totalInputTokens": 1250000,
  "totalOutputTokens": 890000,
  "totalReasoningTokens": 45000,
  "totalCacheRead": 875000,
  "totalCacheWrite": 125000,
  "avgCacheHitRate": 0.7,
  "timeRange": "week",
  "topModels": [
    {
      "model": "gpt-4o",
      "requestCount": 120,
      "totalInputTokens": 640000,
      "totalOutputTokens": 310000,
      "totalReasoningTokens": 45000,
      "totalCacheRead": 380000,
      "totalCacheWrite": 60000,
      "cacheHitRate": 0.75
    }
  ],
  "hourlyDistribution": [
    {"hour": 9, "requestCount": 45, "cacheHitRate": 0.8},
    {"hour": 10, "requestCount": 62, "cacheHitRate": 0.72}
  ]
}
```

### 2. 获取会话缓存统计

```http
GET /api/session/{sessionId}/cache-stats
```

**响应:** 返回该会话的所有消息级别的缓存统计数据数组

### 3. 获取会话缓存汇总

```http
GET /api/session/{sessionId}/cache-summary
```

**响应示例:**
```json
{
  "sessionId": "abc123",
  "title": "代码重构任务",
  "model": "gpt-4o",
  "totalRequests": 25,
  "totalInputTokens": 150000,
  "totalOutputTokens": 95000,
  "totalReasoningTokens": 12000,
  "totalCacheRead": 105000,
  "totalCacheWrite": 15000,
  "avgCacheHitRate": 0.7,
  "totalDuration": 0,
  "firstRequestAt": 1719820800000,
  "lastRequestAt": 1719907200000
}
```

---

## 🖥️ 前端页面访问

### 入口位置

在左侧边栏底部工具区域,点击 **"缓存监控"** 按钮进入监控页面。

### 页面URL

```
/cache-monitoring
```

### 页面功能

1. **时间范围选择器**: 快速切换今天/最近7天/最近30天/全部时间
2. **概览卡片**: 显示4个核心指标的实时数据
3. **缓存详情**: 展示Cache Read/Write/Miss的详细分布
4. **模型排行榜**: 展示请求数、输入、输出、缓存、思考与命中率
5. **小时分布图**: 交互式柱状图,鼠标悬停查看详细信息

---

## 📈 数据分析最佳实践

### 1. 识别缓存问题

**低命中率 (<40%) 的可能原因:**
- System Prompt不稳定(包含动态时间戳)
- 未传递SessionID
- Message历史频繁截断
- 缺少cache_control标记

**排查步骤:**
1. 切换到"今天"视图,观察实时数据
2. 检查具体会话的cache-stats
3. 对比不同模型的命中率差异

### 2. 优化效果验证

**实施P0修复后预期变化:**
- 缓存命中率从 <10% 提升到 70-85%
- 重复输入 Token 与未命中输入比例下降
- 响应时间减少 40-60%

**验证方法:**
1. 记录修复前的基准数据(一周平均值)
2. 部署修复后持续监控7天
3. 对比两个周期的avgCacheHitRate、totalInputTokens、totalCacheRead

### 3. 模型选型优化

通过"模型使用排行"发现:
- 哪些模型的缓存命中率最高
- 哪些模型的输入、输出、缓存与思考 Token 占比异常
- 是否需要调整默认模型配置

---

## 🔍 故障排查

### 问题1: 监控页面显示空白

**可能原因:**
- 后端服务未启动
- 数据库中无Token数据

**解决方法:**
```bash
# 检查后端日志
tail -f logs/server.log

# 验证数据库中有token数据
sqlite3 data/minicode.db "SELECT COUNT(*) FROM messages WHERE tokens IS NOT NULL;"
```

### 问题2: 缓存命中率始终为0

**可能原因:**
- Provider不支持缓存(如Ollama本地模型)
- 未启用Provider的缓存功能
- Token数据未正确采集

**检查清单:**
1. 确认使用的模型支持缓存(OpenAI GPT-4o, Anthropic Claude等)
2. 检查Provider配置中的cache_enabled选项
3. 查看session_routes.go中是否正确解析了usage信息

### 问题3: 小时分布图无数据

**可能原因:**
- 时间范围内无请求
- 时区设置不正确

**解决方法:**
- 切换到"全部时间"查看是否有历史数据
- 检查服务器时区与浏览器时区是否一致

---

## 🚀 未来扩展计划

### P1优先级
- [ ] 添加实时刷新功能(每30秒自动更新)
- [ ] 导出CSV/Excel报表功能
- [ ] 添加告警规则(命中率低于阈值时通知)

### P2优先级
- [ ] 对比不同工作空间的缓存效果
- [ ] 添加Token用量预测功能
- [ ] 添加异常 Token 消耗告警

### P3优先级
- [ ] 机器学习驱动的缓存优化建议
- [ ] A/B测试框架评估不同策略效果
- [ ] 自动生成优化报告

---

## 📝 技术实现细节

### 后端数据采集

数据来源: `internal/session/message.go` 中的 `TokenCounts` 结构

```go
type TokenCounts struct {
    Total      int `json:"total,omitempty"`
    Input      int `json:"input,omitempty"`
    Output     int `json:"output,omitempty"`
    Reasoning  int `json:"reasoning,omitempty"`
    CacheRead  int `json:"cacheRead,omitempty"`   // ← 关键指标
    CacheWrite int `json:"cacheWrite,omitempty"`  // ← 关键指标
}
```

### 前端数据可视化

使用原生CSS Flexbox实现柱状图,避免引入重型图表库:
- 响应式设计,自适应容器宽度
- CSS变量主题适配(深色/浅色模式)
- Tooltip悬浮提示显示详细数据

### 性能优化

- 后端: 限制查询最多10000条消息,避免大数据量卡顿
- 前端: 使用createSignal响应式更新,避免全量重渲染
- 缓存: 可以考虑添加Redis缓存热点统计数据

---

## 💡 常见问题FAQ

**Q: 为什么有些会话没有缓存数据?**  
A: 只有assistant角色的消息且包含tokens字段才会被统计。user消息或失败请求不会计入。

**Q: 缓存命中率如何计算?**  
A: `cacheHitRate = cacheRead / inputTokens`。如果inputTokens为0,则命中率为0。

**Q: 可以监控多个工作空间吗?**  
A: 当前版本只监控当前激活的工作空间。未来版本会支持多工作空间对比。

**Q: 数据保留多久?**  
A: 数据永久保存在SQLite数据库中,除非手动删除会话。

**Q: 能否自定义告警阈值?**  
A: 当前版本暂不支持,计划在P1优先级中添加此功能。

---

## 📞 技术支持

如有问题或建议,请:
1. 查阅 [KV_Cache_Optimization_Plan.md](./KV_Cache_Optimization_Plan.md) 了解完整方案
2. 查看后端日志定位具体问题
3. 提交Issue并附上相关截图和错误信息
