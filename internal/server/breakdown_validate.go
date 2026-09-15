package server

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/agent"
)

// validateTaskDefs checks breakdown output before persisting tasks.
// It also auto-wires dependencies when parallel tasks touch the same file,
// so the breakdown agent does not need to get file-scoped dependencies perfect.
func validateTaskDefs(taskDefs []agent.TaskDefinition) error {
	if len(taskDefs) == 0 {
		return fmt.Errorf("任务分解未包含任何任务")
	}
	for i, td := range taskDefs {
		if strings.TrimSpace(td.Title) == "" {
			return fmt.Errorf("任务 %d 缺少标题", i)
		}
		if strings.TrimSpace(td.Description) == "" {
			return fmt.Errorf("任务 %q 缺少描述", td.Title)
		}
		if len(td.Dependencies) > 5 {
			return fmt.Errorf("任务 %q 依赖了 %d 个前置任务（最多允许 5 个）", td.Title, len(td.Dependencies))
		}
		for _, depIdx := range td.Dependencies {
			if depIdx < 0 || depIdx >= len(taskDefs) {
				return fmt.Errorf("任务 %q 的依赖索引 %d 超出范围（共 %d 个任务）", td.Title, depIdx, len(taskDefs))
			}
			if depIdx == i {
				return fmt.Errorf("任务 %q 不能依赖自身", td.Title)
			}
		}
	}
	if breakdownHasCycle(taskDefs) {
		return fmt.Errorf("任务依赖图中存在环，无法执行")
	}
	// Auto-wire: add implicit dependencies for parallel tasks sharing files,
	// then re-check for cycles that the new edges might introduce.
	wireParallelFileDeps(taskDefs)
	if breakdownHasCycle(taskDefs) {
		return fmt.Errorf("自动解决文件冲突后产生循环依赖，请手动调整任务顺序")
	}
	return nil
}

// wireParallelFileDeps adds implicit dependencies when parallel tasks reference
// the same file, so they execute sequentially instead of conflicting.
// For each unordered pair (i, j) that shares files, if j depends on i already
// (directly or transitively) we skip; otherwise we append i to j's Dependencies.
func wireParallelFileDeps(taskDefs []agent.TaskDefinition) {
	pathsByTask := make([]map[string]struct{}, len(taskDefs))
	for i, td := range taskDefs {
		pathsByTask[i] = extractTaskFilePaths(td.Description)
	}

	for i := 0; i < len(taskDefs); i++ {
		for j := i + 1; j < len(taskDefs); j++ {
			if tasksAreOrdered(taskDefs, i, j) {
				continue
			}
			overlap := intersectPathSets(pathsByTask[i], pathsByTask[j])
			if len(overlap) == 0 {
				continue
			}
			// j should depend on i (the earlier-indexed task runs first).
			// Avoid duplicates.
			alreadyDep := false
			for _, dep := range taskDefs[j].Dependencies {
				if dep == i {
					alreadyDep = true
					break
				}
			}
			if !alreadyDep {
				taskDefs[j].Dependencies = append(taskDefs[j].Dependencies, i)
			}
		}
	}
}

// tasksAreOrdered returns true when j depends on i (directly), so they are not parallel.
func tasksAreOrdered(taskDefs []agent.TaskDefinition, i, j int) bool {
	for _, dep := range taskDefs[j].Dependencies {
		if dep == i {
			return true
		}
	}
	for _, dep := range taskDefs[i].Dependencies {
		if dep == j {
			return true
		}
	}
	return false
}

func extractTaskFilePaths(description string) map[string]struct{} {
	paths := make(map[string]struct{})
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(description, -1) {
		if len(m) < 2 {
			continue
		}
		p := strings.TrimSpace(m[1])
		if p == "" || strings.Contains(p, " ") {
			continue
		}
		paths[normalizeTaskPath(p)] = struct{}{}
	}
	plainPatterns := []*regexp.Regexp{
		regexp.MustCompile(`\b(?:internal|pkg|src|cmd|web)/[A-Za-z0-9_./-]+\.[A-Za-z0-9]+`),
		regexp.MustCompile(`\b[A-Za-z0-9_./-]+\.(?:go|ts|tsx|js|jsx|py|rs|java|sql|md)\b`),
	}
	for _, re := range plainPatterns {
		for _, m := range re.FindAllString(description, -1) {
			paths[normalizeTaskPath(m)] = struct{}{}
		}
	}
	return paths
}

func normalizeTaskPath(p string) string {
	p = strings.Trim(p, "./")
	p = strings.ReplaceAll(p, "\\", "/")
	return p
}

func intersectPathSets(a, b map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{})
	for p := range a {
		if _, ok := b[p]; ok {
			out[p] = struct{}{}
		}
	}
	return out
}

// buildTaskPrompt formats the initial user message for a build-agent task session.
func buildTaskPrompt(title, branch, description string) string {
	return fmt.Sprintf(
		"**任务**：%s\n\n"+
			"**分支**：`%s`\n\n"+
			"---\n\n%s\n\n---\n\n"+
			"你已经在任务工作树的分支 `%s` 上检出。"+
			"实现任务，然后在完成前提交所有更改：\n"+
			"```\n"+
			"git add -A && git commit -m 'feat: 用简体中文简要描述本次改动'\n"+
			"```\n\n"+
			"提交信息必须使用简体中文。\n\n"+
			"仅关注此任务所需的内容。\n\n"+
			"### 进度记录\n\n"+
			"如果任务较复杂，你在执行中做了子任务拆分或进度追踪，请用 notebook 工具记录：\n"+
			"- action: create, category: flow, topic: \"任务进度\", content: 当前进度摘要（含已完成和待做事项）\n"+
			"- 每次有新进展时更新同一条笔记（先用 notebook search \"任务进度\" 找到 id，再 action: update）\n"+
			"- 任务完成时，用 action: delete 删除该笔记（不要保留临时进度记录）",
			title, branch, description, branch)
}