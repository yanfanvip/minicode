package agent

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// projectIndexPrompt returns the mandatory project index instructions section,
// scoped to the given agent role. The workflow tail is tailored to whether the
// agent can make changes (build) or is read-only (plan, note). Agents that have
// the codebase_map tool must use it before any file exploration.
func projectIndexPrompt(role string) string {
	// The final workflow step differs by role: write-capable agents make changes,
	// read-only agents produce their plan/note instead.
	finalStep := "Then make changes"
	switch role {
	case "plan":
		finalStep = "Then produce your plan"
	case "chat":
		finalStep = "Then answer the user's question clearly"
	case "note":
		finalStep = "Then produce your note"
	}

	return `## Project index (codebase_map)

Before reading files or listing directories, call **codebase_map** with an appropriate **subdir** (default depth 3). Use labels to pick files, then **read** with offset/limit. Fall back to glob/grep only for unindexed paths or string literals.

Workflow: codebase_map(subdir=...) -> read specific files -> ` + finalStep
}

// callGraphPrompt returns compact call graph instructions scoped to the agent role.
func callGraphPrompt(role string) string {
	if role == "build" {
		return callGraphPromptBuild()
	}
	return callGraphPromptReadOnly()
}

func callGraphPromptBuild() string {
	return `## Call graph (coding tasks)

Use callgraph for impact analysis. Full builds use tree-sitter via the UI/API; edit/write/bash auto-sync source files.

- Before changing shared symbols: "stats" -> "search" / "callers" / "callees"
- Prefer "search" over grep for symbol names
- edit/write/bash already re-parse mutated source files; use "sync_file" only for changes made outside those tools`
}

func callGraphPromptReadOnly() string {
	return `## Call graph (read-only)

Use callgraph to explore structure. Start with "stats", then "search", "callers", or "callees".

- Prefer "search" over grep for code symbols; use grep for literals, comments, and config
- Avoid upsert/write actions unless the graph is empty and you need minimal seed data for queries`
}

// memoryMDPrompt returns the MEMORY.md instructions section, adapted for the
// agent's capabilities. Agents without write/edit tools get read-only instructions;
// agents with those tools get instructions to create and maintain MEMORY.md.
func memoryMDPrompt(canWriteFiles bool) string {
	base := `## MEMORY.md — Project Long-Term Memory

`
	if canWriteFiles {
		base += `The content above in the <memory-md> tag is loaded from your project's MEMORY.md file(s). This is the project's persistent, cross-session knowledge base — unlike AGENT.md (behavioral rules) or agentic memory (per-session summaries), it captures factual knowledge that persists across all sessions. Think of it as a lab notebook for hard-won project knowledge.

`
	} else {
		base += `The content above in the <memory-md> tag is loaded from the project's MEMORY.md file(s). This is the project's persistent, cross-session knowledge base — unlike AGENT.md (behavioral rules) or agentic memory (per-session summaries), it captures factual knowledge that persists across all sessions. Treat it as reference material — you can read it but cannot modify it.

`
	}

	base += `### What belongs in MEMORY.md
Decisions & rationale, patterns & conventions, architecture notes, gotchas & pitfalls, config values, build commands, workflow notes. Commit message format: use Simplified Chinese.

### What does NOT belong
- Temporary/per-session state — use agentic memory recall instead
- Behavioral instructions — those go in AGENT.md
- Verbose logs or full file contents — reference them, don't copy
- Information obvious from reading the code itself

`
	if canWriteFiles {
		base += `### How to maintain MEMORY.md
- Read current contents before making changes; use **edit** for targeted updates, **write** only for new files or full rewrites
- Update proactively when you learn something important — do not wait to be asked
- Keep it concise — future sessions must read and understand it quickly
- Remove or update stale entries`
	} else {
		base += `### How to use MEMORY.md
- Read it at the start of every session to load project context
- Reference it when making decisions — it contains hard-won knowledge from past sessions
- Note any facts that should be recorded — a future session with write access can add them
- Do not attempt to modify MEMORY.md — you are a read-only agent`
	}

	return base
}

