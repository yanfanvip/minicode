package agent

import (
	"strings"
	"testing"
)

func TestCallGraphPrompt_BuildRole(t *testing.T) {
	prompt := callGraphPrompt("build")

	if !strings.Contains(prompt, "调用图") {
		t.Error("expected build role header")
	}
	if !strings.Contains(prompt, "auto-sync") && !strings.Contains(prompt, "sync_file") {
		t.Error("expected build role to mention call graph sync")
	}
	if strings.Contains(prompt, "Post-mutation call graph sync") {
		t.Error("did not expect legacy long prompt section")
	}
}

func TestCallGraphPrompt_PlanRole(t *testing.T) {
	prompt := callGraphPrompt("plan")

	if !strings.Contains(prompt, "调用图") {
		t.Error("expected read-only header")
	}
	if !strings.Contains(prompt, "search") {
		t.Error("expected search guidance")
	}
	if strings.Contains(prompt, "delete_nodes_by_file") {
		t.Error("read-only prompt should not emphasize delete_nodes_by_file")
	}
}

func TestMemoryMDPrompt_CanWrite(t *testing.T) {
	prompt := memoryMDPrompt(true)

	if !strings.Contains(prompt, "如何维护 MEMORY.md") {
		t.Error("expected 'How to maintain' heading when canWriteFiles=true")
	}
	if !strings.Contains(prompt, "**edit**") {
		t.Error("expected edit tool mention when canWriteFiles=true")
	}
	if !strings.Contains(prompt, "**write**") {
		t.Error("expected write tool mention when canWriteFiles=true")
	}
	if strings.Contains(prompt, "你是一个只读代理") {
		t.Error("did not expect read-only wording when canWriteFiles=true")
	}
}

func TestMemoryMDPrompt_ReadOnly(t *testing.T) {
	prompt := memoryMDPrompt(false)

	if !strings.Contains(prompt, "如何使用 MEMORY.md") {
		t.Error("expected 'How to use' heading when canWriteFiles=false")
	}
	if strings.Contains(prompt, "**edit**") {
		t.Error("did not expect edit tool mention when canWriteFiles=false")
	}
	if strings.Contains(prompt, "使用 write 工具") {
		t.Error("did not expect write tool mention when canWriteFiles=false")
	}
	if !strings.Contains(prompt, "你是一个只读代理") {
		t.Error("expected read-only wording when canWriteFiles=false")
	}
}

func TestMemoryMDPrompt_CommonSections(t *testing.T) {
	// Both variants should include these common sections
	for _, canWrite := range []bool{true, false} {
		prompt := memoryMDPrompt(canWrite)
		for _, sub := range []string{
			"### MEMORY.md 应包含的内容",
			"### MEMORY.md 不应包含的内容",
		} {
			if !strings.Contains(prompt, sub) {
				t.Errorf("expected section %q in prompt (canWrite=%v)", sub, canWrite)
			}
		}
		// The intro paragraph should explain the relationship to AGENT.md and agentic memory
		if !strings.Contains(prompt, "AGENT.md") {
			t.Errorf("expected AGENT.md comparison in intro (canWrite=%v)", canWrite)
		}
	}
}

func TestMarkdownCapabilitiesPrompt(t *testing.T) {
	prompt := markdownCapabilitiesPrompt()
	if !strings.Contains(prompt, "Mermaid") {
		t.Error("expected Mermaid mention in markdown capabilities prompt")
	}
	if !strings.Contains(prompt, "LaTeX") {
		t.Error("expected LaTeX math mention in markdown capabilities prompt")
	}
	if strings.Contains(prompt, "LaTeX documents") {
		t.Error("did not expect LaTeX documents mention in markdown capabilities prompt")
	}
	if strings.Contains(prompt, "latex_to_pdf") {
		t.Error("did not expect latex_to_pdf tool mention in markdown capabilities prompt")
	}
	if !strings.Contains(prompt, "HTML/CSS/JS") {
		t.Error("expected HTML/CSS/JS mention in markdown capabilities prompt")
	}
	if !strings.Contains(prompt, "沙箱") {
		t.Error("expected sandboxed iframe mention in markdown capabilities prompt")
	}
}

