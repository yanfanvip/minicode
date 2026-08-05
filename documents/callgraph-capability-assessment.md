# CallGraph 索引能力多维度评分

> 分析时间：2026-08-05 | 数据来源：callgraph stats + scan_rules + 实际查询验证

## 项目规模

| 指标 | 数值 |
|------|------|
| 符号节点 | 3107 |
| 调用边 | 2884 |
| 导入边 | 1459 |
| 覆盖文件 | ~434 |
| 包数量 | 41 |
| 节点类型 | 11 种（function/method/constructor/init/type/interface/enum/const/variable/module/macro） |
| 边类型 | 14 种（direct/dynamic/interface/callback/async + implements/extends/overrides/instantiates/contains/aliases + imports/uses/reads/writes/decorates/throws） |

---

## 评分矩阵

| # | 维度 | 评分 | 满分 | 关键证据 |
|---|------|:----:|:----:|----------|
| 1 | 代码定位 | 4 | 5 | `search` 按名称/文档/签名子串匹配，`lookup` 按 ID 精确取；无全文搜索 |
| 2 | 函数列表 | 4 | 5 | `nodes(kind=function/method)` 可拉出全部函数，含包名/文件/行号/签名/文档 |
| 3 | 类结构 | 3 | 5 | type 节点丰富（100+），但无字段级索引，需 read 源码补充 |
| 4 | 符号解析 | 4 | 5 | `lookup` 返回 kind + signature + doc + filePath:line，支持 11 种节点类型 |
| 5 | 引用查找 | 3 | 5 | `callers` 反向查调用者，`refs` 查导入关系；不覆盖同包内局部变量引用 |
| 6 | 调用链 | 4 | 5 | `reachable` 正向可达分析（depth≤10），`callers/callees` 单步进出 |
| 7 | 类型关系 | 3 | 5 | 支持 implements/extends/overrides 边类型，但 Go 隐式接口未提取 |
| 8 | 接口实现 | 2 | 5 | TypeScript interface 已索引（20+），Go 隐式接口实现关系缺失 |
| 9 | 依赖分析 | 4 | 5 | `architecture` 输出 41 包 fan-in/fan-out，无循环依赖，关键包识别准确 |
| 10 | 数据流 | 2 | 5 | 仅调用边+导入边，无变量传播/赋值链，无污点分析 |
| 11 | 漏洞发现 | 2 | 5 | `scan_rules` 识别 3 类模式（硬编码凭据/TLS 关闭/SQL 拼接），覆盖有限 |
| 12 | 架构理解 | 5 | 5 | `architecture` 全局包依赖拓扑 + 关键节点，`neighbors` 展开邻域，最成熟维度 |

**总分：42 / 60（70%）**

---

## 各维度详细分析

### 1. 代码定位（4/5）
- ✅ `search(query)` 支持名称/文档/签名子串不区分大小写匹配
- ✅ `lookup(id)` 精确返回完整节点信息
- ✅ `search(file=...)` 可限定文件范围
- ❌ 无全文内容搜索（需配合 grep）
- ❌ 无模糊匹配/拼写纠错

### 2. 函数列表（4/5）
- ✅ `nodes(kind=function)` 按类型过滤
- ✅ 返回包名、文件路径、行号、完整签名、文档注释
- ✅ 支持 package 过滤器缩小范围
- ❌ 无 "列出某文件所有函数" 的便捷 API（需先 glob 再逐个 lookup）

### 3. 类结构（3/5）
- ✅ `nodes(kind=type)` 返回所有类型定义
- ✅ 包含文件位置和签名
- ❌ 无字段级索引（struct 字段未解析）
- ❌ 无嵌套类型关系

### 4. 符号解析（4/5）
- ✅ 11 种节点类型覆盖 Go/TS 常见符号
- ✅ 签名信息完整（函数参数/返回值）
- ✅ 文档注释随节点存储
- ❌ 无法解析泛型类型参数

### 5. 引用查找（3/5）
- ✅ `callers(id)` 反向查所有调用者
- ✅ `refs` 查导入/使用/读写/装饰等关系
- ❌ 不覆盖同包内未形成调用边的引用
- ❌ 无 "被引用次数排序" 聚合

### 6. 调用链（4/5）
- ✅ `reachable(id, max_depth)` 正向可达，最深 10 层
- ✅ `callees(id)` / `callers(id)` 单步展开
- ✅ 2884 条调用边覆盖主要路径
- ❌ 无反向可达（从任意节点追溯到 root）
- ❌ 路径排序/关键路径识别缺失

### 7. 类型关系（3/5）
- ✅ 边类型体系完整：implements/extends/overrides/instantiates/aliases
- ✅ `contains` 边标记包含关系
- ❌ Go 隐式接口实现未被 ast 提取
- ❌ TypeScript 泛型关系未解析

### 8. 接口实现（2/5）
- ✅ TypeScript interface 节点已索引
- ❌ Go 隐式接口实现关系缺失（核心短板）
- ❌ 无 "某接口有哪些实现" 的查询
- 💡 需 LSP 语义分析能力补充

### 9. 依赖分析（4/5）
- ✅ `architecture` 一次输出全局包依赖拓扑
- ✅ fan-in（影响面）/ fan-out（易受影响）双向分析
- ✅ 循环依赖检测
- ⚠️ 仅覆盖 import 语句，运行期反射注入不可见

### 10. 数据流（2/5）
- ✅ 调用边 + 读写边提供基础数据流线索
- ❌ 无变量赋值链追踪
- ❌ 无跨函数参数传播
- ❌ 无污点分析引擎

### 11. 漏洞发现（2/5）
- ✅ `scan_rules` 内置 3 类高危模式检测
- ✅ 已发现 3 个 high 级线索（2 个 TLS 校验关闭 + 1 个硬编码凭据）
- ❌ 覆盖模式有限（仅硬编码凭据/TLS 关闭/SQL 拼接/弱哈希）
- ❌ 无污点类漏洞（注入/XSS）检测

### 12. 架构理解（5/5）
- ✅ `architecture` 全局视图：41 包依赖拓扑 + 关键节点
- ✅ `neighbors` 展开任意节点邻域
- ✅ `search` + `doc_retrieve` 协同定位架构概念
- ✅ 无循环依赖，关键包识别准确（db/paths/callgraph 影响面最大）

---

## 改进建议

| 优先级 | 改进项 | 预期收益 |
|--------|--------|----------|
| P0 | Go 隐式接口实现提取 | 接口实现 2→4 分 |
| P1 | struct 字段级索引 | 类结构 3→4 分 |
| P1 | 变量赋值链/参数传播 | 数据流 2→3 分 |
| P2 | 全文内容搜索内嵌 | 代码定位 4→5 分 |
| P2 | 扩展漏洞模式库 | 漏洞发现 2→3 分 |
| P3 | 泛型类型解析 | 类型关系 3→4 分 |
