package agent

import (
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/skills"
)

func TestBuildSystemPrompt_SkillsList(t *testing.T) {
	agent := Agent{ID: "build", Name: "Build", System: "sys body", Tools: []string{"write"}}

	// 无技能时不出 Skills 块。
	plain := buildSystemPrompt(agent, "/w", "/w", true, "", true, nil, nil, 0, 0)
	if strings.Contains(plain, "## Skills") {
		t.Fatal("no skills → no Skills block")
	}

	longDesc := "管理 fnOS 设备的文件、照片、应用、Docker、下载、日志、监控、网络、存储、用户和百度网盘，覆盖登录授权、OAuth 流程与所有 CLI 子命令的完整使用说明"
	list := []skills.Skill{{
		Name:        "fnos-cli",
		Description: longDesc,
		Path:        "/var/apps/minicode/shares/minicode/skills/fnos-cli",
		Entry:       "SKILL.md",
	}}
	prompt := buildSystemPrompt(agent, "/w", "/w", true, "", true, nil, list, 0, 0)
	if !strings.Contains(prompt, "## Skills") {
		t.Fatal("Skills block missing")
	}
	if !strings.Contains(prompt, "/var/apps/minicode/shares/minicode/skills/fnos-cli/SKILL.md") {
		t.Fatal("skill entry path missing")
	}
	if !strings.Contains(prompt, "仅在任务与某条 skill 相关时才使用") {
		t.Fatal("usage hint missing")
	}
	// 未展开技能正文（只给路径，不内联 SKILL.md 内容）。
	if strings.Contains(prompt, "standalone:start") {
		t.Fatal("skill body must not be inlined")
	}
}

func TestFormatSkillLine_Budget(t *testing.T) {
	cases := []skills.Skill{
		{Name: "fnos-cli", Description: "管理 fnOS 设备的文件、照片、应用、Docker、下载、日志、监控、网络、存储、用户和百度网盘以及所有 CLI 子命令的完整使用说明与授权流程", Path: "/var/apps/minicode/shares/minicode/skills/fnos-cli", Entry: "SKILL.md"},
		{Name: "a", Description: strings.Repeat("very-long-description-", 30), Path: "/very/long/path/that/keeps/going/deeper/and/deeper/skills/some-extremely-long-skill-name", Entry: "SKILL.md"},
	}
	for _, sk := range cases {
		line := formatSkillLine(sk)
		if got := estimateTextTokens(line); got > skillLineBudget {
			t.Fatalf("line %q = %d tokens > budget %d", line, got, skillLineBudget)
		}
		if !strings.HasPrefix(line, "- "+sk.Name+": ") || !strings.HasSuffix(line, "/SKILL.md") {
			t.Fatalf("malformed line: %q", line)
		}
	}
}

func TestSkillsPromptBody_AllLinesWithinBudget(t *testing.T) {
	list := []skills.Skill{
		{Name: "fnos", Description: "fnOS 管理", Path: "/data/skills/fnos", Entry: "SKILL.md"},
		{Name: "backup", Description: strings.Repeat("备份技能描述很长", 40), Path: "/data/skills/backup", Entry: "SKILL.md"},
	}
	body := skillsPromptBody(list)
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if strings.HasPrefix(line, "- ") {
			if got := estimateTextTokens(line); got > skillLineBudget {
				t.Fatalf("line = %d tokens > %d: %q", got, skillLineBudget, line)
			}
		}
	}
}