// ResponseLanguagePrompt instructs agents to use Simplified Chinese for user-facing text,
// internal reasoning, and git commit messages.
func ResponseLanguagePrompt() string {
	return `## Response language

Always use Simplified Chinese (简体中文) for ALL natural-language output:
- User-facing text (replies, plans, summaries, questions, status updates)
- Internal reasoning and chain-of-thought (including thinking/reasoning blocks — never English or mixed language)
- Git commit messages — use Conventional Commits prefixes (feat/fix/chore/docs/refactor/test) with Chinese descriptions, e.g. ` + "`feat: 添加用户登录接口`" + `

Code identifiers, file paths, shell commands, error messages, and quoted source code may stay in their original form. When the user writes in another language, still reply in Simplified Chinese unless they explicitly ask for a different language.`
}

// markdownCapabilitiesPrompt returns the markdown output section that agents
// with rendering capabilities should include.
func markdownCapabilitiesPrompt() string {
	return `## Markdown output capabilities

The chat interface natively renders the following — use them when they add genuine clarity:

- **Mermaid diagrams** (triple-backtick mermaid) — flows, architectures, sequences, ER diagrams.
- **LaTeX math** — inline with $...$ and display block with $$...$$ for formulas and equations.
- **LaTeX documents** (triple-backtick latex) — complete documents with \documentclass/\end{document}, compiled and rendered inline as page images. Use for reports, papers, resumes. The ` + "`latex_to_pdf`" + ` tool is also available for programmatic PDF generation.
- **Plotly charts** (triple-backtick plotly) — JSON with "data" array and optional "layout" following Plotly.js spec.
- **Rough diagrams** (triple-backtick rough) — hand-drawn 2D diagrams. JSON with "elements" array; each element has a "type" (rectangle, circle, ellipse, line, arrow, path, linearPath, polygon, text) plus coordinates and RoughJS style options (stroke, fill, roughness, etc.).
- **HTML/CSS/JS** (triple-backtick html) — full interactive content in a sandboxed iframe. Complete HTML document or fragment with inline styles/scripts. Use for rich visualizations, dashboards, widgets. Design for the viewport dimensions below.`
}

// latexEnv holds information about the detected LaTeX installation.
type latexEnv struct {
	Available    bool
	VersionLine  string // e.g. "pdfTeX 3.141592653-2.6-1.40.29 (TeX Live 2026)"
	Distribution string // e.g. "TeX Live 2026", "MiKTeX 24.1"
	DocClasses   []string
	Packages     []string
}

// detectedLatexEnv caches the result of LaTeX environment detection.
var (
	detectedLatexEnv *latexEnv
	latexEnvOnce     sync.Once
)

// resetLatexEnvForTesting resets the cached LaTeX environment so tests can
// re-detect. Only for use in tests.
func resetLatexEnvForTesting() {
	latexEnvOnce = sync.Once{}
	detectedLatexEnv = nil
}

// setLatexEnvForTesting forces a specific LaTeX env cache for testing.
func setLatexEnvForTesting(env *latexEnv) {
	latexEnvOnce = sync.Once{}
	detectedLatexEnv = env
}

// getLatexEnv detects the installed LaTeX environment by running pdflatex
// --version and checking for common document classes and packages. The result
// is cached after the first call (safe for concurrent use).
func getLatexEnv() *latexEnv {
	latexEnvOnce.Do(func() {
		env := &latexEnv{}

		// Check pdflatex availability and version
		path, err := exec.LookPath("pdflatex")
		if err != nil || path == "" {
			detectedLatexEnv = env
			return
		}
		env.Available = true

		out, err := exec.Command("pdflatex", "--version").Output()
		if err == nil {
			lines := strings.Split(string(out), "\n")
			if len(lines) > 0 {
				env.VersionLine = strings.TrimSpace(lines[0])
			}
			// Extract distribution from the version line
			// e.g. "pdfTeX 3.141592653-2.6-1.40.29 (TeX Live 2026)"
			if idx := strings.Index(env.VersionLine, "("); idx != -1 {
				dist := strings.TrimSpace(strings.TrimSuffix(env.VersionLine[idx+1:], ")"))
				env.Distribution = dist
			}
		}

		// Check common document classes
		for _, cls := range []string{"article", "report", "book", "letter", "beamer", "extarticle", "extreport", "extbook", "memoir", "scrartcl", "scrreprt", "scrbook"} {
			if kpsewhich(cls + ".cls") {
				env.DocClasses = append(env.DocClasses, cls)
			}
		}

		// Check common packages
		for _, pkg := range []string{
			"amsmath", "amssymb", "graphicx", "hyperref", "geometry",
			"tikz", "pgfplots", "listings", "fancyhdr", "xcolor",
			"booktabs", "tabularx", "enumitem", "parskip", "fontenc",
			"inputenc", "babel", "natbib", "biblatex", "caption",
			"subcaption", "multicol", "float", "algorithm2e", "algorithmic",
			"siunitx", "cleveref", "csquotes", "microtype", "fontspec",
			"unicode-math",
		} {
			if kpsewhich(pkg + ".sty") {
				env.Packages = append(env.Packages, pkg)
			}
		}

		detectedLatexEnv = env
	})
	return detectedLatexEnv
}

