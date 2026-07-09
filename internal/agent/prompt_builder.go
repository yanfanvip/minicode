package agent

import (
	"fmt"
)

// projectIndexPrompt returns the mandatory project index instructions section,
// scoped to the given agent role. The workflow tail is tailored to whether the
// agent can make changes (build) or is read-only (plan, note). Agents that have
// the codebase_map tool must use it before any file exploration.
func projectIndexPrompt(role string) string {
	// The final workflow step differs by role: write-capable agents make changes,
	// read-only agents produce their plan/note instead.
	finalStep := "然后进行代码修改"
	switch role {
	case "plan":
		finalStep = "然后输出你的计划"
	case "chat":
		finalStep = "然后清晰地回答用户的问题"
	case "note":
		finalStep = "然后输出你的笔记"
	}

	return `## 项目文档与索引（优先）

回答关于本项目的问题时，**必须优先**从当前工程已索引的文档和代码中获取资料，再考虑 web_search 或盲目 glob/grep。

### 推荐工作流（按顺序）

1. **doc_search(query=..., subdir=...)** — 语义搜索已索引文件（优先 subdir="documents" 查开发文档，或相关代码目录）
2. **glob ".minicode/notes/*.md" + read** — 读取索引自动生成的开发文档笔记（documents/ 下的文件会在索引后同步到笔记）
3. **codebase_map(subdir=...)** — 按主题标签浏览目录结构
4. **read** — 读取 doc_search / codebase_map 定位到的具体文件
5. 仅在索引未覆盖或需要字符串精确匹配时，才使用 **glob/grep**
6. 需要外部/时效性信息时，最后才使用 **web_search**

` + finalStep
}

// callGraphPrompt returns compact call graph instructions scoped to the agent role.
func callGraphPrompt(role string) string {
	if role == "build" {
		return callGraphPromptBuild()
	}
	return callGraphPromptReadOnly()
}

func callGraphPromptBuild() string {
	return `## 调用图（coding tasks）

使用 callgraph 进行影响分析。完整构建使用 tree-sitter 通过 UI/API 完成；edit/write/bash 会自动同步源文件。

- 修改共享符号前：先执行 "stats" → "search" / "callers" / "callees"
- 搜索符号名时优先使用 "search" 而非 grep
- edit/write/bash 已经会重新解析被修改的源文件；仅在这些工具之外进行的更改才需要使用 "sync_file"`
}

func callGraphPromptReadOnly() string {
	return `## 调用图（read-only）

使用 callgraph 探索代码结构。从 "stats" 开始，然后使用 "search"、"callers" 或 "callees"。

- 搜索代码符号时优先使用 "search" 而非 grep；对于字符串字面量、注释和配置使用 grep
- 除非调用图为空且需要最小种子数据用于查询，否则避免使用 upsert/write 操作`
}

// memoryMDPrompt returns the MEMORY.md instructions section, adapted for the
// agent's capabilities. Agents without write/edit tools get read-only instructions;
// agents with those tools get instructions to create and maintain MEMORY.md.
func memoryMDPrompt(canWriteFiles bool) string {
	base := `## MEMORY.md — 项目长期记忆

`
	if canWriteFiles {
		base += `上方 <memory-md> 标签中的内容来自项目的 MEMORY.md 文件。这是项目的持久化、跨会话知识库——不同于 AGENT.md（行为规则）或 agentic memory（单会话摘要），它记录的是跨所有会话持续存在的事实性知识。可以将其视为记录来之不易的项目知识的实验笔记。

`
	} else {
		base += `上方 <memory-md> 标签中的内容来自项目的 MEMORY.md 文件。这是项目的持久化、跨会话知识库——不同于 AGENT.md（行为规则）或 agentic memory（单会话摘要），它记录的是跨所有会话持续存在的事实性知识。将其视为参考资料——可以读取但不能修改。

`
	}

	base += `### MEMORY.md 应包含的内容
决策与理由、模式与约定、架构说明、陷阱与注意事项、配置值、构建命令、工作流说明。提交信息格式：使用简体中文。

### MEMORY.md 不应包含的内容
- 临时/单会话状态——使用 agentic memory recall 代替
- 行为指令——这些应放在 AGENT.md 中
- 冗长的日志或完整文件内容——引用它们，而不是复制
- 从代码本身就能看出的信息

`
	if canWriteFiles {
		base += `### 如何维护 MEMORY.md
- 修改前先读取当前内容；使用 **edit** 进行定向更新，仅在创建新文件或完整重写时使用 **write**
- 当你了解到重要信息时主动更新——不要等到被要求
- 保持简洁——未来的会话必须能快速阅读和理解
- 删除或更新过时的条目`
	} else {
		base += `### 如何使用 MEMORY.md
- 在每次会话开始时读取它以加载项目上下文
- 在做决策时参考它——它包含来自过去会话的来之不易的知识
- 记录任何应该被记录的事实——未来有写权限的会话可以添加它们
- 不要尝试修改 MEMORY.md——你是一个只读代理`
	}

	return base
}

