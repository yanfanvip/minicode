package agent

import (
	"fmt"
	"strings"
)

// projectIndexPrompt returns the mandatory project index instructions section,
// scoped to the given agent role.
func projectIndexPrompt(role string) string {
	recallLine := ""
	grepNum := "7"
	codebaseLine := "5. codebase_map — 仅已索引文档目录树(不含 .go 源码); 用 subdir 缩小范围\n6. read — 读取具体文件(大文件用 offset/limit)\n"
	if role == "breakdown" {
		codebaseLine = "5. read — 读取具体文件(大文件用 offset/limit)\n"
		grepNum = "6"
	} else if role != "note" && role != "search" && role != "callgraph" && role != "index" {
		recallLine = "7. memory_recall — 历史决策与会话记忆\n"
		grepNum = "8"
	}
	tail := `
初始探索可并行: callgraph search + doc_search。
需要外部信息时使用 web_search。`
	if role == "breakdown" {
		tail = `
初始探索可并行: callgraph search + doc_search。`
	}
	return `## 定位代码的工具优先顺序

0. 阅读 L0「项目定向」块（零工具）— 索引/调用图/笔记/记忆状态
1. project_overview — 定向信息不足时一次获取完整快照
2. callgraph search — 定位函数/类/类型符号(名称、路径、行号、签名)
3. doc_search — 语义搜索已索引文档与架构说明
4. read .minicode/notes/*.md — doc_search 命中后优先读索引笔记摘要
` + codebaseLine + recallLine + grepNum + `. grep/glob — 仅字符串字面量、注释或索引未就绪时回退` + tail
}

const projectIndexRefWhenAgentMD = `## 定位代码

探索顺序见 AGENT.md（L0 已注入）。禁止 glob **/*.go 摸底；定位阶段优先 callgraph/doc_search/note。

`

// substituteProjectIndexWhenAgentMD replaces the embedded workflow when AGENT.md is loaded.
func substituteProjectIndexWhenAgentMD(system, role string, hasAgentMD bool) string {
	if !hasAgentMD || role == "breakdown" || role == "callgraph" {
		return system
	}
	old := projectIndexPrompt(role)
	if strings.Contains(system, old) {
		return strings.Replace(system, old, projectIndexRefWhenAgentMD, 1)
	}
	return system
}

// roleWorkflowFallback returns compact inline workflow when AGENT.md is absent.
func roleWorkflowFallback(role string) string {
	switch role {
	case "build":
		return `## Build 工作流

读任务→定向探索→最小改动→验证(build/test)→git commit。不提交密钥；不破坏测试。`
	case "plan":
		return `## Plan 工作流

doc_search/note→定向探索→submit_plan(目标/上下文/方法/文件/决策/约束)。聊天只写摘要。`
	case "breakdown":
		return `## Breakdown 工作流

读计划→callgraph 验证→3-10 个可独立实现的任务→submit_task_breakdown。线性依赖链。`
	case "note":
		return `## Note 工作流

doc_search/note→研究→输出完整 markdown（从 # 标题开始，无前言）。`
	default:
		return ""
	}
}

// explorationBudgetPrompt caps blind exploration within a turn.
func explorationBudgetPrompt() string {
	return `## 探索预算

- 禁止 glob **/*.go 或全仓库 read 摸底
- 定位阶段优先定向工具；同一轮新 read 源文件 ≤5 个
- doc_search 命中后先 read 笔记路径，再决定是否读源文档全文`
}

// memoryMDPrompt returns MEMORY.md instructions.
func memoryMDPrompt(canWriteFiles bool, hasContent bool) string {
	if hasContent {
		if canWriteFiles {
			return `## MEMORY.md

上方 <memory-md> 已注入项目长期记忆。决策时先参考；用 edit 定向更新，保持简洁。`
		}
		return `## MEMORY.md

上方 <memory-md> 已注入。只读参考，勿修改。`
	}
	if canWriteFiles {
		return `## MEMORY.md

项目根目录 MEMORY.md 记录跨会话事实。可 edit 定向更新；保持简洁。`
	}
	return `## MEMORY.md

项目根目录 MEMORY.md 只读参考。`
}

// ResponseLanguagePrompt instructs agents to use Simplified Chinese.
func ResponseLanguagePrompt() string {
	return `## 语言（强制）

全部自然语言输出、思考/推理、git 提交信息使用简体中文。思考保持简洁高层次，不在思考中写详细代码。代码标识符、路径、shell 命令可保持英文。`
}

// markdownCapabilitiesPrompt is injected only for NoteAgent via buildSystemPrompt.
func markdownCapabilitiesPrompt() string {
	return `## Markdown 输出

可渲染：mermaid（流程/架构/时序）、LaTeX（$...$/$$...$$）、plotly/rough（JSON）、html（沙箱 iframe）。按需使用，适配下方视口。`
}

// viewportPrompt returns viewport dimensions for responsive visual output.
func viewportPrompt(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	return fmt.Sprintf(`

## 渲染视口

约 %d×%d px。HTML/图表内容请用响应式布局适配。`, width, height)
}

func parallelToolCallsPrompt() string {
	return `独立工具调用请并行执行。`
}

func projectNotesPrompt(canWriteFiles bool) string {
	prompt := `## 项目笔记

doc_search 输出含笔记路径时优先 read 笔记。`
	if canWriteFiles {
		prompt += ` .minicode/notes/ 只读（NoteAgent 管理）。`
	}
	return prompt
}

func noPackageManagerDirsPrompt() string {
	return `- 勿探索 node_modules/vendor/.venv/__pycache__/dist，除非明确要求。`
}

// planStructureHint is a one-line plan template for Plan agent.
const planStructureHint = `submit_plan 结构：目标、上下文、方法、受影响文件、关键决策、约束。`
