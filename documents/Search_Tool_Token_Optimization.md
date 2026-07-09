# 搜索工具 Token 优化方案

## 问题描述

当前项目在调用文档搜索(`doc_search`)和代码检索(`codebase_map`, `read`)时返回的内容过多,导致上下文窗口很快被占满,影响对话效率并增加 token 成本。

## 优化措施

### 1. doc_search 优化

**文件**: [internal/tool/doc_search.go](file://d:\workspaces\minicode/internal/tool/doc_search.go)

#### 降低默认结果数量
- **修改前**: `top_k` 默认值为 8
- **修改后**: `top_k` 默认值为 5
- **理由**: 大多数情况下前5个最相关结果已足够,减少40%的结果数量

#### 限制摘要长度
- **新增**: 每条结果的摘要限制为最多150字符
- **实现**: 
  ```go
  if len(line) > 150 {
      line = line[:150] + "..."
  }
  ```
- **理由**: 避免单个长摘要占用过多token

#### 添加输出大小限制
- **文件**: [internal/tool/output_limit.go](file://d:\workspaces\minicode/internal/tool/output_limit.go)
- **新增常量**: `DocSearchToolOutputBytes = 4 * 1024` (4KB)
- **应用**: 在 `LimitToolOutputForTool` 中为 `doc_search` 添加专门限制
- **对比**: 之前使用默认的 12KB,现在降至 4KB (减少67%)

### 2. codebase_map 优化

**文件**: [internal/tool/project_index.go](file://d:\workspaces\minicode/internal/tool/project_index.go)

#### 降低默认目录深度
- **修改前**: `defaultProjectTreeMaxDepth = 3`
- **修改后**: `defaultProjectTreeMaxDepth = 2`
- **理由**: 深度2通常已能展示主要目录结构,深度3会指数级增加输出

#### 减少每目录显示文件数
- **修改前**: `maxFilesPerDir = 20`
- **修改后**: `maxFilesPerDir = 15`
- **理由**: 减少25%的文件列表输出,鼓励使用 `subdir` 参数深入探索

### 3. read 工具优化

**文件**: [internal/tool/read.go](file://d:\workspaces\minicode/internal/tool/read.go)

#### 降低默认读取行数
- **修改前**: `DefaultReadFileLineLimit = 200`
- **修改后**: `DefaultReadFileLineLimit = 100`
- **理由**: 100行对于大多数代码片段已足够,减少50%的默认输出
- **注意**: Agent 仍可使用 `limit` 参数自定义读取更多行

### 4. 输出限制汇总

**文件**: [internal/tool/output_limit.go](file://d:\workspaces\minicode/internal/tool/output_limit.go)

| 工具 | 限制大小 | 说明 |
|------|---------|------|
| read/grep/glob | 6 KB | 代码内容搜索结果 |
| bash | 6 KB | Shell命令输出 |
| codebase_map | 8 KB | 项目结构树 |
| **doc_search** | **4 KB** | **文档搜索结果(新增)** |
| 其他工具 | 12 KB | 默认限制 |

## 预期效果

### Token 节省估算

假设典型场景:

1. **doc_search 调用**:
   - 修改前: 8条结果 × 平均200字节/条 = ~1.6KB
   - 修改后: 5条结果 × 平均150字节/条 = ~750字节
   - **节省**: ~53%

2. **codebase_map 调用**:
   - 修改前: 深度3,每目录20文件 ≈ 可能数百行
   - 修改后: 深度2,每目录15文件 ≈ 约100-150行
   - **节省**: ~40-60%

3. **read 调用**:
   - 修改前: 默认200行 ≈ ~8-10KB
   - 修改后: 默认100行 ≈ ~4-5KB
   - **节省**: ~50%

### 综合影响

- **单次工具调用的平均token消耗**: 预计减少 40-50%
- **上下文窗口利用率**: 显著提升,可以容纳更多轮次对话
- **响应速度**: 由于处理的数据量减少,响应可能更快
- **API成本**: 对于按token计费的provider,成本显著降低

## 用户体验影响

### 正面影响
✅ 更快的响应速度  
✅ 更长的有效对话轮次  
✅ 更低的API成本  
✅ 强制Agent更有针对性地探索(使用subdir、limit等参数)

### 潜在调整
⚠️ Agent可能需要更频繁地使用 `subdir` 参数深入目录  
⚠️ 对于大文件,Agent需要更主动地使用 `offset`/`limit` 分段读取  
⚠️ doc_search 结果较少时,可能需要多次搜索不同关键词

### 缓解措施
- 所有工具都保留了完整的参数控制能力
- 截断消息中明确提示如何获取更多数据
- Agent prompt 中已强调使用 `subdir` 和 `offset/limit` 的最佳实践

## 测试建议

1. **验证 doc_search**:
   ```bash
   # 触发 doc_search 工具
   # 检查输出是否在 4KB 以内
   # 确认摘要不超过 150 字符
   ```

2. **验证 codebase_map**:
   ```bash
   # 不带参数调用 codebase_map
   # 确认深度为 2,每目录最多 15 文件
   # 使用 subdir 参数深入特定目录
   ```

3. **验证 read**:
   ```bash
   # 读取一个大文件(不指定 limit)
   # 确认只返回前 100 行
   # 使用 offset=100 继续读取后续内容
   ```

4. **端到端测试**:
   - 进行长时间对话,观察上下文窗口使用情况
   - 检查是否仍能完成复杂任务
   - 监控 API token 用量变化

## 回滚方案

如果需要恢复原有行为,只需将以下常量改回原值:

```go
// internal/tool/output_limit.go
DefaultReadFileLineLimit = 200  // 原值
// 移除 DocSearchToolOutputBytes 或设为 12*1024

// internal/tool/doc_search.go
topK = 8  // 原默认值
// 移除摘要长度限制

// internal/tool/project_index.go
defaultProjectTreeMaxDepth = 3  // 原值
maxFilesPerDir = 20  // 原值
```

## 未来优化方向

1. **智能摘要**: 根据查询相关性动态调整摘要长度
2. **增量加载**: 支持流式返回搜索结果,按需加载更多
3. **缓存机制**: 对重复的搜索请求缓存结果
4. **Provider感知**: 根据模型的context window大小动态调整限制
5. **用户偏好**: 允许用户自定义默认限制值

## 相关文件

- [internal/tool/doc_search.go](file://d:\workspaces\minicode/internal/tool/doc_search.go)
- [internal/tool/project_index.go](file://d:\workspaces\minicode/internal/tool/project_index.go)
- [internal/tool/read.go](file://d:\workspaces\minicode/internal/tool/read.go)
- [internal/tool/output_limit.go](file://d:\workspaces\minicode/internal/tool/output_limit.go)
- [internal/agent/token_opt.go](file://d:\workspaces\minicode/internal/agent/token_opt.go) (已有工具结果压缩逻辑)