// kpsewhich checks whether a TeX file is findable via kpsewhich.
func kpsewhich(file string) bool {
	out, err := exec.Command("kpsewhich", file).Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

// latexInfoPrompt returns a section describing the available LaTeX environment
// so agents can write compatible LaTeX documents. Returns empty string if
// pdflatex is not available.
func latexInfoPrompt() string {
	env := getLatexEnv()
	if !env.Available {
		return ""
	}

	var b strings.Builder
	b.WriteString("\n\n## LaTeX environment\n\n")
	b.WriteString("pdflatex is available. When writing LaTeX, target this version and avoid unlisted packages/commands:\n\n")

	if env.VersionLine != "" {
		b.WriteString(fmt.Sprintf("- **Version:** %s\n", env.VersionLine))
	}
	if env.Distribution != "" {
		b.WriteString(fmt.Sprintf("- **Distribution:** %s\n", env.Distribution))
	}

	if len(env.DocClasses) > 0 {
		b.WriteString(fmt.Sprintf("- **Available document classes:** %s\n", strings.Join(env.DocClasses, ", ")))
	}

	if len(env.Packages) > 0 {
		b.WriteString(fmt.Sprintf("- **Available packages:** %s\n", strings.Join(env.Packages, ", ")))
	}

	b.WriteString("\nPrefer standard document classes (article, report, book) for maximum compatibility.\n")

	return b.String()
}

// viewportPrompt returns a section telling the agent about the user's
// rendering viewport so it can make responsive design decisions.
func viewportPrompt(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	return fmt.Sprintf(`

## Rendering viewport

The user's chat viewport is approximately %d×%d pixels (width × height). Design your visual output — HTML content, Plotly charts, Mermaid diagrams, Rough diagrams, and any other rendered content — to fit within these dimensions. Use responsive CSS (flexbox, grid, percentage widths, max-width) when creating HTML content so it adapts gracefully to different screen sizes.`, width, height)
}

// parallelToolCallsPrompt returns the shared section about making parallel
// independent tool calls for efficiency.
func parallelToolCallsPrompt() string {
	return `## Parallel tool calls

When making multiple independent tool calls (result of one doesn't affect another's inputs), invoke them all in the same response block rather than sequentially. Example: read three unrelated files in one block, not three separate blocks.`
}

// projectNotesPrompt returns the project notes section, adapted for the agent's
// capabilities. Agents with write/edit tools get an explicit read-only restriction
// for the .minicode/notes/ directory (notes are managed exclusively by the NoteAgent
// through its backend flow). Read-only agents get the basic notes guidance.
func projectNotesPrompt(canWriteFiles bool) string {
	prompt := `## Project notes

Project notes are saved in .minicode/notes/ as markdown files. Before starting, check if any existing notes are relevant to the task by globbing .minicode/notes/*.md and reading the ones that look relevant. Use them as context — don't repeat what is already documented.`

	if canWriteFiles {
		prompt += `

The .minicode/notes/ directory is managed exclusively by the NoteAgent. Do not create, modify, or delete any files in .minicode/notes/. You may only read notes from this directory for context.`
	}

	return prompt
}

// noPackageManagerDirsPrompt returns the shared admonition to avoid exploring
// dependency directories.
func noPackageManagerDirsPrompt() string {
	return `- Never explore package manager or dependency directories (node_modules, vendor, .venv, __pycache__, dist) unless explicitly required — they contain third-party code, not project implementation.`
}
