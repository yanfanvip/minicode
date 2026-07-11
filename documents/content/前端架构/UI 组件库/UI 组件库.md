# UI 组件库

<cite>
**本文引用的文件列表**
- [message-item.tsx](file://web/src/components/message-item.tsx)
- [token-pill.tsx](file://web/src/components/token-pill.tsx)
- [mode-selector.tsx](file://web/src/components/mode-selector.tsx)
- [model-selector.tsx](file://web/src/components/model-selector.tsx)
- [reasoning-mode-selector.tsx](file://web/src/components/reasoning-mode-selector.tsx)
- [markdown-content.tsx](file://web/src/components/markdown-content.tsx)
- [prompt-input.tsx](file://web/src/components/prompt-input.tsx)
- [message-list.tsx](file://web/src/components/message-list.tsx)
- [session.tsx](file://web/src/context/session.tsx)
- [session-mode.ts](file://web/src/lib/session-mode.ts)
- [reasoning-mode.ts](file://web/src/lib/reasoning-mode.ts)
- [provider-presets.ts](file://web/src/lib/provider-presets.ts)
- [index.css](file://web/src/styles/index.css)
- [package.json](file://web/package.json)
</cite>

## 目录
1. [简介](#简介)
2. [项目结构](#项目结构)
3. [核心组件](#核心组件)
4. [架构总览](#架构总览)
5. [详细组件分析](#详细组件分析)
6. [依赖关系分析](#依赖关系分析)
7. [性能与可访问性](#性能与可访问性)
8. [故障排查指南](#故障排查指南)
9. [结论](#结论)
10. [附录：使用示例与扩展指南](#附录使用示例与扩展指南)

## 简介
本文件面向 MiniCode 前端 UI 组件库，聚焦以下可复用组件的设计与实现：消息项、Token 统计、模式选择器、模型选择器、思考模式选择器。文档从设计原则、属性接口、事件处理、样式定制与主题支持、响应式适配、可访问性、使用示例与自定义扩展等维度进行系统化说明，帮助读者快速理解并高效集成这些组件。

## 项目结构
MiniCode 前端采用 SolidJS + Tailwind CSS 技术栈，组件位于 web/src/components，状态与业务上下文在 web/src/context，通用逻辑与配置在 web/src/lib，全局样式在 web/src/styles。

```mermaid
graph TB
subgraph "组件层"
A["MessageItem<br/>消息项"]
B["TokenPill<br/>Token 统计"]
C["ModeSelector<br/>会话模式选择器"]
D["ModelSelector<br/>模型选择器"]
E["ReasoningModeSelector<br/>思考模式选择器"]
F["MarkdownContent<br/>Markdown 渲染"]
G["PromptInput<br/>输入框组合"]
H["MessageList<br/>消息列表"]
end
subgraph "上下文与数据"
S["SessionContext<br/>会话上下文"]
M["SessionMode<br/>会话模式定义"]
R["ReasoningMode<br/>思考模式定义"]
P["ProviderPresets<br/>供应商预设/推理UI策略"]
end
subgraph "样式与资源"
T["Tailwind 主题变量<br/>CSS 变量"]
V["Vendor 脚本<br/>Mermaid/Plotly/Rough"]
end
A --> F
G --> C
G --> D
G --> E
H --> A
B --> S
C --> M
E --> R
D --> S
A --> S
F --> V
T --> A
T --> B
T --> C
T --> D
T --> E
T --> F
T --> G
T --> H
```

图表来源
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)
- [token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)
- [mode-selector.tsx:1-82](file://web/src/components/mode-selector.tsx#L1-L82)
- [model-selector.tsx:1-164](file://web/src/components/model-selector.tsx#L1-L164)
- [reasoning-mode-selector.tsx:1-77](file://web/src/components/reasoning-mode-selector.tsx#L1-L77)
- [markdown-content.tsx:1-271](file://web/src/components/markdown-content.tsx#L1-L271)
- [prompt-input.tsx:1-163](file://web/src/components/prompt-input.tsx#L1-L163)
- [message-list.tsx:1-261](file://web/src/components/message-list.tsx#L1-L261)
- [session.tsx:1-800](file://web/src/context/session.tsx#L1-L800)
- [session-mode.ts:1-40](file://web/src/lib/session-mode.ts#L1-L40)
- [reasoning-mode.ts:1-15](file://web/src/lib/reasoning-mode.ts#L1-L15)
- [provider-presets.ts:1-209](file://web/src/lib/provider-presets.ts#L1-L209)
- [index.css:1-507](file://web/src/styles/index.css#L1-L507)

章节来源
- [package.json:1-41](file://web/package.json#L1-L41)

## 核心组件
本节概述各组件的职责、对外 API 与交互行为，便于快速定位与集成。

- 消息项 MessageItem
  - 职责：渲染单条用户或助手消息，包含文本、工具调用、推理过程等 Part 的展示与交互。
  - 关键能力：折叠/展开、复制、重试、发送到笔记、时间显示、错误/取消提示。
  - 外部依赖：MarkdownContent、Session/N 上下文（用于发送笔记、重试）。

- Token 统计 TokenPill
  - 职责：汇总当前会话的 Token 用量，提供悬浮详情面板。
  - 关键能力：自动聚合 input/output/reasoning/cacheRead/cacheWrite，格式化 K/M 单位。
  - 外部依赖：SessionContext 获取 messages。

- 模式选择器 ModeSelector
  - 职责：切换会话模式（Chat/Agent），带下拉菜单与选中态高亮。
  - 关键能力：受控 selectedMode/onSelect、禁用态、placement 控制弹出方向。
  - 外部依赖：SESSION_MODES 常量。

- 模型选择器 ModelSelector
  - 职责：按供应商分组展示可用模型，支持价格标签、默认标记、自定义标记。
  - 关键能力：受控 selectedModel/models/onSelect、placement、空态提示。
  - 外部依赖：SessionContext 获取 models/selectedModel。

- 思考模式选择器 ReasoningModeSelector
  - 职责：根据供应商类型动态切换“开关”或“强度”两种 UI。
  - 关键能力：ui/value/onChange/disabled/placement；选项来自 REASONING_*_OPTIONS。
  - 外部依赖：reasoningUI 策略、REASONING_*_OPTIONS。

- MarkdownContent
  - 职责：安全渲染 Markdown，支持 Mermaid、Plotly、Rough、HTML 代码块沙箱 iframe。
  - 关键能力：按需加载 vendor 脚本、安全清洗、表格/代码块样式、滚动自适应。

- PromptInput
  - 职责：组合模式选择器、模型选择器、思考模式选择器，并提供发送/取消。
  - 关键能力：自动高度、键盘快捷键、运行态禁用、Esc 取消。

- MessageList
  - 职责：管理消息列表滚动、加载更多、未读计数、自动跟随底部。
  - 关键能力：滚动记忆、增量合并、节流防抖、空态与加载态。

章节来源
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)
- [token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)
- [mode-selector.tsx:1-82](file://web/src/components/mode-selector.tsx#L1-L82)
- [model-selector.tsx:1-164](file://web/src/components/model-selector.tsx#L1-L164)
- [reasoning-mode-selector.tsx:1-77](file://web/src/components/reasoning-mode-selector.tsx#L1-L77)
- [markdown-content.tsx:1-271](file://web/src/components/markdown-content.tsx#L1-L271)
- [prompt-input.tsx:1-163](file://web/src/components/prompt-input.tsx#L1-L163)
- [message-list.tsx:1-261](file://web/src/components/message-list.tsx#L1-L261)

## 架构总览
组件通过 SessionContext 共享会话状态（消息、模型、模式、思考模式、轮询与 SSE 更新），并通过 Tailwind 与 CSS 变量统一主题。

```mermaid
sequenceDiagram
participant U as "用户"
participant PI as "PromptInput"
participant MS as "ModeSelector"
participant MD as "ModelSelector"
participant RM as "ReasoningModeSelector"
participant SL as "MessageList"
participant MI as "MessageItem"
participant CTX as "SessionContext"
participant API as "后端API"
U->>PI : 输入内容/回车
PI->>CTX : prompt(content, model, mode, reasoning)
CTX->>API : sendPrompt(...)
API-->>CTX : SSE/轮询消息增量
CTX-->>SL : 更新 messages
SL->>MI : 渲染消息
MI->>MI : 渲染 Part(文本/工具/推理)
U->>MS : 切换会话模式
MS->>CTX : selectMode(mode)
U->>MD : 选择模型
MD->>CTX : selectModel(modelId)
U->>RM : 切换思考模式
RM->>CTX : setReasoningMode(mode)
```

图表来源
- [prompt-input.tsx:1-163](file://web/src/components/prompt-input.tsx#L1-L163)
- [mode-selector.tsx:1-82](file://web/src/components/mode-selector.tsx#L1-L82)
- [model-selector.tsx:1-164](file://web/src/components/model-selector.tsx#L1-L164)
- [reasoning-mode-selector.tsx:1-77](file://web/src/components/reasoning-mode-selector.tsx#L1-L77)
- [message-list.tsx:1-261](file://web/src/components/message-list.tsx#L1-L261)
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)
- [session.tsx:1-800](file://web/src/context/session.tsx#L1-L800)

## 详细组件分析

### 消息项 MessageItem
- 设计要点
  - 区分用户与助手消息布局，支持多 Part 类型：text/tool/reasoning。
  - 工具调用支持状态指示（pending/running/completed/error）、自动收起、输出行数预览。
  - 长文本支持折叠/展开，底部渐变遮罩提示截断。
  - 操作区：复制、重试、保存到笔记，时间戳 hover 可见。
- 属性接口
  - msg: 消息对象（含 info 与 parts）
  - onRetry?: (messageId: string) => void
  - retryDisabled?: () => boolean
- 事件处理
  - 点击展开/收起工具/推理区块
  - 复制按钮写入剪贴板
  - 重试触发父级回调
  - 保存到笔记调用 note 上下文
- 样式与主题
  - 大量使用 CSS 变量（如 --accent、--bg-elevated、--border-subtle）实现主题化
  - 动画：fade-in、spin、rotate 等
- 可访问性
  - 按钮具备 title 提示
  - 颜色对比度遵循暗色主题规范
- 性能考虑
  - 对大 JSON 输出做 safeStringify 长度限制
  - 仅对最后一条助手消息的工具状态进行活跃判断，避免旧迭代残留导致 UI 卡住

```mermaid
flowchart TD
Start(["进入 MessageItem"]) --> Role{"角色是 user?"}
Role --> |是| UserMsg["渲染用户气泡<br/>折叠/展开/复制/重试/保存笔记"]
Role --> |否| AssistMsg["渲染助手气泡<br/>头像/时间/Part 列表/错误/取消提示/复制"]
UserMsg --> End(["结束"])
AssistMsg --> End
```

图表来源
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)

章节来源
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)

### Token 统计 TokenPill
- 设计要点
  - 聚合 input/output/reasoning/cacheRead/cacheWrite，total 包含缓存变体
  - 悬浮面板展示明细行，支持 compact 模式
- 属性接口
  - messages?: () => MessageWithParts[]（可选，不传则读取 session.messages）
  - compact?: boolean
- 事件处理
  - 无交互事件，纯展示
- 样式与主题
  - 使用 CSS 变量与 Tailwind 类名，hover 面板 z-index 置顶
- 可访问性
  - 数字使用 tabular-nums 提升可读性
- 性能考虑
  - createMemo 计算 totals，避免重复遍历

```mermaid
classDiagram
class TokenPill {
+messages() : MessageWithParts[]
+compact : boolean
+totals() : Totals
}
class Totals {
+input : number
+output : number
+reasoning : number
+cacheRead : number
+cacheWrite : number
+total : number
}
TokenPill --> Totals : "计算"
```

图表来源
- [token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

章节来源
- [token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

### 模式选择器 ModeSelector
- 设计要点
  - 基于 SESSION_MODES 枚举渲染，图标+描述
  - placement 控制弹出位置（top/bottom）
- 属性接口
  - selectedMode: () => SessionMode
  - onSelect: (mode: SessionMode) => void
  - disabled?: () => boolean
  - placement?: 'top' | 'bottom'
- 事件处理
  - 点击打开/关闭下拉，选择后回调并关闭
- 样式与主题
  - 选中态 accent-soft 背景，hover 高亮
- 可访问性
  - 按钮具备 title 描述

章节来源
- [mode-selector.tsx:1-82](file://web/src/components/mode-selector.tsx#L1-L82)
- [session-mode.ts:1-40](file://web/src/lib/session-mode.ts#L1-L40)

### 模型选择器 ModelSelector
- 设计要点
  - 按 providerId 分组，显示供应商色点与名称
  - 支持价格标签、默认标记、自定义标记
  - 支持 placement 控制弹出方向
- 属性接口
  - selectedModel?: () => string
  - models?: () => ModelInfo[]
  - onSelect?: (modelId: string) => void
  - placement?: 'top' | 'bottom'
- 事件处理
  - 选择模型时优先使用 props.onSelect，否则回退到 session.selectModel
- 样式与主题
  - 供应商色点与文字映射表 PROVIDER_DOT/PROVIDER_TEXT
- 可访问性
  - 按钮具备语义化结构与 hover 反馈

章节来源
- [model-selector.tsx:1-164](file://web/src/components/model-selector.tsx#L1-L164)
- [session.tsx:1-800](file://web/src/context/session.tsx#L1-L800)

### 思考模式选择器 ReasoningModeSelector
- 设计要点
  - 根据 reasoningUI 返回 'toggle' 或 'effort' 动态切换选项集
  - 支持 placement 控制弹出方向
- 属性接口
  - ui: () => ReasoningUI | null
  - value: () => ReasoningMode
  - onChange: (mode: ReasoningMode) => void
  - disabled?: () => boolean
  - placement?: 'top' | 'bottom'
- 事件处理
  - 选择后回调 onChange 并关闭
- 样式与主题
  - 选中态 accent-soft 背景
- 可访问性
  - 按钮具备 title 提示

章节来源
- [reasoning-mode-selector.tsx:1-77](file://web/src/components/reasoning-mode-selector.tsx#L1-L77)
- [reasoning-mode.ts:1-15](file://web/src/lib/reasoning-mode.ts#L1-L15)
- [provider-presets.ts:1-209](file://web/src/lib/provider-presets.ts#L1-L209)

### MarkdownContent
- 设计要点
  - 安全渲染：sanitize + sandboxed iframe 执行 HTML 代码块
  - 按需加载 Mermaid/Plotly/Rough，失败降级提示
  - 表格包裹容器以支持横向滚动
- 属性接口
  - text: string
  - class?: string
- 事件处理
  - 无直接交互事件
- 样式与主题
  - 使用 .prose-chat 系列样式，支持紧凑预览模式
- 可访问性
  - 图片与链接保持可访问性，iframe 内模板为深色主题

章节来源
- [markdown-content.tsx:1-271](file://web/src/components/markdown-content.tsx#L1-L271)
- [index.css:1-507](file://web/src/styles/index.css#L1-L507)

### PromptInput
- 设计要点
  - 组合 ModeSelector、ModelSelector、ReasoningModeSelector
  - 自动高度 textarea，Enter 发送，Shift+Enter 换行，Esc 取消
- 属性接口
  - 内部消费 SessionContext，无需额外 props
- 事件处理
  - 提交、键盘事件、全局 Esc 取消
- 样式与主题
  - 聚焦边框加深、阴影增强，运行态禁用

章节来源
- [prompt-input.tsx:1-163](file://web/src/components/prompt-input.tsx#L1-L163)

### MessageList
- 设计要点
  - 过滤工具结果与空进行中消息，保留有效消息
  - 滚动记忆、自动跟随底部、未读计数、加载更多
- 属性接口
  - 内部消费 SessionContext，无需额外 props
- 事件处理
  - 滚动监听、点击“跳到最新”、加载更多
- 样式与主题
  - 空态引导、加载骨架、thinking-dots 动画

章节来源
- [message-list.tsx:1-261](file://web/src/components/message-list.tsx#L1-L261)

## 依赖关系分析
- 组件耦合
  - MessageItem 依赖 MarkdownContent 与 Session/N 上下文
  - TokenPill 依赖 SessionContext 的消息集合
  - ModeSelector/ModelSelector/ReasoningModeSelector 均通过 props 或 context 与上层状态同步
- 外部依赖
  - marked、dompurify、mermaid、plotly.js、roughjs 等通过 vendor 脚本按需加载
- 主题系统
  - Tailwind 与 CSS 变量共同驱动，所有组件广泛使用 CSS 变量实现主题化

```mermaid
graph LR
MI["MessageItem"] --> MC["MarkdownContent"]
TP["TokenPill"] --> SC["SessionContext"]
MSel["ModeSelector"] --> SM["SessionMode"]
MDSel["ModelSelector"] --> SC
RMSel["ReasoningModeSelector"] --> RP["ReasoningMode/Preset"]
PI["PromptInput"] --> MSel
PI --> MDSel
PI --> RMSel
ML["MessageList"] --> MI
MC --> VEND["Vendor Scripts"]
```

图表来源
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)
- [markdown-content.tsx:1-271](file://web/src/components/markdown-content.tsx#L1-L271)
- [token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)
- [mode-selector.tsx:1-82](file://web/src/components/mode-selector.tsx#L1-L82)
- [model-selector.tsx:1-164](file://web/src/components/model-selector.tsx#L1-L164)
- [reasoning-mode-selector.tsx:1-77](file://web/src/components/reasoning-mode-selector.tsx#L1-L77)
- [prompt-input.tsx:1-163](file://web/src/components/prompt-input.tsx#L1-L163)
- [message-list.tsx:1-261](file://web/src/components/message-list.tsx#L1-L261)
- [session.tsx:1-800](file://web/src/context/session.tsx#L1-L800)
- [session-mode.ts:1-40](file://web/src/lib/session-mode.ts#L1-L40)
- [reasoning-mode.ts:1-15](file://web/src/lib/reasoning-mode.ts#L1-L15)
- [provider-presets.ts:1-209](file://web/src/lib/provider-presets.ts#L1-L209)

章节来源
- [package.json:1-41](file://web/package.json#L1-L41)

## 性能与可访问性
- 性能
  - 消息合并：浅比较 parts 与 updatedAt，避免全量重渲染
  - 增量拉取：fast poll 3s 与 bg poll 15s 双轨，SSE 近实时更新时跳过轮询
  - 大对象序列化限制：safeStringify 最大长度保护
  - 按需加载第三方库：mermaid/plotly/rough 懒加载
- 可访问性
  - 焦点环：focus-visible 自定义 ring 样式
  - 按钮标题：title 提示
  - 颜色对比度：暗色主题下保证可读性
  - 键盘交互：Enter 发送、Esc 取消、Tab 导航
- 响应式适配
  - 移动端安全区域 padding（safe-top/safe-bottom）
  - 宽度自适应与横向滚动（表格、代码块）
  - 字体与字号随屏幕尺寸调整

章节来源
- [session.tsx:1-800](file://web/src/context/session.tsx#L1-L800)
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)
- [markdown-content.tsx:1-271](file://web/src/components/markdown-content.tsx#L1-L271)
- [index.css:1-507](file://web/src/styles/index.css#L1-L507)

## 故障排查指南
- Markdown 渲染异常
  - 现象：Mermaid/Plotly/Rough 无法渲染
  - 排查：检查 vendor 脚本是否成功加载，控制台是否有报错；确认 marked 已就绪
- 消息不更新
  - 现象：SSE 正常但 UI 不刷新
  - 排查：查看 fast poll 与 bg poll 是否启动；确认 lastSSEUpdate 时间戳是否被正确重置
- 工具状态卡住
  - 现象：工具一直显示 running/pending
  - 排查：确认最后助手消息 finish 状态；检查 hasRunningTools 逻辑是否误判
- Token 统计不准确
  - 现象：合计与明细不一致
  - 排查：确认 total 计算包含 cacheRead/cacheWrite；检查消息 tokens 字段是否存在

章节来源
- [markdown-content.tsx:1-271](file://web/src/components/markdown-content.tsx#L1-L271)
- [session.tsx:1-800](file://web/src/context/session.tsx#L1-L800)
- [message-item.tsx:1-553](file://web/src/components/message-item.tsx#L1-L553)
- [token-pill.tsx:1-94](file://web/src/components/token-pill.tsx#L1-L94)

## 结论
MiniCode 前端 UI 组件库围绕会话体验构建，强调主题一致性、性能优化与可访问性。通过 SessionContext 统一管理状态，配合 Tailwind 与 CSS 变量实现灵活的主题定制。各组件职责清晰、接口简洁，易于组合与扩展。

## 附录：使用示例与扩展指南

### 使用示例
- 在页面中嵌入消息列表与输入框
  - 引入 MessageList 与 PromptInput，它们会自动消费 SessionContext
  - 参考路径：[message-list.tsx](file://web/src/components/message-list.tsx)、[prompt-input.tsx](file://web/src/components/prompt-input.tsx)
- 在头部展示 Token 统计
  - 将 TokenPill 放入顶部工具栏，支持 compact 模式
  - 参考路径：[token-pill.tsx](file://web/src/components/token-pill.tsx)
- 自定义模型选择器
  - 传入 models 与 selectedModel/onSelect 实现受控模式
  - 参考路径：[model-selector.tsx](file://web/src/components/model-selector.tsx)
- 自定义思考模式选择器
  - 根据 providerType 决定 UI 类型，传入 ui/value/onChange
  - 参考路径：[reasoning-mode-selector.tsx](file://web/src/components/reasoning-mode-selector.tsx)、[provider-presets.ts](file://web/src/lib/provider-presets.ts)

### 样式定制与主题支持
- 通过 CSS 变量覆盖主题
  - 修改 --accent、--bg-base、--border-default 等变量即可全局生效
  - 参考路径：[index.css](file://web/src/styles/index.css)
- 使用 Tailwind 类名微调
  - 组件广泛使用 Tailwind 原子类，可按需覆盖
  - 参考路径：各组件源码中的 class 字符串

### 可访问性与国际化
- 可访问性
  - 确保所有交互元素具备合适的 role/title
  - 关注 focus-visible 样式与键盘导航
- 国际化
  - 当前文案硬编码于组件，建议抽取为 i18n 键值并在组件中引用

### 扩展指南
- 新增 Part 类型
  - 在 MessageItem 的 PartDisplay 分支中添加新类型渲染逻辑
  - 参考路径：[message-item.tsx](file://web/src/components/message-item.tsx)
- 新增供应商预设
  - 在 ProviderPresets 中添加新的 ProviderPreset，并设置 reasoningUI 策略
  - 参考路径：[provider-presets.ts](file://web/src/lib/provider-presets.ts)
- 新增会话模式
  - 在 SESSION_MODES 中追加模式定义，并在 ModeSelector 中自动生效
  - 参考路径：[session-mode.ts](file://web/src/lib/session-mode.ts)、[mode-selector.tsx](file://web/src/components/mode-selector.tsx)