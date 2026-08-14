# Agent 系统

<cite>
**本文引用的文件**
- [agent.go](file://internal/agent/agent.go)
- [loop.go](file://internal/agent/loop.go)
- [prompt_builder.go](file://internal/agent/prompt_builder.go)
- [context_budget.go](file://internal/agent/context_budget.go)
- [compaction.go](file://internal/agent/compaction.go)
- [token_opt.go](file://internal/agent/token_opt.go)
- [orientation.go](file://internal/agent/orientation.go)
- [breakdown.go](file://internal/agent/breakdown.go)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与优化](#性能与优化)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：使用场景、配置与最佳实践](#附录使用场景配置与最佳实践)

## 简介
本文件面向 MiniCode 的 Agent 系统，系统性阐述其架构设计与实现细节，覆盖以下要点：
- 各类 Agent（Chat、Build、Plan、Breakdown、Note、Index、Search、CallGraph）的职责、工具集与工作流
- 对话循环机制（loop.go）的消息流、工具执行与错误恢复
- 提示词构建器（prompt_builder.go）如何动态生成系统提示词
- 上下文预算（context_budget.go）与上下文压缩（compaction.go）策略
- 每种 Agent 的使用场景、配置选项与最佳实践
- 关键流程的代码级图示与交互说明

## 项目结构
Agent 子系统位于 internal/agent 包，围绕“会话驱动”的循环执行模型组织。核心文件职责如下：
- agent.go：定义 Agent 元数据、内置 Agent 实例及工具白名单
- loop.go：会话级主循环，负责消息编排、LLM 调用、工具调度、持久化与事件发布
- prompt_builder.go：按角色与项目状态拼装系统提示词
- context_budget.go：根据模型能力计算软/硬限制与摘要策略
- compaction.go：基于预算的上下文压缩与 L1 摘要合并
- presummary.go：Loop 前任务上下文预摘要（规则门控 + LLM 提取）
- token_opt.go：KV 缓存友好优化、工具描述精简、窗口裁剪等
- orientation.go：收集“项目定向”所需输入
- breakdown.go：任务分解提示与解析

```mermaid
graph TB
subgraph "Agent 子系统"
A["agent.go<br/>Agent 定义与注册"]
B["loop.go<br/>会话循环与工具执行"]
C["prompt_builder.go<br/>系统提示词构建"]
D["context_budget.go<br/>上下文预算与策略"]
E["compaction.go<br/>上下文压缩与摘要"]
PS["presummary.go<br/>Loop前任务上下文预摘要"]
F["token_opt.go<br/>KV 缓存与工具优化"]
G["orientation.go<br/>项目定向输入收集"]
H["breakdown.go<br/>任务分解提示与解析"]
end
A --> B
C --> B
D --> B
E --> B
PS --> B
F --> B
G --> B
H --> B
```

图表来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)
- [loop.go:30-120](file://internal/agent/loop.go#L30-L120)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [compaction.go:1-584](file://internal/agent/compaction.go#L1-L584)
- [presummary.go:1-220](file://internal/agent/presummary.go#L1-L220)
- [token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [orientation.go:1-53](file://internal/agent/orientation.go#L1-L53)
- [breakdown.go:1-191](file://internal/agent/breakdown.go#L1-L191)

章节来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)
- [loop.go:30-120](file://internal/agent/loop.go#L30-L120)

## 核心组件
- Agent 定义与内置实例：包含 ID、名称、描述、可用工具列表与系统提示模板。提供 GetAgent(name) 获取默认或指定 Agent。
- LoopRunner：会话级运行器，封装 Store、Provider、ToolRegistry、Memory、MCP、Plan、CallGraph、Semantic、Docindex 等依赖，驱动 RunLoop 完成一轮或多轮对话。
- PromptBuilder：按角色、是否加载 AGENT.md/MEMORY.md、视口大小、MCP 工具清单等动态拼接系统提示词。
- ContextBudget：根据 Provider 与模型信息推断上下文窗口、预留输出与工具 Token，计算软/硬限制与最近消息预算。
- Compaction：在超过软限制时触发压缩，优先尝试 LLM 摘要，否则截断；支持强制压缩与激进回退策略。
- PreSummary：Loop 前按规则门控提取任务上下文，合并进 CompactionSummary，并可选精简 Memory 的 Last Q/A 注入。
- TokenOpt：KV 缓存友好的工具排序与描述精简、陈旧工具结果压缩、会话日期注入、摘要段落裁剪等。
- Orientation：聚合文档索引、调用图、笔记、记忆等能力，生成轻量“项目定向”文本。
- Breakdown：为 Plan→Breakdown 工作流构造用户提示并解析结构化任务 JSON。

章节来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)
- [loop.go:30-120](file://internal/agent/loop.go#L30-L120)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [compaction.go:1-584](file://internal/agent/compaction.go#L1-L584)
- [token_opt.go:1-414](file://internal/agent/token_opt.go#L1-L414)
- [orientation.go:1-53](file://internal/agent/orientation.go#L1-L53)
- [breakdown.go:1-191](file://internal/agent/breakdown.go#L1-L191)

## 架构总览
下图展示一次典型对话回合中，LoopRunner 如何组装上下文、调用 LLM、处理流式响应、执行工具并继续下一轮。

```mermaid
sequenceDiagram
participant Client as "客户端"
participant Runner as "LoopRunner"
participant Store as "SessionStore"
participant Provider as "Provider(流式)"
participant Tools as "工具注册表"
participant Bus as "事件总线"
Client->>Runner : 启动会话/发送用户消息
Runner->>Store : 读取历史消息
Runner->>Runner : 构建系统提示词(含定向/记忆/MCP)
Runner->>Runner : 计算上下文预算与压缩策略
Runner->>Provider : StreamChat(带工具定义)
Provider-->>Runner : 文本增量/推理增量/工具调用开始/结束
Runner->>Store : 创建/更新消息与部分(Part)
Runner->>Tools : 并行/串行执行工具
Tools-->>Runner : 返回结果(文本/图片/元数据)
Runner->>Store : 写入工具结果 Part
Runner->>Bus : 发布 message.part.updated / message.updated
alt 无待执行工具
Runner-->>Client : 本轮结束(stop/end_turn/error/aborted)
else 有待执行工具
Runner->>Provider : 携带工具结果继续下一轮
end
```

图表来源
- [loop.go:310-1205](file://internal/agent/loop.go#L310-L1205)
- [loop.go:1964-2023](file://internal/agent/loop.go#L1964-L2023)
- [context_budget.go:38-98](file://internal/agent/context_budget.go#L38-L98)
- [compaction.go:432-548](file://internal/agent/compaction.go#L432-L548)

## 详细组件分析

### Agent 类型与特性
- ChatAgent：只读助手，适合问答与代码理解，工具集不含写操作。
- BuildAgent：完全读写权限，用于在 git worktree 内执行实现任务。
- PlanAgent：只读规划，产出计划草稿并通过专用工具提交。
- BreakdownAgent：从锁定计划生成结构化任务定义。
- NoteAgent：研究查询并输出完整 Markdown 笔记。
- IndexAgent：分析关键词语料，生成语义主题标签。
- SearchAgent：每条用户消息进行一次网络搜索并综合结果。
- CallGraphAgent：查询静态构建的代码知识图谱。

各 Agent 的工具白名单由 agent.go 中的 Tools 字段控制，并在运行时通过 HasTool 校验，防止越权调用。

章节来源
- [agent.go:12-127](file://internal/agent/agent.go#L12-L127)
- [agent.go:109-116](file://internal/agent/agent.go#L109-L116)
- [agent.go:129-150](file://internal/agent/agent.go#L129-L150)

### 对话循环机制（loop.go）
- 初始化阶段：解析会话、绑定工作区与作用域、加载 AGENT.md/MEMORY.md、构建“项目定向”、解析 MCP 工具、选择 Provider 与模型、恢复上次压缩摘要。
- 任务上下文预摘要（presummary.go）：进入主循环前，用规则 `needsPreSummary`（续接/引用/代码关键词等）决定是否调用轻量 LLM；从近几轮截断历史按「当前问题」提取 Goal / Relevant Files / Decisions / Progress / Open Items，经 `mergeCompactionSummary` 写入 L1（CompactionSummary）；成功时剥离 Memory 注入中的 Last Response / Last Question；发布 `loop.preprocess`（started/done）；失败静默降级，不阻塞 Loop。
- 每步循环：
  - 读取历史消息，判断是否需要终止（stop/end_turn/error/aborted），或在仅思考内容耗尽 Token 时降级重试。
  - 构建当前轮次的 provider 消息（考虑 memory 模式与压缩）。
  - 调用 PlanContext 进行上下文规划与可选压缩。
  - 发起流式请求，实时落盘文本与推理片段，记录工具调用。
  - 执行工具：副作用工具串行，只读工具可并行；完成后将结果作为新的 user 消息追加，继续下一轮。
  - 若整轮无工具调用则结束；达到 MaxSteps 也结束。
- 异常与恢复：对瞬态错误指数退避重试；上下文长度错误触发主动压缩；流中断检测避免误判为 stop。

```mermaid
flowchart TD
Start(["进入 RunLoop"]) --> Load["加载会话/工作区/提示词/定向"]
Load --> PreSum{"needsPreSummary?"}
PreSum --> |是| Extract["LLM 提取 Task Context"]
PreSum --> |否| Loop{"步骤计数 <= MaxSteps?"}
Extract --> SlimQA["成功则精简 Last Q/A"] --> Loop
Loop --> |否| EndMax["以 stop 结束"]
Loop --> |是| ReadMsgs["读取历史消息"]
ReadMsgs --> Decide{"最后助手消息是否应终止?"}
Decide --> |是| FlushMem["刷新记忆/保存摘要"] --> EndStop["结束"]
Decide --> |否| PlanCtx["PlanContext 规划与压缩"]
PlanCtx --> Stream["StreamChat 流式调用"]
Stream --> Events{"处理事件"}
Events --> Text["累积文本/推理并落盘"]
Events --> ToolStart["记录工具调用开始"]
Events --> ToolEnd["标记工具调用就绪"]
Events --> Finish["记录 finish_reason/usage"]
Text --> ExecTools{"是否有就绪工具?"}
ToolStart --> ExecTools
ToolEnd --> ExecTools
Finish --> ExecTools
ExecTools --> |是| Exec["并行/串行执行工具并落盘结果"] --> NextTurn["追加 tool_result 消息并继续"] --> Loop
ExecTools --> |否| EndRound["本轮结束"] --> Loop
```

图表来源
- [loop.go:310-1205](file://internal/agent/loop.go#L310-L1205)
- [presummary.go:1-220](file://internal/agent/presummary.go#L1-L220)
- [loop.go:1712-1767](file://internal/agent/loop.go#L1712-L1767)
- [loop.go:2058-2115](file://internal/agent/loop.go#L2058-L2115)

章节来源
- [loop.go:30-120](file://internal/agent/loop.go#L30-L120)
- [loop.go:310-1205](file://internal/agent/loop.go#L310-L1205)
- [presummary.go:1-220](file://internal/agent/presummary.go#L1-L220)
- [loop.go:1712-1767](file://internal/agent/loop.go#L1712-L1767)
- [loop.go:2058-2115](file://internal/agent/loop.go#L2058-L2115)

### 提示词构建器（prompt_builder.go）
- 统一探索工作流：为 chat/build/plan 提供一致的定位与验证路径（doc_retrieve/callgraph/read/codebase_map/memory_recall/grep/web_search）。
- 角色差异化：当不存在 AGENT.md 时，注入对应角色的内联工作流；存在时替换为引用，减少冗余。
- 语言与渲染：强制简体中文输出；NoteAgent 额外注入 Markdown 能力与视口尺寸。
- 项目笔记与 MEMORY.md：根据是否允许写文件决定行为；未找到 MEMORY.md 且允许写时提示创建。
- MCP 工具注入：以紧凑列表形式加入系统提示，节省 L0 空间。

```mermaid
classDiagram
class PromptBuilder {
+buildSystemPrompt(agent, workDir, stateDir, memoryEnabled, agentMD, memoryMD, mcpTools, viewportW, viewportH) string
+projectIndexPrompt(role) string
+unifiedExplorationWorkflowPrompt() string
+roleWorkflowFallback(role) string
+memoryMDPrompt(canWriteFiles, hasContent) string
+ResponseLanguagePrompt() string
+markdownCapabilitiesPrompt() string
+viewportPrompt(width, height) string
}
```

图表来源
- [prompt_builder.go:14-35](file://internal/agent/prompt_builder.go#L14-L35)
- [prompt_builder.go:37-66](file://internal/agent/prompt_builder.go#L37-L66)
- [prompt_builder.go:108-134](file://internal/agent/prompt_builder.go#L108-L134)
- [prompt_builder.go:146-166](file://internal/agent/prompt_builder.go#L146-L166)
- [prompt_builder.go:168-192](file://internal/agent/prompt_builder.go#L168-L192)
- [prompt_builder.go:194-216](file://internal/agent/prompt_builder.go#L194-L216)
- [loop.go:1964-2023](file://internal/agent/loop.go#L1964-L2023)

章节来源
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [loop.go:1964-2023](file://internal/agent/loop.go#L1964-L2023)

### 上下文预算管理（context_budget.go）
- ModelContextProfile：维护模型上下文窗口、预留输出/工具 Token、软/硬限制、最近消息预算、摘要最大字符数与是否启用 LLM 摘要。
- ResolveContextProfile：结合 Provider 模型目录与启发式推断上下文窗口，按提供商差异调整软/硬限制与摘要策略（如 Ollama 更保守）。
- 估算函数：estimateTextTokens/estimateMessageTokens/estimateToolTokens/estimateRequestTokens 用于快速估算请求规模，辅助压缩决策。
- 策略调整：adjustCompactionStrategy 根据固定开销（L0+L1+工具）动态收紧最近消息预算，确保不超软限。

章节来源
- [context_budget.go:9-98](file://internal/agent/context_budget.go#L9-L98)
- [context_budget.go:157-211](file://internal/agent/context_budget.go#L157-L211)
- [context_budget.go:257-283](file://internal/agent/context_budget.go#L257-L283)

### 上下文压缩（compaction.go）
- 触发条件：超过软限制或强制压缩；若仍在硬限制内且消息极少可跳过。
- 策略优先级：
  - 先按最近消息预算切分旧/新消息，必要时强制切分。
  - 尝试 LLM 摘要旧消息并合并到 L1 摘要；失败则回退为纯截断。
  - 若仍超硬限制，再次截断至安全范围。
- 有效性判定：同时要求消息数量与 Token 下降达到阈值，否则视为无效压缩并还原。
- 滚动摘要：mergeCompactionSummary 支持多段摘要合并与段落上限限制，capCompactionSummaryText 控制总长。

```mermaid
flowchart TD
S(["开始 PlanContext"]) --> Est["估算请求 Token"]
Est --> Check{"超过软限制或强制?"}
Check --> |否| ReturnNo["直接返回原消息"]
Check --> |是| Strategy["计算压缩策略(最近预算/最大摘要)"]
Strategy --> Split["按预算切分旧/新消息"]
Split --> TrySumm["尝试 LLM 摘要旧消息并合并"]
TrySumm --> SummOK{"摘要成功?"}
SummOK --> |是| UseSumm["使用合并后的 L1 与新消息"]
SummOK --> |否| Trunc["回退为截断(保留最近)"]
UseSumm --> HardCheck{"仍超硬限制?"}
Trunc --> HardCheck
HardCheck --> |是| ForceTrunc["再次截断至安全范围"]
HardCheck --> |否| Done["结束"]
ForceTrunc --> Done
```

图表来源
- [compaction.go:432-548](file://internal/agent/compaction.go#L432-L548)
- [compaction.go:398-429](file://internal/agent/compaction.go#L398-L429)
- [compaction.go:53-78](file://internal/agent/compaction.go#L53-L78)
- [compaction.go:308-329](file://internal/agent/compaction.go#L308-L329)

章节来源
- [compaction.go:1-584](file://internal/agent/compaction.go#L1-L584)

### KV 缓存与工具优化（token_opt.go）
- 工具排序与描述精简：sortProviderToolsByName 稳定顺序，filterProviderTools 移除无关工具并使用短描述，提升 L0 缓存命中。
- 陈旧工具结果压缩：compressStaleToolResults 对非关键工具结果进行摘要，保留最近若干条全量。
- 会话日期注入：仅在首轮用户消息注入日期，避免每次重建 system prompt。
- 摘要段落裁剪：limitSummarySections 与 capCompactionSummaryText 控制 L1 摘要增长。
- 视口归一化：fixedSessionViewport 保证渲染相关提示稳定。

章节来源
- [token_opt.go:14-52](file://internal/agent/token_opt.go#L14-L52)
- [token_opt.go:145-231](file://internal/agent/token_opt.go#L145-L231)
- [token_opt.go:273-306](file://internal/agent/token_opt.go#L273-L306)
- [token_opt.go:308-342](file://internal/agent/token_opt.go#L308-L342)
- [token_opt.go:397-414](file://internal/agent/token_opt.go#L397-L414)

### 项目定向与记忆（orientation.go）
- collectOrientationInput：聚合工作区、项目目录、会话 ID、文档索引、调用图、笔记、记忆、嵌入可用性等信息，供“项目定向”模块生成轻量背景。
- docSearchAvailable/memoryEmbedAvailable：探测工具与嵌入能力，影响定向内容。

章节来源
- [orientation.go:9-53](file://internal/agent/orientation.go#L9-L53)

### 任务分解（breakdown.go）
- BreakdownPrompt：从已归档计划或最终确认计划中提取摘要，构造用户提示，引导模型调用 submit_task_breakdown。
- ParseTasks：健壮解析 LLM 输出的 JSON 数组，清理非法转义，填充默认值与顺序。

章节来源
- [breakdown.go:21-49](file://internal/agent/breakdown.go#L21-L49)
- [breakdown.go:115-165](file://internal/agent/breakdown.go#L115-L165)

## 依赖关系分析
- LoopRunner 强耦合于 session.Store、provider.Provider、tool.Registry、memory.Memory、mcp.ToolProvider、plan.Store、callgraph.Store、semantic.Service、docindex.Store 等。
- 工具执行路径：executeTool 优先匹配内置工具（工作区注册表/全局扩展），再尝试 MCP 工具；未在白名单内的工具会被拒绝。
- 事件总线：在消息/Part 更新、压缩、计划变更、调用图同步等节点发布事件，驱动前端刷新。

```mermaid
graph LR
Runner["LoopRunner(loop.go)"] --> Store["session.Store"]
Runner --> Provider["provider.Provider"]
Runner --> Tools["tool.Registry"]
Runner --> Memory["memory.Memory"]
Runner --> MCP["mcp.ToolProvider"]
Runner --> Plan["plan.Store"]
Runner --> CG["callgraph.Store"]
Runner --> Sem["semantic.Service"]
Runner --> DocIdx["docindex.Store"]
Runner --> Bus["bus.Bus"]
```

图表来源
- [loop.go:30-53](file://internal/agent/loop.go#L30-L53)
- [loop.go:1363-1520](file://internal/agent/loop.go#L1363-L1520)

章节来源
- [loop.go:30-53](file://internal/agent/loop.go#L30-L53)
- [loop.go:1363-1520](file://internal/agent/loop.go#L1363-L1520)

## 性能与优化
- KV 缓存友好：
  - 系统提示词 L0 稳定（去除动态时间戳），工具定义排序稳定，减少前缀变化。
  - 会话日期注入在 user 消息而非 system，保持 L0 不变。
- 上下文压缩：
  - 软/硬限制分层控制，优先 LLM 摘要，失败回退截断；激进回退进一步降低最近预算。
  - 有效压缩需同时满足消息与 Token 下降阈值，避免无效压缩带来的开销。
- 工具执行：
  - 副作用工具串行，只读工具并行，兼顾一致性与吞吐。
  - 陈旧工具结果压缩，保留最近若干条全量，降低消息体积。
- 重试与容错：
  - 瞬态错误指数退避；上下文长度错误自动压缩并重试；流中断检测避免误判。

[本节为通用指导，无需具体文件分析]

## 故障排查指南
- 流中断或无 finish_reason：
  - 若收到文本/推理/工具但无 finish，视为错误并记录 error 原因，避免误认为 stop。
- 仅思考内容耗尽 Token：
  - 检测到 finish 为 length/max_tokens 且无实际输出时，降级 reasoningMode 并删除仅思考消息后重试，最多 MaxThinkingRetries 次。
- 上下文长度错误：
  - isContextLengthError 识别多种错误格式（包括 Ollama 空体 400），触发 PlanContext 强制压缩并重试。
- 工具执行失败：
  - 工具错误会写入 Part 的 State.Error，并在下一次迭代作为 tool 结果返回给模型。
- 计划/调用图同步：
  - 执行 submit_plan/edit_plan 后通知 plan 同步；文件编辑后可触发 callgraph 增量同步并发布事件。

章节来源
- [loop.go:931-951](file://internal/agent/loop.go#L931-L951)
- [loop.go:1712-1767](file://internal/agent/loop.go#L1712-L1767)
- [loop.go:2096-2115](file://internal/agent/loop.go#L2096-L2115)
- [loop.go:1489-1541](file://internal/agent/loop.go#L1489-L1541)

## 结论
MiniCode 的 Agent 系统以会话驱动的循环为核心，结合角色化的系统提示词、模型感知的上下文预算与多级压缩策略，实现了高效、可控且可扩展的多 Agent 协作。KV 缓存友好设计、工具并行执行与完善的错误恢复机制，使其在复杂工程场景中具备良好稳定性与性能表现。

[本节为总结性内容，无需具体文件分析]

## 附录：使用场景、配置与最佳实践

### 各 Agent 使用场景与工具集
- Chat：只读问答与代码理解，适合快速定位问题与解释实现。
- Build：在 worktree 内执行改动与验证，适合功能实现与修复。
- Plan：只读规划，产出标准计划并提交，适合需求分析与方案制定。
- Breakdown：从锁定计划生成任务分解，适合任务拆分与排期。
- Note：研究并输出结构化笔记，适合技术调研与知识沉淀。
- Index：为文档页生成语义标签，适合知识库增强。
- Search：单次网络搜索并综合结果，适合外部信息检索。
- CallGraph：查询静态构建的知识图谱，适合依赖与调用关系分析。

章节来源
- [agent.go:12-127](file://internal/agent/agent.go#L12-L127)

### 配置选项与行为开关
- MaxSteps：单会话最大步数，防止无限循环。
- ReasoningMode：off/low/medium/high，影响输出预算与重试降级策略。
- 视口尺寸：影响 NoteAgent 的渲染提示，适配 HTML/图表输出。
- 记忆开关：memoryEnabled 决定是否采用 Agentic Memory 模式与 L1 摘要。
- MCP 工具：按工作区动态发现并注入，可作为扩展工具源。

章节来源
- [loop.go:57-63](file://internal/agent/loop.go#L57-L63)
- [loop.go:516-529](file://internal/agent/loop.go#L516-L529)
- [prompt_builder.go:182-192](file://internal/agent/prompt_builder.go#L182-L192)
- [loop.go:1998-2001](file://internal/agent/loop.go#L1998-L2001)

### 最佳实践
- 优先使用 doc_retrieve 与 callgraph 定位问题，辅以 read 源码验证，避免盲目遍历大仓库。
- 合理设置 MaxSteps 与 reasoningMode，避免过长循环与过度思考。
- 利用 Plan→Breakdown 工作流将复杂需求拆分为可独立实现的任务。
- 在长会话中开启记忆与压缩，减少重复上下文与 Token 消耗。
- 注意工具白名单与权限边界，避免越权调用。

[本节为通用指导，无需具体文件分析]