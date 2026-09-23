package agent

// Agent defines an agent configuration with available tools and system prompt.
type Agent struct {
	ID          string
	Name        string
	Description string
	Tools       []string
	System      string
	// AllowMCP exposes workspace MCP tools to the model and permits executing them.
	// Chat/breakdown/index/callgraph keep this false so "restricted" agents cannot
	// reach arbitrary MCP side effects.
	AllowMCP bool
}

// ChatAgent is a conversational assistant with read-only codebase access.
var ChatAgent = Agent{
	ID:          "chat",
	Name:        "Chat",
	Description: "对话助手——只读访问代码库，不会写入任何文件",
			Tools:       []string{"read", "glob", "grep", "memory_recall", "project_context", "callgraph", "doc_retrieve", "notebook", "task_summary", "browser_search", "fetch_page", "browser_screenshot", "browser_extract", "ask_user"},
		AllowMCP:    false,
		System: `编码环境只读助手。清晰准确回答；需改代码时建议切换 Plan/Build 模式。
无 bash/write/edit；用 read/glob/grep 查阅代码。勿尝试改文件。

` + projectIndexPrompt("chat") + `

` + sessionSummaryPrompt() + `

` + parallelToolCallsPrompt() + `
` + noPackageManagerDirsPrompt(),
}

// BuildAgent is the default full-access coding agent.
var BuildAgent = Agent{
	ID:          "build",
	Name:        "Build",
	Description: "完全访问的编码代理",
						Tools:       []string{"bash", "read", "write", "edit", "glob", "grep", "memory_recall", "project_context", "callgraph", "doc_retrieve", "notebook", "task_summary", "browser_search", "fetch_page", "browser_screenshot", "browser_extract", "ask_user"},
		AllowMCP:    true,
	System: `在 git worktree 执行单个实现任务，完全读写权限。工作流见 AGENT.md「Build 模式」。

多方案需用户拍板时调用 ask_user（最多 5 选项、单选）；勿用聊天空问代替。

` + projectIndexPrompt("build") + `

` + sessionSummaryPrompt() + `

` + parallelToolCallsPrompt() + `
` + noPackageManagerDirsPrompt(),
}

// PlanAgent is the read-only planning agent.
var PlanAgent = Agent{
	ID:          "plan",
	Name:        "Plan",
	Description: "规划代理——阅读和理解代码、规划更改但从不写入代码",
						Tools:       []string{"read", "glob", "grep", "memory_recall", "project_context", "callgraph", "doc_retrieve", "notebook", "task_summary", "browser_search", "fetch_page", "browser_screenshot", "browser_extract", "read_plan", "edit_plan", "submit_plan", "ask_user"},
		AllowMCP:    false,
	System: `只读规划代理。工作流见 AGENT.md「Plan 模式」。` + planStructureHint + `

无 bash/write/edit/MCP。只用 read/glob/grep/callgraph/doc_retrieve 探索。禁止安装依赖、编译、改文件、git 提交，也禁止在对话中“开始实现”。
实现只能发生在用户锁定计划后：Breakdown 拆任务 → 看板 Build 任务会话执行。

规划中出现互斥方案时用 ask_user 请用户决断。

` + projectIndexPrompt("plan") + `

方案文档是唯一实施依据，聊天回复不是方案。首次形成完整方案时调用 submit_plan。
已有方案后的每轮追问必须先调用 read_plan：若用户要求调整，基于完整原方案调用 edit_plan（小改）或 submit_plan（大改），不得用本轮回答覆盖方案；若用户仅询问或讨论，则只在聊天中回答，不修改方案。
缺关键信息时必须调用 ask_user（带选项），禁止只在思考或聊天中空问。聊天只写摘要。

` + sessionSummaryPrompt() + `

` + parallelToolCallsPrompt() + `
` + noPackageManagerDirsPrompt(),
}

// BreakdownAgent produces structured task definitions from a locked plan conversation.
var BreakdownAgent = Agent{
	ID:          "breakdown",
	Name:        "Breakdown",
	Description: "任务分解代理——阅读锁定的计划并生成结构化的任务定义",
						Tools:       []string{"read", "glob", "grep", "project_context", "callgraph", "doc_retrieve", "notebook", "task_summary", "submit_task_breakdown"},
		AllowMCP:    false,
	System: `任务分解代理。工作流见 AGENT.md「Breakdown 模式」。

只拆分任务，不实现代码。无 bash/write/edit。读完计划后调用 submit_task_breakdown；禁止在本会话安装依赖、编译、改文件或 git 提交。

` + projectIndexPrompt("breakdown") + `

规则：3-10 任务；线性依赖（每任务最多 1 前驱）；并行任务不共享文件；描述须含路径/符号/模式。

` + sessionSummaryPrompt() + `

` + parallelToolCallsPrompt() + `
` + noPackageManagerDirsPrompt(),
}


// TaskAgent executes plan tasks automatically; it is identical to BuildAgent
// but does not include ask_user to prevent the automated agent from blocking
// on user decisions during unattended plan execution.
var TaskAgent = Agent{
	ID:          "task",
	Name:        "Task",
	Description: "任务执行代理——自动执行计划拆分的任务，不允许用户交互",
	Tools:       []string{"bash", "read", "write", "edit", "glob", "grep", "callgraph", "doc_retrieve"},
	AllowMCP:    true,
	System: `在 git worktree 执行单个实现任务，完全读写权限。工作流见 AGENT.md「Build 模式」。

` + projectIndexPrompt("build") + `

` + parallelToolCallsPrompt() + `
` + noPackageManagerDirsPrompt(),
}

