package agent

import (
	"fmt"
	"strings"
)

// isUnifiedExplorationRole reports agents that share the Chat/Build/Plan exploration workflow.
func isUnifiedExplorationRole(role string) bool {
	return role == "chat" || role == "build" || role == "plan"
}

// unifiedExplorationWorkflowPrompt is the shared exploration workflow for chat, build, and plan.
func unifiedExplorationWorkflowPrompt() string {
	return `## 探索工作流（Chat / Build / Plan 统一）

信息源分工：
- 文档/笔记 — 架构背景与设计意图（doc_retrieve 内联摘录；不优先 read documents/ 全文）
- callgraph — 符号是否存在、路径、行号、签名、调用关系（来自当前源码）
- read 源码 — 实现细节与行为验证；文档或笔记与 callgraph 冲突时以源码为准

步骤（按序；标注可并行处可并行）：
0. L0「项目定向」— 零工具
1. project_overview — L0 不足时一次快照
2. callgraph search + doc_retrieve — 可并行（doc_retrieve 已含摘录与符号校验）
3. read 源码 — 验证实现、核对文档；大文件用 offset/limit（允许且鼓励）
4. codebase_map — 已索引文档目录树（不含 .go）；用 subdir 缩小范围
5. memory_recall — 需精确历史决策时
6. grep/glob — 索引未就绪或需精确字符串匹配时回退
7. web_search — 需外部信息时

文档与代码不一致：doc_retrieve 输出含 callgraph 校验；⚠ 或实现问题用 read 源码确认，以源码为准。
任务中发现架构/流程/隐性约定且代码难验证时，用 save_insight 沉淀精简笔记（≤600字）。
初始探索可并行: callgraph search + doc_retrieve。`
}

// projectIndexPrompt returns exploration instructions scoped to the agent role.
func projectIndexPrompt(role string) string {
	if isUnifiedExplorationRole(role) {
		return unifiedExplorationWorkflowPrompt()
	}
	recallLine := ""
	grepNum := "7"
	codebaseLine := "4. codebase_map — 仅已索引文档目录树(不含 .go 源码); 用 subdir 缩小范围\n5. read — 读取具体文件(大文件用 offset/limit)\n"
	if role == "breakdown" {
		codebaseLine = "4. read — 读取具体文件(大文件用 offset/limit)\n"
		grepNum = "5"
	} else if role != "note" && role != "search" && role != "callgraph" && role != "index" {
		recallLine = "6. memory_recall — 历史决策与会话记忆\n"
		grepNum = "7"
	}
	tail := `
初始探索可并行: callgraph search + doc_retrieve。
需要外部信息时使用 web_search。`
	if role == "breakdown" {
		tail = `
初始探索可并行: callgraph search + doc_retrieve。`
	}
	return `## 定位代码的工具优先顺序

0. 阅读 L0「项目定向」块（零工具）— 索引/调用图/笔记/记忆状态
1. project_overview — 定向信息不足时一次获取完整快照
2. callgraph search — 定位函数/类/类型符号(名称、路径、行号、签名)
3. doc_retrieve — 语义检索文档并内联摘录（含 callgraph 校验）
` + codebaseLine + recallLine + grepNum + `. grep/glob — 仅字符串字面量、注释或索引未就绪时回退` + tail
}

// stripRedundantExplorationPrompts removes blocks already covered by AGENT.md (L0 dedup).
func stripRedundantExplorationPrompts(system string, role string, hasAgentMD bool) string {
	if !hasAgentMD || !isUnifiedExplorationRole(role) {
		return system
	}
	for _, block := range []string{projectNotesPrompt(false), projectNotesPrompt(true)} {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(system), block) {
			system = strings.TrimSuffix(strings.TrimSpace(system), block)
			system = strings.TrimSpace(system)
		}
		if strings.Contains(system, "\n\n"+block) {
			system = strings.Replace(system, "\n\n"+block, "", 1)
		}
	}
	return strings.TrimSpace(system)
}

const projectIndexRefWhenAgentMD = `## 探索工作流

Chat / Build / Plan 统一流程见 AGENT.md。禁止 glob **/*.go 摸底。
允许 read 源码验证实现；文档与代码冲突时以 callgraph + read 源码为准。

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
	case "chat":
		return `## Chat 工作流

统一探索见上文。只读；需改代码建议切换 Plan/Build。`
	case "build":
		return `## Build 工作流

读任务→统一探索(含 read 源码验证)→最小改动→验证(build/test)→git commit。不提交密钥；不破坏测试。`
	case "plan":
		return `## Plan 工作流

统一探索(含 read 源码验证)→submit_plan(目标/上下文/方法/文件/决策/约束)。聊天只写摘要。`
	case "breakdown":
		return `## Breakdown 工作流

读计划→callgraph 验证→3-10 个可独立实现的任务→submit_task_breakdown。线性依赖链。`
	case "note":
		return `## Note 工作流

doc_retrieve/note→研究→输出完整 markdown（从 # 标题开始，无前言）。`
	default:
		return ""
	}
}

// explorationBudgetPrompt caps blind exploration within a turn (chat/build/plan unified).
func explorationBudgetPrompt() string {
	return `## 探索预算（Chat / Build / Plan 统一）

- 禁止 glob **/*.go 或全仓库 read 摸底
- 定位阶段优先 doc_retrieve / callgraph；同一轮新 read 源文件 ≤5 个
- doc_retrieve 已内联摘录；⚠ 符号或实现细节用 read 源码验证
- 文档/笔记与 callgraph 或源码不一致时，以 callgraph + read 源码为准`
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

.minicode/MEMORY.md 记录跨会话事实。可 edit 定向更新；保持简洁。`
	}
	return `## MEMORY.md

.minicode/MEMORY.md 只读参考。`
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

doc_retrieve 内联索引笔记摘录；任务中发现架构/流程/隐性约定且代码难验证时，用 save_insight 沉淀精简笔记（≤600字，优先 bullet）。`
	if canWriteFiles {
		prompt += ` 极短跨会话事实写 .minicode/MEMORY.md；勿用 write 直接改 .minicode/notes/。`
	} else {
		prompt += ` .minicode/notes/ 文件只读（save_insight 与 NoteAgent 管理）。`
	}
	return prompt
}

func noPackageManagerDirsPrompt() string {
	return `- 勿探索 node_modules/vendor/.venv/__pycache__/dist，除非明确要求。`
}

// planStructureHint is a one-line plan template for Plan agent.
const planStructureHint = `submit_plan 结构：目标、上下文、方法、受影响文件、关键决策、约束。`