func TestViewportPrompt(t *testing.T) {
	// With valid dimensions
	prompt := viewportPrompt(1920, 1080)
	if !strings.Contains(prompt, "1920") {
		t.Error("expected width 1920 in viewport prompt")
	}
	if !strings.Contains(prompt, "1080") {
		t.Error("expected height 1080 in viewport prompt")
	}
	if !strings.Contains(prompt, "渲染视口") {
		t.Error("expected '渲染视口' heading")
	}
	if !strings.Contains(prompt, "响应式") {
		t.Error("expected responsive design guidance in viewport prompt")
	}

	// With zero dimensions (should return empty)
	prompt = viewportPrompt(0, 0)
	if prompt != "" {
		t.Error("expected empty prompt when dimensions are zero")
	}

	// With negative dimensions (should return empty)
	prompt = viewportPrompt(-1, 100)
	if prompt != "" {
		t.Error("expected empty prompt when dimensions are negative")
	}
}

func TestParallelToolCallsPrompt(t *testing.T) {
	prompt := parallelToolCallsPrompt()
	if !strings.Contains(prompt, "并行工具调用") {
		t.Error("expected '并行工具调用' heading")
	}
	if !strings.Contains(prompt, "独立") {
		t.Error("expected '独立' mention in parallel tool calls prompt")
	}
}

func TestNoPackageManagerDirsPrompt(t *testing.T) {
	prompt := noPackageManagerDirsPrompt()
	if !strings.Contains(prompt, "node_modules") {
		t.Error("expected 'node_modules' mention in no-package-manager-dirs prompt")
	}
	if !strings.Contains(prompt, "第三方代码") {
		t.Error("expected '第三方代码' mention")
	}
}

func TestProjectNotesPrompt_CanWrite(t *testing.T) {
	prompt := projectNotesPrompt(true)

	if !strings.Contains(prompt, "## 项目笔记") {
		t.Error("expected '项目笔记' heading when canWriteFiles=true")
	}
	if !strings.Contains(prompt, ".minicode/notes/*.md") {
		t.Error("expected '.minicode/notes/*.md' mention when canWriteFiles=true")
	}
	if !strings.Contains(prompt, "NoteAgent 独占管理") {
		t.Error("expected NoteAgent restriction when canWriteFiles=true")
	}
	if !strings.Contains(prompt, "不要在 .minicode/notes/ 中创建、修改或删除任何文件") {
		t.Error("expected explicit read-only restriction for notes dir when canWriteFiles=true")
	}
	if !strings.Contains(prompt, "只能从该目录读取笔记") {
		t.Error("expected read-only permission wording when canWriteFiles=true")
	}
}

func TestProjectNotesPrompt_ReadOnly(t *testing.T) {
	prompt := projectNotesPrompt(false)

	if !strings.Contains(prompt, "## 项目笔记") {
		t.Error("expected '项目笔记' heading when canWriteFiles=false")
	}
	if !strings.Contains(prompt, ".minicode/notes/*.md") {
		t.Error("expected '.minicode/notes/*.md' mention when canWriteFiles=false")
	}
	// Read-only agents should NOT see the NoteAgent restriction since they can't write anyway
	if strings.Contains(prompt, "NoteAgent 独占管理") {
		t.Error("did not expect NoteAgent restriction when canWriteFiles=false")
	}
	if strings.Contains(prompt, "不要在 .minicode/notes/ 中创建、修改或删除") {
		t.Error("did not expect write restriction wording when canWriteFiles=false (they can't write at all)")
	}
}

func TestProjectNotesPrompt_CommonSections(t *testing.T) {
	// Both variants should include common guidance
	for _, canWrite := range []bool{true, false} {
		prompt := projectNotesPrompt(canWrite)
		if !strings.Contains(prompt, ".minicode/notes/") {
			t.Errorf("expected .minicode/notes/ mention (canWrite=%v)", canWrite)
		}
	}
}
