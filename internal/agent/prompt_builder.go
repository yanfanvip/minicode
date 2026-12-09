package agent

import (
	"fmt"
	"strings"
)

// isUnifiedExplorationRole reports agents that share the Chat/Build/Plan exploration workflow.
func isUnifiedExplorationRole(role string) bool {
	return role == "chat" || role == "build" || role == "plan"
}

// projectIndexRefWhenAgentMD is a short pointer to AGENT.md, replacing the full
// embedded workflow block when AGENT.md is loaded. Avoids duplicating the
// exploration workflow, budget, and notes sections already in AGENT.md.
const projectIndexRefWhenAgentMD = `## 探索工作流

Chat / Build / Plan 统一流程见 AGENT.md。禁止 glob **/*.go 摸底。
允许 read 源码验证实现；文档与代码冲突时以 callgraph + read 源码为准。

`

// projectIndexPrompt returns exploration instructions scoped to the agent role.
func projectIndexPrompt(role string) string {
	if isUnifiedExplorationRole(role) {
		return projectIndexRefWhenAgentMD
	}
	recallLine := ""
	grepNum := "7"
	codebaseLine := "4. project_context(action=doc_tree) — 仅已索引文档目录树(不含 .go 源码); 用 subdir 缩小范围\n5. read — 读取具体文件(大文件用 offset/limit)\n"
	if role == "breakdown" {
		codebaseLine = "4. read — 读取具体文件(大文件用 offset/limit)\n"
		grepNum = "5"
	} else if role != "note" && role != "search" && role != "callgraph" && role != "index" {
		recallLine = "6. memory_recall — 历史决策与会话记忆\n"
		grepNum = "7"
	}
	tail := `
初始探索可并行: callgraph search + doc_retrieve。
需要外部信息时使用 browser_search。`
	if role == "breakdown" {
		tail = `
初始探索可并行: callgraph search + doc_retrieve。`
	}
	return `## 定位代码的工具优先顺序

0. 阅读 L0「项目定向」块（零工具）— 索引/调用图/笔记/记忆状态
1. project_context — 定向信息不足时一次获取完整快照
2. doc_retrieve — 语义检索文档+笔记并内联摘录（含路径和标签，优先用于架构/流程问题）
3. callgraph search — 定位函数/类/类型符号(名称、路径、行号、签名、doc)
` + codebaseLine + recallLine + grepNum + `. grep/glob — 仅字符串字面量、注释或索引未就绪时回退` + tail
}

