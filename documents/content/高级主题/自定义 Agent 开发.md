# 自定义 Agent 开发

<cite>
**本文引用的文件**   
- [agent.go](file://internal/agent/agent.go)
- [prompt_builder.go](file://internal/agent/prompt_builder.go)
- [context_budget.go](file://internal/agent/context_budget.go)
- [loop.go](file://internal/agent/loop.go)
- [tool.go](file://internal/tool/tool.go)
- [output_limit.go](file://internal/provider/output_limit.go)
- [server.go](file://internal/server/server.go)
- [AGENT.example.md](file://internal/prompt/AGENT.example.md)
- [MEMORY.example.md](file://internal/prompt/MEMORY.example.md)
- [ARCHITECTURE.md](file://documents/ARCHITECTURE.md)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与预算控制](#性能与预算控制)
8. [调试与排错指南](#调试与排错指南)
9. [结论](#结论)
10. [附录：自定义 Agent 开发示例](#附录自定义-agent-开发示例)

## 简介
本文件面向希望扩展 MiniCode 的开发者，系统性讲解如何创建自定义 Agent。内容覆盖 Agent 结构体设计、工具注册机制、系统提示词构建原理、Agent 生命周期管理、对话循环机制、上下文预算控制、权限配置、提示词工程最佳实践、错误处理策略，以及与现有内置 Agent（Chat、Build、Plan、Breakdown、Note）的集成方式。文末提供完整开发示例与常见问题解决方案。

## 项目结构
MiniCode 的 Agent 相关代码集中在 internal/agent 与 internal/tool 两个包中，配合 provider 层完成 LLM 调用与 KV Cache 控制，并通过 server 层装配运行期依赖。

```mermaid
graph TB
subgraph "Agent 层"
A["Agent 定义<br/>agent.go"]
B["提示词构建<br/>prompt_builder.go"]
C["上下文预算<br/>context_budget.go"]
D["对话循环<br/>loop.go"]
end
subgraph "工具层"
T["工具接口与注册<br/>tool.go"]
end
subgraph "Provider 层"
P["输出预算/推理模式<br/>output_limit.go"]
end
subgraph "服务装配"
S["LoopRunner 装配<br/>server.go"]
end
subgraph "文档与模板"
M1["AGENT 行为模板<br/>AGENT.example.md"]
M2["MEMORY 事实模板<br/>MEMORY.example.md"]
AR["架构入口<br/>ARCHITECTURE.md"]
end
A --> D
B --> D
C --> D
T --> D
P --> D
S --> D
M1 --> B
M2 --> B
AR --> D
```

图表来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)
- [output_limit.go:1-38](file://internal/provider/output_limit.go#L1-L38)
- [server.go:193-239](file://internal/server/server.go#L193-L239)
- [AGENT.example.md:1-51](file://internal/prompt/AGENT.example.md#L1-L51)
- [MEMORY.example.md:1-33](file://internal/prompt/MEMORY.example.md#L1-L33)
- [ARCHITECTURE.md:1-40](file://documents/ARCHITECTURE.md#L1-L40)

章节来源
- [ARCHITECTURE.md:1-40](file://documents/ARCHITECTURE.md#L1-L40)

## 核心组件
- Agent 结构体与内置实例：包含 ID、Name、Description、Tools、System 字段；内置 Chat、Build、Plan、Breakdown、Note、Index、Search、CallGraph 等 Agent。
- 工具注册与解析：ToolDef 接口 + Registry 注册表 + ForAgentFromRegistries 选择器，支持工作区级与全局级工具叠加。
- 系统提示词构建：buildSystemPrompt 组合 Agent.System、AGENT.md、MEMORY.md、MCP 工具清单、角色工作流、探索预算、语言要求等。
- 对话循环：RunLoop 负责消息加载、压缩决策、LLM 流式调用、工具执行（串行/并行）、结果回写与状态推进。
- 上下文预算：按模型能力推断窗口大小、软/硬限制、最近消息预算、摘要策略与缓存友好前缀估算。

章节来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)

## 架构总览
下图展示一次用户请求从进入 LoopRunner 到返回结果的端到端流程，包括提示词组装、上下文规划与压缩、LLM 流式响应、工具执行与结果回传。

```mermaid
sequenceDiagram
participant Client as "客户端"
participant Server as "服务端(server.go)"
participant Runner as "LoopRunner(loop.go)"
participant Prompt as "提示词构建(prompt_builder.go)"
participant Budget as "上下文预算(context_budget.go)"
participant Provider as "LLM Provider(output_limit.go)"
participant Tools as "工具注册(tool.go)"
Client->>Server : 发起会话/发送消息
Server->>Runner : RunLoop(sessionID, agentName, ...)
Runner->>Prompt : buildSystemPrompt(agent, AGENT.md, MEMORY.md, MCP...)
Runner->>Budget : ResolveContextProfile(modelID, provider)
Runner->>Provider : StreamChat(BaseSystem, SessionSummary, Messages, Tools)
Provider-->>Runner : 文本/推理/工具调用事件(流式)
Runner->>Tools : 解析并执行工具(串行/并行)
Tools-->>Runner : 工具结果(文本/图片/元数据)
Runner->>Runner : 更新消息/部件/持久化
Runner-->>Client : 推送进度/完成事件
```

图表来源
- [server.go:193-239](file://internal/server/server.go#L193-L239)
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [output_limit.go:1-38](file://internal/provider/output_limit.go#L1-L38)
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)

## 详细组件分析

### Agent 结构体与内置 Agent
- Agent 结构体字段
  - ID：唯一标识，用于路由与日志
  - Name/Description：人类可读名称与说明
  - Tools：允许的工具 ID 列表，运行时校验
  - System：系统提示词主体，可拼接工作流、规则与约束
- 内置 Agent 概览
  - Chat：只读助手，适合问答与代码理解
  - Build：完全读写，适合在 worktree 内实现任务
  - Plan：只读规划，产出结构化计划
  - Breakdown：将锁定计划分解为可执行任务
  - Note：研究查询并生成结构化 Markdown 笔记
  - Index/Search/CallGraph：专项用途 Agent

```mermaid
classDiagram
class Agent {
+string ID
+string Name
+string Description
+[]string Tools
+string System
+HasTool(toolID) bool
}
class ChatAgent
class BuildAgent
class PlanAgent
class BreakdownAgent
class NoteAgent
class IndexAgent
class SearchAgent
class CallGraphAgent
Agent <|-- ChatAgent
Agent <|-- BuildAgent
Agent <|-- PlanAgent
Agent <|-- BreakdownAgent
Agent <|-- NoteAgent
Agent <|-- IndexAgent
Agent <|-- SearchAgent
Agent <|-- CallGraphAgent
```

图表来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)

章节来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)

### 工具注册与权限控制
- 工具接口与上下文
  - ToolDef：ID/Description/Parameters/Execute
  - Context：携带会话、消息、Agent、目录、图像能力、模型、回调等
- 注册表与选择
  - Registry.Register/List/Get
  - ForAgentFromRegistries：优先工作区注册表，再回退全局注册表
  - CanonicalName：规范化模型输出的工具名
- 权限与执行
  - 执行前校验：拒绝不在 Agent.Tools 中的工具（MCP 动态工具除外）
  - 串行/并行执行：副作用工具串行，只读工具可并行
  - 结果持久化：工具状态、输入输出、图片、时间戳、标题与元数据

```mermaid
flowchart TD
Start(["开始"]) --> Resolve["解析工具名(规范化)"]
Resolve --> CheckAllowed{"是否在 Agent.Tools 中?"}
CheckAllowed -- 否 --> Reject["拒绝并返回不可用提示"]
CheckAllowed -- 是 --> FindTool["从注册表查找工具"]
FindTool --> Exec["构造 Context 并 Execute"]
Exec --> Result["记录结果(文本/图片/元数据)"]
Result --> End(["结束"])
```

图表来源
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)
- [loop.go:1364-1401](file://internal/agent/loop.go#L1364-L1401)

章节来源
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)
- [loop.go:1364-1401](file://internal/agent/loop.go#L1364-L1401)

### 系统提示词构建原理
- 基础组成
  - Agent.System：由 projectIndexPrompt(role)、parallelToolCallsPrompt、noPackageManagerDirsPrompt、projectNotesPrompt 等拼接
  - 项目行为：AGENT.md（若存在）替换或补充统一探索工作流
  - 长期记忆：MEMORY.md（若存在）注入 L0，KV Cache 友好
  - MCP 工具清单：以紧凑形式注入，节省 L0 空间
  - 语言与视口：强制简体中文输出；NoteAgent 附加渲染视口与富文本能力
- 稳定性与缓存
  - 移除动态时间戳，确保 BaseSystem 稳定，利于 KV Cache
  - 日期信息通过 user message 注入，避免破坏 L0 缓存

```mermaid
flowchart TD
A["Agent.System"] --> B["substituteProjectIndexWhenAgentMD"]
B --> C["stripRedundantExplorationPrompts"]
C --> D["拼接 WorkingDir/Platform"]
D --> E["追加 ResponseLanguagePrompt"]
E --> F["追加 StateRoot 路径"]
F --> G{"是否存在 AGENT.md?"}
G -- 是 --> H["注入 AGENT.md 内容"]
G -- 否 --> I["注入 roleWorkflowFallback"]
H --> J{"是否存在 MEMORY.md?"}
I --> J
J -- 是 --> K["注入 MEMORY.md 内容"]
J -- 否 --> L["根据是否可写文件给出 MEMORY.md 建议"]
K --> M["注入 MCP 工具清单(可选)"]
L --> M
M --> N{"memoryEnabled?"}
N -- 是 --> O["提示 L1 Agentic Memory"]
N -- 否 --> P["继续"]
O --> Q["追加 explorationBudgetPrompt"]
P --> Q
Q --> R{"是否为 NoteAgent?"}
R -- 是 --> S["追加 markdownCapabilitiesPrompt + viewportPrompt"]
R -- 否 --> T["结束"]
S --> T
```

图表来源
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [loop.go:1964-2023](file://internal/agent/loop.go#L1964-L2023)
- [AGENT.example.md:1-51](file://internal/prompt/AGENT.example.md#L1-L51)
- [MEMORY.example.md:1-33](file://internal/prompt/MEMORY.example.md#L1-L33)

章节来源
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [loop.go:1964-2023](file://internal/agent/loop.go#L1964-L2023)
- [AGENT.example.md:1-51](file://internal/prompt/AGENT.example.md#L1-L51)
- [MEMORY.example.md:1-33](file://internal/prompt/MEMORY.example.md#L1-L33)

### 对话循环与生命周期管理
- 启动阶段
  - 解析会话与工作区目录，绑定 scope
  - 读取 AGENT.md 与 MEMORY.md，构建 L0 基础提示词
  - 解析模型与 Provider，探测图像能力
- 主循环
  - 每步加载消息、计算上下文预算、决定是否压缩
  - 调用 LLM 流式接口，处理文本/推理/工具调用事件
  - 执行工具（串行/并行），写入结果并创建工具结果消息
  - 若无待执行工具则退出；否则继续下一轮
- 终止条件
  - finish_reason 为 stop/end_turn/error/aborted 时退出
  - length/max_tokens 且无实际输出时降级推理强度并重试，超过最大重试次数则退出
  - MaxSteps 上限保护

```mermaid
sequenceDiagram
participant LR as "LoopRunner"
participant Store as "Session Store"
participant Prov as "Provider"
participant Reg as "Tool Registry"
LR->>Store : 获取会话与消息
LR->>LR : 计算上下文预算/压缩策略
LR->>Prov : StreamChat(BaseSystem, Summary, Messages, Tools)
loop 事件处理
Prov-->>LR : TextDelta/Reasoning/ToolCallStart/Delta/End/Finish/Error
alt ToolCall
LR->>Reg : 解析并执行工具(串行/并行)
Reg-->>LR : 结果(文本/图片/元数据)
LR->>Store : 更新 Part/Message
else Finish
LR->>Store : 标记完成/统计 Token
end
end
alt 有工具结果
LR->>Store : 创建工具结果消息
LR->>LR : 继续下一轮
else 无工具结果
LR->>LR : 退出循环
end
```

图表来源
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)
- [loop.go:800-1599](file://internal/agent/loop.go#L800-L1599)
- [loop.go:1600-2235](file://internal/agent/loop.go#L1600-L2235)

章节来源
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)
- [loop.go:800-1599](file://internal/agent/loop.go#L800-L1599)
- [loop.go:1600-2235](file://internal/agent/loop.go#L1600-L2235)

### 上下文预算与压缩策略
- 模型上下文画像
  - 基于 Provider 模型目录或启发式推断上下文窗口
  - 预留输出与工具描述 token，计算软/硬限制与最近消息预算
  - 针对特定 Provider（如 ollama）调整比例与摘要策略
- 压缩触发与执行
  - 当接近软限制或发生 context length 错误时触发压缩
  - 使用 LLM 摘要或截断策略，保留关键信息与工具调用
  - 记录压缩事件与比率，便于监控与调优

```mermaid
flowchart TD
A["ResolveContextProfile"] --> B["计算 Soft/Hard/Recent 预算"]
B --> C{"是否超过软限制或报错?"}
C -- 是 --> D["PlanContext 压缩(LLM 摘要/截断)"]
C -- 否 --> E["直接发送请求"]
D --> F["更新 SessionSummary 并记录事件"]
F --> E
E --> G["返回压缩后请求参数"]
```

图表来源
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [loop.go:339-550](file://internal/agent/loop.go#L339-L550)

章节来源
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [loop.go:339-550](file://internal/agent/loop.go#L339-L550)

### 与现有 Agent 的集成方式
- 通过 GetAgent(name) 获取对应 Agent 配置，默认回退到 BuildAgent
- 工具白名单：仅在 Agent.Tools 中声明的工具可被调用
- 提示词定制：通过 AGENT.md 与 MEMORY.md 注入项目级行为与事实
- 输出预算：不同 Agent 在推理模式下有不同的最大输出 token 限制

章节来源
- [agent.go:129-150](file://internal/agent/agent.go#L129-L150)
- [output_limit.go:1-38](file://internal/provider/output_limit.go#L1-L38)

## 依赖关系分析
- 低耦合高内聚
  - Agent 仅声明工具 ID 与系统提示词，不感知具体实现
  - 工具注册表解耦工具发现与执行，支持多注册表叠加
  - Provider 抽象屏蔽不同 LLM 差异，统一流式事件
- 外部依赖
  - session/store：会话与消息持久化
  - memory/note/callgraph/docindex：知识图谱、笔记、调用图、文档索引
  - mcp：动态工具提供者
  - provider：LLM 适配与 KV Cache 控制

```mermaid
graph TB
Agent["Agent 配置"] --> Loop["RunLoop 主循环"]
Loop --> Prompt["提示词构建"]
Loop --> Budget["上下文预算"]
Loop --> Tools["工具注册表"]
Loop --> Provider["LLM Provider"]
Loop --> Store["会话存储"]
Loop --> Memory["Agentic Memory"]
Loop --> Notes["笔记存储"]
Loop --> CallGraph["调用图"]
Loop --> DocIndex["文档索引"]
Loop --> MCP["MCP 工具提供者"]
```

图表来源
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)

章节来源
- [loop.go:1-800](file://internal/agent/loop.go#L1-L800)

## 性能与预算控制
- KV Cache 友好
  - 固定 BaseSystem，避免每次循环变化导致缓存失效
  - 将日期等动态信息注入 user message，保持 L0 稳定
- 输出预算
  - 非推理模式：默认 8192；部分 Agent 限制为 4096
  - 推理模式：总预算提高，并按 Agent 类型进一步裁剪
- 压缩策略
  - 软限制触发 LLM 摘要，硬限制采用截断
  - 记录压缩前后消息数与 token 数，评估效果

章节来源
- [loop.go:1964-2023](file://internal/agent/loop.go#L1964-L2023)
- [output_limit.go:1-38](file://internal/provider/output_limit.go#L1-L38)
- [context_budget.go:1-298](file://internal/agent/context_budget.go#L1-L298)

## 调试与排错指南
- 常见错误分类
  - 瞬态错误：限流、超时、连接重置、服务器错误——自动重试与退避
  - 上下文长度错误：触发压缩后再重试
  - 思考溢出：仅推理无输出时降低推理强度并重试，达到上限则退出
- 定位技巧
  - 关注 loop.compacted 事件与日志，确认压缩原因与比率
  - 检查 tool part 的状态与输出，确认工具执行是否成功
  - 观察 finish_reason 与 tokens 统计，判断是否提前终止
- 权限问题
  - 未授权工具调用会被拒绝，需在 Agent.Tools 中声明或通过 MCP 动态注册

章节来源
- [loop.go:2058-2115](file://internal/agent/loop.go#L2058-L2115)
- [loop.go:1712-1767](file://internal/agent/loop.go#L1712-L1767)
- [loop.go:1364-1401](file://internal/agent/loop.go#L1364-L1401)

## 结论
通过清晰的 Agent 结构、严格的工具白名单、稳定的系统提示词与灵活的上下文预算控制，MiniCode 提供了可扩展、高性能、可观测的 Agent 框架。开发者只需新增 Agent 配置、注册工具并在必要时定制提示词，即可快速集成新的智能体能力。

## 附录：自定义 Agent 开发示例
以下示例演示如何创建一个“审计助手”Agent，具备只读访问与报告生成能力，并与现有 Agent 生态无缝集成。

- 步骤一：定义 Agent
  - 在 agent.go 附近新增一个 Agent 变量，设置 ID、Name、Description、Tools、System
  - 在 GetAgent 中添加分支以支持新 Agent 名称
- 步骤二：注册工具
  - 在工具注册表中实现 ToolDef 接口，提供 ID/Description/Parameters/Execute
  - 在工作区或全局注册表 Register 该工具
  - 在 Agent.Tools 中声明该工具 ID
- 步骤三：构建系统提示词
  - 使用 prompt_builder.go 提供的函数拼接工作流、语言要求、项目笔记与 MCP 工具清单
  - 如需项目级行为，放置于 .minicode/AGENT.md；如需跨会话事实，放置于 .minicode/MEMORY.md
- 步骤四：集成与测试
  - 通过 server.go 装配 LoopRunner，确保工具、记忆、MCP 等依赖可用
  - 使用内置测试用例验证工具注册一致性、重复性与提示词可用性
- 步骤五：权限与输出预算
  - 在 Agent.Tools 中精确声明工具，避免越权调用
  - 根据 Agent 类型选择合适的输出预算与推理模式

章节来源
- [agent.go:1-150](file://internal/agent/agent.go#L1-L150)
- [tool.go:1-159](file://internal/tool/tool.go#L1-L159)
- [prompt_builder.go:1-216](file://internal/agent/prompt_builder.go#L1-L216)
- [server.go:193-239](file://internal/server/server.go#L193-L239)
- [AGENT.example.md:1-51](file://internal/prompt/AGENT.example.md#L1-L51)
- [MEMORY.example.md:1-33](file://internal/prompt/MEMORY.example.md#L1-L33)