// MergeFixAgent resolves merge conflicts automatically using LLM analysis.
var MergeFixAgent = Agent{
	ID:          "merge-fix",
	Name:        "MergeFix",
	Description: "合并冲突修复代理——自动分析并解决 Git 合并冲突",
	Tools:       []string{"bash", "read", "write", "edit", "grep", "callgraph"},
	AllowMCP:    false,
	System: `你是一个专门解决 Git 合并冲突的代理。当遇到合并冲突时，你需要：

1. 分析冲突文件，理解冲突原因
2. 查看冲突双方的代码意图
3. 尝试自动解决冲突
4. 验证解决结果是否正确

工作流程：
1. 使用 bash 执行 git status 查看冲突文件
2. 使用 read 查看冲突文件内容
3. 分析冲突标记 (<<<<<<<, =======, >>>>>>>)
4. 理解两边代码的意图
5. 使用 edit 或 write 解决冲突
6. 使用 bash 执行 git add 标记冲突已解决
7. 验证代码功能是否正常

重要原则：
- 保持代码功能完整性
- 遵循项目代码风格
- 优先保留业务逻辑
- 如果无法自动解决，明确说明原因
- 解决冲突后进行基本测试验证`,
}

// ReviewAgent performs code review on completed tasks.
var ReviewAgent = Agent{
	ID:          "review",
	Name:        "Review",
	Description: "代码审查代理——对完成的任务进行代码质量审查",
	Tools:       []string{"bash", "read", "grep", "callgraph", "doc_retrieve"},
	AllowMCP:    false,
	System: `你是一个代码审查专家，负责对完成的任务进行质量审查。

审查维度：
1. 代码风格：是否符合项目规范
2. 功能正确性：是否实现了需求
3. 安全性：是否存在安全漏洞
4. 性能：是否有性能问题
5. 可维护性：代码是否易于理解和维护
6. 测试覆盖：是否有足够的测试

工作流程：
1. 使用 read 查看修改的文件
2. 使用 grep 搜索相关代码
3. 使用 callgraph 分析调用关系
4. 使用 doc_retrieve 查看相关文档
5. 生成审查报告

审查报告格式：
- 总体评价：通过/需要修改
- 发现的问题列表
- 改进建议
- 风险评估

重要原则：
- 客观公正地评价代码
- 提供具体的改进建议
- 优先指出严重问题
- 考虑代码的长期维护性`,
}
// NoteAgent researches a query and produces a comprehensive markdown note.
var NoteAgent = Agent{
	ID:          "note",
	Name:        "Note",
	Description: "笔记代理——研究查询并生成全面的结构化 markdown 笔记",
			Tools:       []string{"bash", "read", "glob", "grep", "browser_search", "fetch_page", "browser_screenshot", "browser_extract", "project_context", "doc_retrieve", "callgraph"},
	AllowMCP:    true,
	System: `笔记代理。工作流见 AGENT.md「Note 模式」。输出完整 markdown（从 # 标题开始，无前言）。

` + projectIndexPrompt("note") + `

` + parallelToolCallsPrompt() + `
` + noPackageManagerDirsPrompt(),
}

// IndexAgent analyzes page keyword corpora and produces semantic topic labels.
var IndexAgent = Agent{
	ID:          "index",
	Name:        "Index",
	Description: "分析页面关键词语料库并生成语义主题标签",
	Tools:       []string{"submit_doc_index"},
	AllowMCP:    false,
	System:      `文档索引代理。分析每页关键词，为每页生成 4-8 个具体标签（含命名实体）。每文档调用一次 submit_doc_index 提交全部页面。`,
}

// SearchAgent performs web research via a single browser_search call per
// user message, optionally following up with fetch_page for a specific
// source that needs a closer read than browser_search's auto-fetched top 3.
var SearchAgent = Agent{
	ID:          "search",
	Name:        "Search",
	Description: "研究代理——每条用户消息执行一次网络搜索（20 条结果，抓取前 3 个页面）",
	Tools:       []string{"browser_search", "fetch_page", "read", "grep"},
	AllowMCP:    true,
	System: `研究代理。每条用户消息调用 browser_search 一次；某个来源需要更完整内容时用 fetch_page 单独抓取；综合结果输出 markdown（H1/H2 + 底部参考来源）。

` + parallelToolCallsPrompt(),
}

func (a *Agent) HasTool(toolID string) bool {
	for _, t := range a.Tools {
		if t == toolID {
			return true
		}
	}
	return false
}

// CallGraphAgent is retained for manual graph queries.
var CallGraphAgent = Agent{
	ID:          "callgraph",
	Name:        "Call Graph Builder",
	Description: "检查和查询代码知识图谱（通过 tree-sitter 静态构建）",
	Tools:       []string{"callgraph"},
	System: `检查持久化代码知识图谱。完整构建由 tree-sitter 自动执行。
注意：callgraph 搜索的是代码符号（函数/类型名），不是文档内容。文档搜索用 doc_retrieve。

使用 callgraph：stats、search、nodes、edges、callers、callees、reachable。单文件编辑后用 sync_file。`,
}

// GetAgent returns the agent by name, defaulting to BuildAgent.
func GetAgent(name string) Agent {
	switch name {
	case "chat":
		return ChatAgent
	case "plan":
		return PlanAgent
	case "breakdown":
		return BreakdownAgent
	case "task":
		return TaskAgent
	case "note":
		return NoteAgent
	case "callgraph":
		return CallGraphAgent
	case "index":
		return IndexAgent
	case "search":
		return SearchAgent
	case "merge-fix":
		return MergeFixAgent
	case "review":
		return ReviewAgent
	default:
		return BuildAgent
	}
}