// stripRedundantExplorationPrompts removes blocks already covered by AGENT.md (L0 dedup).
// projectNotesPrompt is now injected only when AGENT.md is absent (see buildSystemPrompt),
// so the strip logic below is a defensive fallback for any stale concatenation.
func stripRedundantExplorationPrompts(system string, role string, hasAgentMD bool) string {
	if !hasAgentMD || !isUnifiedExplorationRole(role) {
		return system
	}
	// Strip projectNotesPrompt that may have been appended by Agent.System definition
	// before the buildSystemPrompt dedup could skip it.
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

统一探索(含 read 源码验证)→submit_plan(目标/上下文/方法/文件/决策/约束)。聊天只写摘要。禁止在对话中实现代码；实现仅在锁定后由 Build 任务完成。`
	case "breakdown":
		return `## Breakdown 工作流

读计划→callgraph 验证→3-10 个可独立实现的任务→submit_task_breakdown。线性依赖链。只拆分不实现。`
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
	return `独立、互不依赖的工具调用请并行执行。先依据已有上下文作答；仅在缺少完成当前目标所必需的信息时调用工具。每次调用都要有明确目的，禁止为"确认一下"重复查询；信息已足够时立即停止探索并回复。

**关键：不要重复调用已成功返回结果的工具。** 如果某个工具调用（相同工具名+相同参数）已在本轮对话中执行并返回了结果，直接使用已有结果，不要再次调用。重复调用不会产生新信息，只会浪费上下文窗口并导致有用的历史结果被压缩丢失。`
}

func projectNotesPrompt(canWriteFiles bool) string {
	prompt := `## 项目笔记

doc_retrieve 内联索引笔记摘录；任务中发现架构/流程/隐性约定且代码难验证时，用 notebook 沉淀精简笔记（≤600字，优先 bullet）。信息/调查类任务的可复用结论同样须沉淀：沉淀前先查已有笔记，可覆盖/修改已过期或已存在内容，找不到才新建。`
	if canWriteFiles {
		prompt += ` 极短跨会话事实写 .minicode/MEMORY.md。`
	}
	return prompt
}

func noPackageManagerDirsPrompt() string {
	return `- 勿探索 node_modules/vendor/.venv/__pycache__/dist，除非明确要求。`
}

// sessionSummaryPrompt returns the instruction for agents to track multi-step
// work as a TODO checklist and to write a session summary. The checklist is
// structured (session_item) and re-injected into every step's L1 context, so a
// long task keeps its plan visible; the summary/progress is stored on the
// session row so the next conversation (or the next turn after a failure)
// knows where the task stopped.
func sessionSummaryPrompt() string {
	return `## 任务进度与 TODO 清单

**多步/复杂任务先建 TODO 清单**：任务预计需要 3 步以上工具调用、要跨多个文件、或可能中途被打断时，先用 task_summary(record) 把步骤逐条记成 todo（一条一个可验证的步骤），再用 task_summary(progress) 写下任务标题与当前阶段。清单会自动出现在**每一步**的上下文里，也是失败、中断或换会话后唯一能说清「卡在哪里」的依据；每完成一项立即 task_summary(done) 勾销：
` + "```" + `json
{"action":"record", "kind":"todo", "content":"<一个可验证步骤，自包含>"}
{"action":"progress", "topic":"<任务标题>", "content":"<已完成 / 进行中 / 下一步与卡点>"}
{"action":"done", "id":"<record 返回的 id>"}
` + "```" + `
- 单步任务、简单问答、纯探索、信息/调查类任务不要建清单；有清单后按清单顺序执行，不跳步
- 同一事项重复 record 不会产生重复条目（返回已有 id）
- progress 只在阶段切换、遇到阻塞或方向变化时更新（内容 ≤500 字），不必每轮都写

**会话结束且产生可复用任务结果时**，调用 task_summary 写入最终总结。简单问答、无实质结果时不需要：
` + "```" + `json
{"action":"create", "content":"<总结内容>"}
` + "```" + `
- content ≤500 字：做了什么、改了哪些文件/模块、关键决策、最终结果
- 不复述对话，只提炼关键信息
- 写总结前先用 {"action":"list"} 自查清单：已完成的、已过时或与当前代码已无关的事项（含调查记录）
  立即 done 勾销，只留真正遗留的 todo/issue —— 不随任务结束清理的旧信息会污染后续任务的上下文

**记录遗留事项先判断是否重要**——非重要信息不进清单，尤其不要记调查类型的信息：排查过程、临时分析、
用完即弃的中间结论，以及与当前代码已无关的过时信息（问题已修复/已被覆盖）。信息/调查类任务的结论一律
沉淀到笔记（见 AGENT.md「知识沉淀」：沉淀前先查已有笔记，可覆盖/修改已过期或已存在内容，找不到才新建），
不 record 进清单。只 record：
可执行的未完成任务（todo）、确认的 bug/风险（issue）、后续任务确实需要的关键事实（info）。
record 前先用 {"action":"list"} 查重（含本目录其他会话）：同一问题已有条目时不要重复 record，
沿用已有 id 即可；完成后用 done 勾销。open 事项与 progress 会合并注入后续轮次/新会话的「任务与待办」块：
` + "```" + `json
{"action":"list"}
{"action":"record", "kind":"issue|todo|info", "content":"<自包含描述>"}
{"action":"done", "id":"<record 返回的 id>"}
` + "```" + `
- kind：issue=确认的问题/风险，todo=未完成任务，info=跨会话关键信息（不是调查记录）
- 同一条内容不要既写 progress 又 record：progress 记当前阶段与下一步，record 记需要跨会话保留的独立事项`
}

// planStructureHint is a one-line plan template for Plan agent.
const planStructureHint = `submit_plan 结构：目标、上下文、方法、受影响文件、关键决策、约束。`