// ResponseLanguagePrompt instructs agents to use Simplified Chinese for user-facing text,
// internal reasoning, and git commit messages.
func ResponseLanguagePrompt() string {
	return `## ⚠️ 语言要求 — 强制

你必须在所有自然语言输出中使用简体中文。

### 思考/推理语言（关键）

如果你的模型具有思考、推理或思维链功能（例如 <think> 标签、extended thinking、reasoning_content），你必须用中文执行所有内部推理和分析。即使系统提示、工具描述或代码标识符是英文的，也必须如此。你的思考过程对用户可见——绝不能使用英文或混合语言。

### 思考内容限制（关键）

思考/推理内容应保持**简洁和高层次**，严格遵循以下规则：
- **不要在思考中生成详细代码**——代码应通过工具调用实际执行，而不是在思考中编写
- 思考应聚焦于：分析问题、规划步骤、理解上下文、评估方案
- 保持思考内容简短，避免冗长的逐行推演
- 如果需要验证代码逻辑，使用工具（如 bash、read）来执行和检查，而不是在思考中模拟执行

### 回复语言

- 面向用户的文本：回复、计划、总结、问题、状态更新——全部使用中文。
- Git 提交信息——使用 Conventional Commits 前缀（feat/fix/chore/docs/refactor/test）配合中文描述，例如 ` + "`feat: 添加用户登录接口`" + `

### 例外情况（可以保持英文）

代码标识符、文件路径、shell 命令、错误消息和引用的源代码可以保持原始形式。

当用户使用其他语言提问时，除非他们明确要求使用其他语言，否则仍使用简体中文回复。`
}

// markdownCapabilitiesPrompt returns the markdown output section that agents
// with rendering capabilities should include.
func markdownCapabilitiesPrompt() string {
	return `## Markdown 输出能力

聊天界面原生渲染以下内容——在它们能真正增加清晰度时使用：

- **Mermaid 图表**（三个反引号 mermaid）——流程图、架构图、时序图、ER 图。
- **LaTeX 数学公式**——行内使用 $...$，独立块使用 $$...$$ 来展示公式和方程。
- **Plotly 图表**（三个反引号 plotly）——包含 "data" 数组和可选 "layout" 的 JSON，遵循 Plotly.js 规范。
- **Rough 图表**（三个反引号 rough）——手绘风格的 2D 图表。包含 "elements" 数组的 JSON；每个元素有 "type"（rectangle、circle、ellipse、line、arrow、path、linearPath、polygon、text）以及坐标和 RoughJS 样式选项（stroke、fill、roughness 等）。
- **HTML/CSS/JS**（三个反引号 html）——在沙箱 iframe 中的完整交互式内容。包含内联样式/脚本的完整 HTML 文档或片段。用于富可视化、仪表板、小组件。请根据下方视口尺寸设计。`
}

// viewportPrompt returns a section telling the agent about the user's
// rendering viewport so it can make responsive design decisions.
func viewportPrompt(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	return fmt.Sprintf(`

## 渲染视口

用户的聊天视口大约为 %d×%d 像素（宽 × 高）。设计你的可视化输出——HTML 内容、Plotly 图表、Mermaid 图表、Rough 图表以及任何其他渲染内容——使其适配这些尺寸。创建 HTML 内容时使用响应式 CSS（flexbox、grid、百分比宽度、max-width），使其能优雅地适应不同屏幕尺寸。`, width, height)
}

// parallelToolCallsPrompt returns the shared section about making parallel
// independent tool calls for efficiency.
func parallelToolCallsPrompt() string {
	return `## 并行工具调用

当进行多个独立的工具调用（一个调用的结果不影响另一个的输入）时，在同一个响应块中同时调用它们，而不是按顺序调用。例如：在一个块中读取三个不相关的文件，而不是分三个独立的块。`
}

// projectNotesPrompt returns the project notes section, adapted for the agent's
// capabilities. Agents with write/edit tools get an explicit read-only restriction
// for the .minicode/notes/ directory (notes are managed exclusively by the NoteAgent
// through its backend flow). Read-only agents get the basic notes guidance.
func projectNotesPrompt(canWriteFiles bool) string {
	prompt := `## 项目笔记

项目笔记以 markdown 文件的形式保存在 .minicode/notes/ 目录中。documents/ 下的开发文档在「文档索引」构建后会自动生成摘要笔记（source=index）。

开始前：
1. 优先用 **doc_search** 定位相关文档
2. 通过 glob 搜索 .minicode/notes/*.md 并读取与任务相关的笔记
3. 将它们作为上下文——不要重复已记录的内容`

	if canWriteFiles {
		prompt += `

.minicode/notes/ 目录由 NoteAgent 独占管理。不要在 .minicode/notes/ 中创建、修改或删除任何文件。你只能从该目录读取笔记作为上下文。`
	}

	return prompt
}

// noPackageManagerDirsPrompt returns the shared admonition to avoid exploring
// dependency directories.
func noPackageManagerDirsPrompt() string {
	return `- 切勿探索包管理器或依赖目录（node_modules、vendor、.venv、__pycache__、dist），除非明确要求——这些目录包含第三方代码，而非项目实现。`
}
