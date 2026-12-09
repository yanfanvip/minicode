package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// EditTool replaces a unique substring in a file with new content.
// It supports three targeting modes (priority order): symbol, old_string, line range.
type EditTool struct {
	Store *callgraph.Store
}

// NewEditTool creates an EditTool backed by the callgraph store for symbol-based targeting.
func NewEditTool(store *callgraph.Store) EditTool {
	return EditTool{Store: store}
}

func (EditTool) ID() string            { return "edit" }
func (EditTool) PermitsParallel() bool { return false }

func (EditTool) Description() string {
	return `修改项目源代码。优先通过代码符号或代码位置定位目标，而不是要求 Agent 提供完整的旧代码。支持按符号、行范围和文本三种方式定位。使用行范围时，起始行（start_line）与终止行（end_line）应成对出现（推荐）。工具在执行前会重新读取当前文件并验证目标位置，避免因代码在 Agent 读取后发生变化而误修改。编辑成功后自动格式化相关代码并返回 unified diff、实际修改范围和新的文件版本信息。`
}

func (EditTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {
				"type": "string",
				"description": "项目相对文件路径。"
			},
			"symbol": {
				"type": "string",
				"description": "要修改的代码符号，例如 PromptBuilder.Build、UserService.Create。优先使用符号定位整个函数、方法、类型或变量。"
			},
			"start_line": {
				"type": "integer",
				"minimum": 1,
				"description": "代码修改区域起始行号，1-based。与 end_line 成对出现（推荐）；单独使用时仅替换该行。"
			},
			"end_line": {
				"type": "integer",
				"minimum": 1,
				"description": "代码修改区域结束行号，1-based，包含该行。与 start_line 成对出现（推荐）；单独提供会报错。"
			},
			"old_string": {
				"type": "string",
				"description": "可选的原始代码片段，用于在指定区域内进一步确认修改目标。通常不需要提供完整函数。"
			},
			"new_string": {
				"type": "string",
				"description": "替换后的代码内容。"
			},
			"replace_all": {
				"type": "boolean",
				"description": "是否替换所有匹配项。默认 false。"
			}
		},
		"required": ["path", "new_string"]
	}`)
}

// matchResult holds the byte range of a match inside the original (pre‑normalization) haystack.
type matchResult struct {
	Start    int
	End      int
	Strategy string // which fuzzy strategy found the match (empty for exact)
}

func (t EditTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path       string `json:"path"`
		Symbol     string `json:"symbol"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		StartLine  flexInt `json:"start_line"`
		EndLine    flexInt `json:"end_line"`
		ReplaceAll flexBool `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse edit input: %w", err)
	}
	if input.Path == "" {
		return Result{}, fmt.Errorf("path 是必需的")
	}
	if input.NewString == "" {
		return Result{}, fmt.Errorf("new_string 是必需的")
	}
	if input.EndLine > 0 && input.StartLine <= 0 {
		return Result{}, fmt.Errorf("end_line 需要配合 start_line 使用")
	}
	if input.Symbol == "" && input.OldString == "" && input.StartLine <= 0 {
		return Result{}, fmt.Errorf("至少需要提供 symbol、old_string 或 start_line 之一来定位修改目标")
	}

	path, note := ResolveWorkspacePathRelaxed(tctx.SessionDir, tctx.ProjectDir, input.Path)
	if err := GuardWritablePath(tctx.SessionDir, tctx.ProjectDir, path); err != nil {
		return Result{}, err
	}

	content, err := readFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("%w%s", err, pathErrorHint(tctx.SessionDir, tctx.ProjectDir, path))
	}

	// ── Resolve edit region ──────────────────────────────────────────────────
	// Priority 1: symbol → file + line range from callgraph
	// Priority 2: old_string → fuzzy match (with optional line range narrowing)
	// Priority 3: line range → direct replacement

	editStart, editEnd := 0, 0 // byte offsets into content defining the target region
	hasRegion := false
	regionSource := ""

	hasLR := input.StartLine > 0

	// --- Symbol-based targeting ---
	if input.Symbol != "" {
		if t.Store == nil {
			return Result{}, fmt.Errorf("符号定位需要 callgraph store，但未配置")
		}
		nodes, err := t.Store.SearchNodes(tctx.ProjectDir, input.Symbol, 10)
		if err != nil {
			return Result{}, fmt.Errorf("搜索符号 %q 失败: %w", input.Symbol, err)
		}
		// Try to find an exact or best match
		var best *callgraph.CallNode
		for i := range nodes {
			n := &nodes[i]
			if n.Symbol == input.Symbol || strings.HasSuffix(n.Symbol, "."+input.Symbol) {
				best = n
				break
			}
		}
		if best == nil && len(nodes) > 0 {
			best = &nodes[0]
		}
		if best == nil {
			return Result{}, fmt.Errorf("未找到符号 %q 的定义", input.Symbol)
		}
		if best.FilePath == "" || best.Line <= 0 {
			return Result{}, fmt.Errorf("符号 %q 缺少位置信息", input.Symbol)
		}
		// Verify that the symbol's file matches the target path
		symAbsPath := filepath.Join(tctx.ProjectDir, best.FilePath)
		if filepath.ToSlash(symAbsPath) != filepath.ToSlash(path) {
			path = symAbsPath
			content, err = readFile(path)
			if err != nil {
				return Result{}, err
			}
			if err := GuardWritablePath(tctx.SessionDir, tctx.ProjectDir, path); err != nil {
				return Result{}, err
			}
		}
		// Find the end of the symbol's region.
		// Prefer end_line from callgraph (tree-sitter derived), fallback to brace matching.
		if best.EndLine > 0 && best.EndLine >= best.Line {
			// Compute byte range from line numbers
			startByte := lineToByteOffset(content, best.Line)
			endByte := lineToByteOffset(content, best.EndLine)
			// endByte points to start of endLine; include the whole end line.
			lines := strings.Split(content, "\n")
			if best.EndLine-1 < len(lines) {
				endByte += len(lines[best.EndLine-1]) + 1 // +1 for \n
			}
			if endByte > len(content) {
				endByte = len(content)
			}
			editStart, editEnd = startByte, endByte
		} else {
			symStart, symEnd := findSymbolRegion(content, best.Line)
			editStart, editEnd = symStart, symEnd
		}
		hasRegion = true
		regionSource = fmt.Sprintf("符号 %q (第 %d 行)", best.Symbol, best.Line)

		// If old_string is also provided, narrow the region within symbol bounds
		if input.OldString != "" {
			narrowed := content[editStart:editEnd]
			match, _, ok := fuzzyFind(narrowed, input.OldString)
			if ok {
				matchedText := narrowed[match.Start:match.End]
				count := strings.Count(narrowed, matchedText)
				if count == 1 || bool(input.ReplaceAll) {
					editStart = editStart + match.Start
					editEnd = editStart + (match.End - match.Start)
				}
			}
		}
	}

	// --- old_string-based targeting (no symbol) ---
	if !hasRegion && input.OldString != "" {
		match, strategiesTried, ok, simScan, simScanOK := fuzzyFindCore(content, input.OldString)
		if ok {
			matchedText := content[match.Start:match.End]
			count := strings.Count(content, matchedText)

			if bool(input.ReplaceAll) {
				// Replace all occurrences of the matched text
				newContent := strings.ReplaceAll(content, matchedText, input.NewString)
				if newContent == content {
					return Result{}, fmt.Errorf("文件未变化——替换内容与原内容相同")
				}
				if err := writeFile(path, newContent); err != nil {
					return Result{}, err
				}
				SyncCallGraphAfterWrite(tctx, path)
				output := fmt.Sprintf("已替换全部 %d 处匹配。", count)
				if match.Strategy != "" {
					output = fmt.Sprintf("已替换全部 %d 处匹配（通过 %q 模式匹配成功）。", count, match.Strategy)
				}
				return Result{Title: input.Path, Output: output}, nil
			}

			if count == 1 {
				editStart, editEnd = match.Start, match.End
				hasRegion = true
				if match.Strategy != "" {
					regionSource = fmt.Sprintf("文本匹配（%q 模式）", match.Strategy)
				} else {
					regionSource = "精确文本匹配"
				}
			} else if hasLR {
				// fall through to line range
			} else if sl, el, score, ok := resolveAutoLineRange(content, input.OldString, simScan, simScanOK); ok {
				newContent, err := replaceByLineRange(content, sl, el, input.NewString)
				if err != nil {
					return Result{}, err
				}
				output := fmt.Sprintf("old_string 匹配不唯一，已按相似度 %.0f%% 自动回退并替换第 %d-%d 行。", score*100, sl, maxLine(sl, el))
				if err := writeFile(path, newContent); err != nil {
					return Result{}, err
				}
				SyncCallGraphAfterWrite(tctx, path)
				return Result{Title: input.Path, Output: output}, nil
			} else {
				return Result{}, fmt.Errorf("匹配到的文本在文件中出现了 %d 次——编辑需要唯一匹配。请提供更长的上下文、使用 replace_all 或使用行范围模式（start_line）", count)
			}
		} else if hasLR {
			// fall through to line range
		} else if sl, el, score, ok := resolveAutoLineRange(content, input.OldString, simScan, simScanOK); ok {
			newContent, err := replaceByLineRange(content, sl, el, input.NewString)
			if err != nil {
				return Result{}, err
			}
			output := fmt.Sprintf("old_string 未精确匹配，已按相似度 %.0f%% 自动回退并替换第 %d-%d 行。", score*100, sl, maxLine(sl, el))
			if err := writeFile(path, newContent); err != nil {
				return Result{}, err
			}
			SyncCallGraphAfterWrite(tctx, path)
			return Result{Title: input.Path, Output: output}, nil
		} else {
			return Result{}, buildNotFoundError(path, input.OldString, content, strategiesTried)
		}
	}

	// --- Line range fallback (no symbol, no old_string match) ---
	if !hasRegion && hasLR {
		newContent, err := replaceByLineRange(content, int(input.StartLine), int(input.EndLine), input.NewString)
		if err != nil {
			return Result{}, err
		}
		output := fmt.Sprintf("已替换第 %d-%d 行。", input.StartLine, maxLine(int(input.StartLine), int(input.EndLine)))
		if input.OldString != "" {
			output = fmt.Sprintf("old_string 未唯一匹配，已回退并替换第 %d-%d 行。", input.StartLine, maxLine(int(input.StartLine), int(input.EndLine)))
		}
		if err := writeFile(path, newContent); err != nil {
			return Result{}, err
		}
		SyncCallGraphAfterWrite(tctx, path)
		return Result{Title: input.Path, Output: prependPathNote(note, output)}, nil
	}

	if !hasRegion {
		return Result{}, fmt.Errorf("未能完成替换")
	}

	// ── Apply replacement on the resolved region ─────────────────────────────
	newContent := content[:editStart] + input.NewString + content[editEnd:]
	if newContent == content {
		return Result{}, fmt.Errorf("文件未变化——替换内容与原内容相同")
	}
	if err := writeFile(path, newContent); err != nil {
		return Result{}, err
	}

	SyncCallGraphAfterWrite(tctx, path)

	origLines := strings.Count(content[:editStart], "\n") + 1
	newEndLines := strings.Count(input.NewString, "\n") + 1
	output := fmt.Sprintf("已替换（%s），第 %d-%d 行区域。", regionSource, origLines, origLines+newEndLines-1)
	return Result{Title: input.Path, Output: prependPathNote(note, output)}, nil
}

// ---------------------------------------------------------------------------
// 行范围模式
// ---------------------------------------------------------------------------

// replaceByLineRange replaces content between startLine and endLine (1‑based, inclusive).
func replaceByLineRange(content string, startLine, endLine int, newString string) (string, error) {
	lines := strings.Split(content, "\n")
	if startLine > len(lines) {
		return "", fmt.Errorf("start_line %d 超出文件范围（共 %d 行）", startLine, len(lines))
	}
	if endLine <= 0 {
		endLine = startLine
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	if endLine < startLine {
		return "", fmt.Errorf("end_line (%d) 不能小于 start_line (%d)", endLine, startLine)
	}

	// Compute byte offsets
	startByte := 0
	for i := 0; i < startLine-1; i++ {
		startByte += len(lines[i]) + 1 // +1 for \n
	}
	endByte := startByte
	for i := startLine - 1; i < endLine; i++ {
		endByte += len(lines[i]) + 1
	}
	// Clamp to file length (last line may not have trailing \n)
	if endByte > len(content) {
		endByte = len(content)
	}

	// Ensure newString ends with newline if the replaced range ended with one
	if endByte < len(content) && content[endByte-1] == '\n' {
		if !strings.HasSuffix(newString, "\n") {
			newString += "\n"
		}
	}

	return content[:startByte] + newString + content[endByte:], nil
}

func maxLine(a, b int) int {
	if b > a {
		return b
	}
	return a
}

// lineToByteOffset returns the byte offset of the start of the given 1-based line number.
func lineToByteOffset(content string, line int) int {
	if line <= 1 {
		return 0
	}
	offset := 0
	lines := strings.Split(content, "\n")
	for i := 0; i < line-1 && i < len(lines); i++ {
		offset += len(lines[i]) + 1 // +1 for \n
	}
	return offset
}

// ---------------------------------------------------------------------------
// 符号区域定位
// ---------------------------------------------------------------------------

// findSymbolRegion finds the byte range [start, end) of a code symbol in content,
// given its 1-based starting line number. It uses brace-matching for block-scoped
// languages (Go, JS, TS, Java, C, etc.) and indentation-based detection for
// Python-like languages.
func findSymbolRegion(content string, symbolLine int) (int, int) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")

	if symbolLine < 1 || symbolLine > len(lines) {
		return 0, 0
	}

	// Compute byte offset of symbol line start
	startByte := 0
	for i := 0; i < symbolLine-1; i++ {
		startByte += len(lines[i]) + 1
	}

	// Look for opening brace on the symbol line or following lines
	braceSearchStart := symbolLine - 1 // 0-indexed
	openBraceLine := -1

	for i := braceSearchStart; i < len(lines) && i < braceSearchStart+5; i++ {
		if containsRealBrace(lines[i], '{') {
			openBraceLine = i
			break
		}
	}

	if openBraceLine >= 0 {
		// Brace-matching with string/comment awareness
		depth := 0
		for i := openBraceLine; i < len(lines); i++ {
			braceInStringOrComment := false
			inStrChar := byte(0) // 0 = not in string, '"' or '\'' = in that string
			escaped := false
			for j := 0; j < len(lines[i]); j++ {
				ch := lines[i][j]
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' && inStrChar != 0 {
					escaped = true
					continue
				}
				if inStrChar != 0 {
					if ch == inStrChar {
						inStrChar = 0
					}
					continue
				}
				// Not in a string — check for string start, line comment, block comment
				if ch == '"' || ch == '\'' || ch == '`' {
					inStrChar = ch
					continue
				}
				if ch == '/' {
					if j+1 < len(lines[i]) && lines[i][j+1] == '/' {
						break // line comment — ignore rest of line
					}
					if j+1 < len(lines[i]) && lines[i][j+1] == '*' {
						// block comment: scan to closing */
						braceInStringOrComment = true
						j += 2
						for j < len(lines[i])-1 {
							if lines[i][j] == '*' && lines[i][j+1] == '/' {
								j += 2
								break
							}
							j++
						}
						continue
					}
				}
				if ch == '#' && (j == 0 || !isAlphaNum(lines[i][j-1])) {
					// Python/ruby line comment (only at start or after non-alpha)
					if j == 0 || lines[i][j-1] == ' ' || lines[i][j-1] == '\t' {
						break // line comment
					}
				}
				// Count braces only outside strings and comments
				if ch == '{' {
					depth++
				} else if ch == '}' {
					depth--
					if depth == 0 {
						// Found the end
						endByte := 0
						for k := 0; k <= i; k++ {
							endByte += len(lines[k]) + 1
						}
						if endByte > len(content) {
							endByte = len(content)
						}
						return startByte, endByte
					}
				}
			}
			_ = braceInStringOrComment
		}
		// If braces didn't close, return to end of file
		return startByte, len(content)
	}

	// Python-like or braceless: use indentation.
	// The symbol line is the "def" line; body lines have deeper indentation.
	symIndent := leadingSpaces(lines[braceSearchStart])

	endLine := len(lines) - 1
	for i := braceSearchStart + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue // skip blank lines within body
		}
		lineIndent := leadingSpaces(line)
		if lineIndent <= symIndent && strings.TrimSpace(line) != "" {
			endLine = i - 1
			break
		}
		endLine = i
	}

	endByte := 0
	for j := 0; j <= endLine; j++ {
		endByte += len(lines[j]) + 1
	}
	if endByte > len(content) {
		endByte = len(content)
	}
	return startByte, endByte
}

// containsRealBrace checks if the line contains the target brace character
// outside of string literals and line comments.
func containsRealBrace(line string, target byte) bool {
	inStr := byte(0)
	escaped := false
	for j := 0; j < len(line); j++ {
		ch := line[j]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inStr != 0 {
			escaped = true
			continue
		}
		if inStr != 0 {
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		if ch == '/' && j+1 < len(line) && line[j+1] == '/' {
			break // line comment
		}
		if ch == '#' && (j == 0 || line[j-1] == ' ' || line[j-1] == '\t') {
			break // Python line comment
		}
		if ch == target {
			return true
		}
	}
	return false
}

// isAlphaNum reports whether b is an ASCII letter or digit.
func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// leadingSpaces counts leading whitespace characters (spaces and tabs) in s.
func leadingSpaces(s string) int {
	count := 0
	for _, r := range s {
		if r == ' ' || r == '\t' {
			count++
		} else {
			break
		}
	}
	return count
}

// ---------------------------------------------------------------------------
// 模糊匹配
// ---------------------------------------------------------------------------

// fuzzyFind tries exact match first, then a cascade of normalization strategies.
// It returns the match range in the original haystack, the list of strategies
// tried (for diagnostics), and whether a match was found.
func fuzzyFind(haystack, needle string) (matchResult, []string, bool) {
	m, tried, ok, _, _ := fuzzyFindCore(haystack, needle)
	return m, tried, ok
}

// fuzzyFindCore is fuzzyFind plus the raw similarity scan from strategy 13
// (computed whether or not it ends up matching). A caller that needs the
// auto-line-range fallback (see autoLineRangeFromScan) after fuzzyFindCore
// fails, or succeeds ambiguously, reuses that scan instead of re-running the
// same O(lines × needle²) sliding-window Levenshtein sweep a second time.
func fuzzyFindCore(haystack, needle string) (match matchResult, tried []string, ok bool, scan similarityScan, scanOK bool) {
	tried = make([]string, 0, 8)

	// 1. Exact match (fast path — no normalization)
	if idx := strings.Index(haystack, needle); idx >= 0 {
		return matchResult{Start: idx, End: idx + len(needle)}, tried, true, similarityScan{}, false
	}

	// --- Pre‑compute commonly used normalizations ---
	normHaystack := strings.ReplaceAll(haystack, "\r\n", "\n")
	normNeedle := strings.ReplaceAll(needle, "\r\n", "\n")
	crlfNormalized := normHaystack != haystack || normNeedle != needle

	// 1b. Strip ReadTool / citation line-number prefixes from needle.
	// Models often paste "     7\t    body {" from read output into old_string.
	if strippedNeedle, stripped := stripLineNumberPrefixes(normNeedle); stripped {
		tried = append(tried, "strip-line-numbers")
		if idx := strings.Index(normHaystack, strippedNeedle); idx >= 0 {
			start, end := mapRange(haystack, normHaystack, idx, idx+len(strippedNeedle))
			return matchResult{Start: start, End: end, Strategy: "strip-line-numbers"}, tried, true, similarityScan{}, false
		}
		// Combine with leading-ws-per-line on the stripped needle.
		lwHay := trimLeadingSpacePerLine(normHaystack)
		lwNeedle := trimLeadingSpacePerLine(strippedNeedle)
		if idx := strings.Index(lwHay, lwNeedle); idx >= 0 {
			tried = append(tried, "strip-line-numbers+leading-ws-per-line")
			normIdx := mapLeadingTrimmedToNorm(normHaystack, lwHay, idx)
			normEnd := mapLeadingTrimmedToNorm(normHaystack, lwHay, idx+len(lwNeedle))
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "strip-line-numbers+leading-ws-per-line"}, tried, true, similarityScan{}, false
		}
		if start, end, ok := matchSpaceRuns(normHaystack, strippedNeedle); ok {
			tried = append(tried, "strip-line-numbers+space-runs")
			oStart, oEnd := mapRange(haystack, normHaystack, start, end)
			return matchResult{Start: oStart, End: oEnd, Strategy: "strip-line-numbers+space-runs"}, tried, true, similarityScan{}, false
		}
	}

	// 2. CRLF → LF normalization (only if different from exact)
	if crlfNormalized {
		tried = append(tried, "crlf-normalized")
		if idx := strings.Index(normHaystack, normNeedle); idx >= 0 {
			start, end := mapRange(haystack, normHaystack, idx, idx+len(normNeedle))
			return matchResult{Start: start, End: end, Strategy: "crlf-normalized"}, tried, true, similarityScan{}, false
		}
	}

	// 3. Trim trailing whitespace on each line
	trimHaystack := trimTrailingPerLine(normHaystack)
	trimNeedle := trimTrailingPerLine(normNeedle)
	if trimHaystack != normHaystack || trimNeedle != normNeedle {
		tried = append(tried, "trailing-ws")
		if idx := strings.Index(trimHaystack, trimNeedle); idx >= 0 {
			// Map from trimmed positions back through norm → original
			normIdx := mapTrimmedToNorm(normHaystack, trimHaystack, idx)
			normEnd := mapTrimmedToNorm(normHaystack, trimHaystack, idx+len(trimNeedle))
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "trailing-ws"}, tried, true, similarityScan{}, false
		}
	}

	// 4. Trim leading / trailing whitespace of the entire needle
	trimmedNeedle := strings.TrimSpace(normNeedle)
	if trimmedNeedle != normNeedle {
		tried = append(tried, "leading-ws")
		if idx := strings.Index(normHaystack, trimmedNeedle); idx >= 0 {
			start, end := mapRange(haystack, normHaystack, idx, idx+len(trimmedNeedle))
			return matchResult{Start: start, End: end, Strategy: "leading-ws"}, tried, true, similarityScan{}, false
		}
	}

	// 5. Trim leading whitespace per line (ignore indentation differences)
	//    Applied on CRLF-normalized string (independent of strategies 3-4)
	lwHaystack := trimLeadingSpacePerLine(normHaystack)
	lwNeedle := trimLeadingSpacePerLine(normNeedle)
	if lwHaystack != normHaystack || lwNeedle != normNeedle {
		tried = append(tried, "leading-ws-per-line")
		if idx := strings.Index(lwHaystack, lwNeedle); idx >= 0 {
			normIdx := mapLeadingTrimmedToNorm(normHaystack, lwHaystack, idx)
			normEnd := mapLeadingTrimmedToNorm(normHaystack, lwHaystack, idx+len(lwNeedle))
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "leading-ws-per-line"}, tried, true, similarityScan{}, false
		}
	}

	// 6. Normalize tabs → 4-space equivalent (independent of strategies 3-5)
	normTabsHaystack := strings.ReplaceAll(normHaystack, "\t", "    ")
	normTabsNeedle := strings.ReplaceAll(normNeedle, "\t", "    ")
	if normTabsHaystack != normHaystack || normTabsNeedle != normNeedle {
		tried = append(tried, "tab-normalized")
		if idx := strings.Index(normTabsHaystack, normTabsNeedle); idx >= 0 {
			normIdx := mapTabsToNorm(normHaystack, normTabsHaystack, idx)
			normEnd := mapTabsToNorm(normHaystack, normTabsHaystack, idx+len(normTabsNeedle))
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "tab-normalized"}, tried, true, similarityScan{}, false
		}
	}

	// === Combined strategies (handle multiple whitespace differences at once) ===

	// 7. CRLF normalization + trim leading whitespace per line
	//    (strategy 5 already operates on normHaystack, so this covers the case
	//     where CRLF normalization is needed AND indentation differs)
	if crlfNormalized {
		tried = append(tried, "crlf+leading-ws-per-line")
		// strategy 5 already tests this combination via normHaystack
		// No separate check needed — it's covered.
	}

	// 8. Trim trailing + leading whitespace per line (applied on CRLF-normalized)
	tlHaystack := trimLeadingSpacePerLine(trimHaystack)
	tlNeedle := trimLeadingSpacePerLine(trimNeedle)
	if tlHaystack != trimHaystack || tlNeedle != trimNeedle {
		tried = append(tried, "trailing+leading-ws-per-line")
		if idx := strings.Index(tlHaystack, tlNeedle); idx >= 0 {
			// Map: tlHaystack → trimHaystack → normHaystack → haystack
			trimIdx := mapLeadingTrimmedToNorm(trimHaystack, tlHaystack, idx)
			trimEnd := mapLeadingTrimmedToNorm(trimHaystack, tlHaystack, idx+len(tlNeedle))
			normIdx := mapTrimmedToNorm(normHaystack, trimHaystack, trimIdx)
			normEnd := mapTrimmedToNorm(normHaystack, trimHaystack, trimEnd)
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "trailing+leading-ws-per-line"}, tried, true, similarityScan{}, false
		}
	}

	// 9. Full normalization: tabs → spaces + trim trailing + leading per line
	fullHaystack := strings.ReplaceAll(tlHaystack, "\t", "    ")
	fullNeedle := strings.ReplaceAll(tlNeedle, "\t", "    ")
	if fullHaystack != tlHaystack || fullNeedle != tlNeedle {
		tried = append(tried, "full-normalization")
		if idx := strings.Index(fullHaystack, fullNeedle); idx >= 0 {
			// Map: fullHaystack → tlHaystack → trimHaystack → normHaystack → haystack
			tlIdx := mapTabsToNorm(tlHaystack, fullHaystack, idx)
			tlEnd := mapTabsToNorm(tlHaystack, fullHaystack, idx+len(fullNeedle))
			trimIdx := mapLeadingTrimmedToNorm(trimHaystack, tlHaystack, tlIdx)
			trimEnd := mapLeadingTrimmedToNorm(trimHaystack, tlHaystack, tlEnd)
			normIdx := mapTrimmedToNorm(normHaystack, trimHaystack, trimIdx)
			normEnd := mapTrimmedToNorm(normHaystack, trimHaystack, trimEnd)
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "full-normalization"}, tried, true, similarityScan{}, false
		}
	}

	// 10. Flexible horizontal whitespace: tab/NBSP → space, collapse space runs.
	//     Also trim leading/trailing spaces per line. Handles "margin:  0" vs "margin: 0".
	if start, end, ok := matchSpaceRuns(normHaystack, normNeedle); ok {
		tried = append(tried, "space-runs")
		oStart, oEnd := mapRange(haystack, normHaystack, start, end)
		return matchResult{Start: oStart, End: oEnd, Strategy: "space-runs"}, tried, true, similarityScan{}, false
	}
	tried = append(tried, "space-runs")

	// 11. Trailing newline flexibility (needle has extra/missing final \n).
	for _, variant := range trailingNewlineVariants(normNeedle) {
		if variant == normNeedle {
			continue
		}
		if idx := strings.Index(normHaystack, variant); idx >= 0 {
			tried = append(tried, "trailing-newline")
			start, end := mapRange(haystack, normHaystack, idx, idx+len(variant))
			return matchResult{Start: start, End: end, Strategy: "trailing-newline"}, tried, true, similarityScan{}, false
		}
		if start, end, ok := matchSpaceRuns(normHaystack, variant); ok {
			tried = append(tried, "trailing-newline+space-runs")
			oStart, oEnd := mapRange(haystack, normHaystack, start, end)
			return matchResult{Start: oStart, End: oEnd, Strategy: "trailing-newline+space-runs"}, tried, true, similarityScan{}, false
		}
	}

	// 12. Quote normalization (curly → straight) + space-runs.
	qHaystack := normalizeQuotes(normHaystack)
	qNeedle := normalizeQuotes(normNeedle)
	if qHaystack != normHaystack || qNeedle != normNeedle {
		tried = append(tried, "quote-normalized")
		if idx := strings.Index(qHaystack, qNeedle); idx >= 0 {
			// Map via quote-normalized → need map that treats curly/straight as aligned.
			start, end := mapQuoteNormalizedRange(normHaystack, qHaystack, idx, idx+len(qNeedle))
			oStart, oEnd := mapRange(haystack, normHaystack, start, end)
			return matchResult{Start: oStart, End: oEnd, Strategy: "quote-normalized"}, tried, true, similarityScan{}, false
		}
		if start, end, ok := matchSpaceRuns(qHaystack, qNeedle); ok {
			tried = append(tried, "quote-normalized+space-runs")
			// start/end are in qHaystack; map to normHaystack then original.
			nStart, nEnd := mapQuoteNormalizedRange(normHaystack, qHaystack, start, end)
			oStart, oEnd := mapRange(haystack, normHaystack, nStart, nEnd)
			return matchResult{Start: oStart, End: oEnd, Strategy: "quote-normalized+space-runs"}, tried, true, similarityScan{}, false
		}
	}

	// 13. Character similarity over same line-count windows. The scan itself is
	// returned regardless of match/no-match so a caller falling through to the
	// auto-line-range suggestion (a lower acceptance bar) can reuse it.
	scan, scanOK = scanSimilarityWindows(normHaystack, normNeedle)
	if m, score, ok := matchFromSimilarityScan(scan, scanOK, normHaystack); ok {
		tried = append(tried, fmt.Sprintf("similarity(%.0f%%)", score*100))
		oStart, oEnd := mapRange(haystack, normHaystack, m.Start, m.End)
		return matchResult{Start: oStart, End: oEnd, Strategy: fmt.Sprintf("similarity(%.0f%%)", score*100)}, tried, true, scan, scanOK
	}
	tried = append(tried, "similarity")

	return matchResult{}, tried, false, scan, scanOK
}

// ---------------------------------------------------------------------------
// Position mapping helpers
// ---------------------------------------------------------------------------

// mapRange maps a byte range [start, end) in the normalized string back to the
// original haystack.  Handles CRLF→LF normalization and trailing‑whitespace
// trimming.  It works by finding the byte at `start` in haystack and then
// walking forward to find the byte at `end`.
func mapRange(haystack, normalized string, start, end int) (int, int) {
	if normalized == haystack {
		return start, end
	}

	// Fast path: normalized is just CRLF removed
	if normalized == strings.ReplaceAll(haystack, "\r\n", "\n") {
		return mapCRLFRange(haystack, start, end)
	}

	// Fast path: normalized is trailing whitespace trimmed per line
	if normalized == strings.TrimRight(strings.ReplaceAll(haystack, "\r\n", "\n"), " \t") {
		origNorm := strings.ReplaceAll(haystack, "\r\n", "\n")
		normIdx := mapTrimmedToNorm(origNorm, normalized, start)
		normEnd := mapTrimmedToNorm(origNorm, normalized, end)
		return mapCRLFRange(haystack, normIdx, normEnd)
	}

	// Generic: walk through both strings to find the corresponding positions.
	// This works when normalized is a subsequence of haystack (characters removed, none added).
	origStart := mapGeneric(haystack, normalized, start)
	origEnd := mapGeneric(haystack, normalized, end)
	return origStart, origEnd
}

// mapGeneric finds the position in haystack that corresponds to position `pos`
// in normalized.  It assumes normalized is obtained by deleting bytes from
// haystack (no insertions or substitutions).
func mapGeneric(haystack, normalized string, pos int) int {
	if pos == 0 {
		return 0
	}
	ni := 0
	for oi := 0; oi < len(haystack) && ni < pos; oi++ {
		if haystack[oi] == normalized[ni] {
			ni++
			if ni == pos {
				return oi + 1
			}
		}
	}
	// Fallback: return the end of haystack if we ran out
	return len(haystack)
}

// mapTrimmedToNorm maps a position in the trimmed string back to the original
// (non-trimmed) string.  It works line-by-line: for each line, trailing whitespace
// was removed, so the '\n' in trimmed maps to the '\n' after trailing whitespace in orig.
func mapTrimmedToNorm(orig, trimmed string, pos int) int {
	if pos == 0 {
		return 0
	}
	origLines := strings.Split(orig, "\n")
	trimmedLines := strings.Split(trimmed, "\n")

	origOffset := 0
	trimmedOffset := 0

	for i := 0; i < len(trimmedLines) && i < len(origLines); i++ {
		trimLine := trimmedLines[i]
		origLine := origLines[i]

		lineContentEnd := trimmedOffset + len(trimLine) - 1 // last char of line content

		if pos <= lineContentEnd {
			// Position is within line content (not the '\n')
			col := pos - trimmedOffset
			return origOffset + col
		}

		if pos == lineContentEnd+1 {
			// Position is at the '\n' — maps to the '\n' after trailing whitespace in orig
			return origOffset + len(origLine)
		}

		// Position is in a later line
		trimmedOffset += len(trimLine) + 1 // +1 for '\n'
		origOffset += len(origLine) + 1    // +1 for '\n'
	}

	return origOffset
}

// mapLeadingTrimmedToNorm maps a byte offset in `trimmed` (leading whitespace removed per line)
// back to the corresponding byte offset in `norm` (not trimmed).
// It works line-by-line: for each line, leading whitespace was removed, so we
// need to skip that whitespace when mapping back.
func mapLeadingTrimmedToNorm(norm, trimmed string, pos int) int {
	if len(norm) == 0 || len(trimmed) == 0 {
		return 0
	}
	normLines := strings.Split(norm, "\n")
	trimmedLines := strings.Split(trimmed, "\n")

	normOffset := 0
	trimmedOffset := 0

	for i := 0; i < len(trimmedLines) && i < len(normLines); i++ {
		trimLine := trimmedLines[i]
		normLine := normLines[i]

		lineContentEnd := trimmedOffset + len(trimLine) - 1 // last char of line content

		if pos <= lineContentEnd {
			// Position is within line content (not the '\n')
			col := pos - trimmedOffset
			// Leading whitespace was removed: trimmed position = norm position - leading count
			// So norm position = leading count + col
			leading := len(normLine) - len(strings.TrimLeft(normLine, " \t\r"))
			mapped := leading + col
			if mapped > len(normLine) {
				mapped = len(normLine)
			}
			return normOffset + mapped
		}

		if pos == lineContentEnd+1 {
			// Position is at the '\n'
			return normOffset + len(normLine)
		}

		// Position is in a later line
		trimmedOffset += len(trimLine) + 1 // +1 for '\n'
		normOffset += len(normLine) + 1    // +1 for '\n'
	}

	return normOffset
}

// mapTabsToNorm maps a byte position in `expanded` (tabs replaced with spaces)
// back to the corresponding byte position in `original` (tabs present).
func mapTabsToNorm(original, expanded string, pos int) int {
	if pos == 0 {
		return 0
	}
	oi := 0
	ei := 0
	for oi < len(original) && ei < pos {
		if original[oi] == '\t' {
			// Tab in original was expanded to spaces in expanded
			tabWidth := 4
			if ei+tabWidth <= len(expanded) && strings.Repeat(" ", tabWidth) == expanded[ei:ei+tabWidth] {
				ei += tabWidth
				oi++
			} else {
				// Partial tab expansion or edge case
				ei++
				oi++
			}
		} else {
			oi++
			ei++
		}
	}
	return oi
}

// mapCRLFRange maps a byte range from LF‑only string back to CRLF string.
// Each "\r\n" in haystack becomes "\n" in normalized, so we need to account
// for the extra '\r' bytes.
func mapCRLFRange(haystack string, start, end int) (int, int) {
	origStart := mapCRLFPos(haystack, start)
	origEnd := mapCRLFPos(haystack, end)
	return origStart, origEnd
}

// mapCRLFPos maps a single byte position from LF-only string back to CRLF string.
// Each "\r\n" in haystack becomes "\n" in normalized, so we need to account
// for the extra '\r' bytes.
func mapCRLFPos(crlf string, pos int) int {
	if pos == 0 {
		return 0
	}
	oi := 0
	ni := 0
	for oi < len(crlf) {
		// Skip \r that is part of \r\n (it's removed in normalized string)
		if crlf[oi] == '\r' && oi+1 < len(crlf) && crlf[oi+1] == '\n' {
			oi++ // skip \r
		}
		if ni == pos {
			return oi
		}
		ni++
		oi++
	}
	return oi
}

// ---------------------------------------------------------------------------
// Trimming helpers
// ---------------------------------------------------------------------------

// trimTrailingPerLine removes trailing spaces/tabs from each line.
func trimTrailingPerLine(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.Join(lines, "\n")
}

// trimLeadingSpacePerLine removes leading whitespace from each line.
func trimLeadingSpacePerLine(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimLeft(line, " \t\r")
	}
	return strings.Join(lines, "\n")
}

// lineNumberPrefix matches ReadTool ("%6d\t%s") and common citation prefixes
// like "12|" or "12: " at the start of a line.
var lineNumberPrefix = regexp.MustCompile(`^[ \t]*\d+[ \t]*(?:\t|\||:\s)`)

// stripLineNumberPrefixes removes editor/read line-number prefixes from each line
// when a majority of non-empty lines look numbered. Returns (result, changed).
func stripLineNumberPrefixes(s string) (string, bool) {
	lines := strings.Split(s, "\n")
	nonEmpty, stripped := 0, 0
	out := make([]string, len(lines))
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			out[i] = line
			continue
		}
		nonEmpty++
		loc := lineNumberPrefix.FindStringIndex(line)
		if loc != nil && loc[0] == 0 {
			out[i] = line[loc[1]:]
			stripped++
		} else {
			out[i] = line
		}
	}
	// Require majority so we don't strip legitimate lines that happen to start with "1\t".
	if nonEmpty == 0 || stripped*2 < nonEmpty {
		return s, false
	}
	joined := strings.Join(out, "\n")
	if joined == s {
		return s, false
	}
	return joined, true
}

// isHorizontalWS reports whether r is horizontal whitespace (space, tab, NBSP, etc.).
func isHorizontalWS(r rune) bool {
	switch r {
	case ' ', '\t', '\r', '\u00a0', '\u2007', '\u202f':
		return true
	default:
		return unicode.Is(unicode.Zs, r)
	}
}

// normalizeSpaceRunsWithMap collapses horizontal whitespace runs to a single space,
// maps tab/NBSP to space, and trims leading/trailing spaces on each line.
// toOrig[i] is the byte offset in s of norm[i]; toOrig[len(norm)] is len(s).
func normalizeSpaceRunsWithMap(s string) (norm string, toOrig []int) {
	type piece struct {
		b byte
		o int
	}
	pieces := make([]piece, 0, len(s))
	prevSpace := false
	lineStart := true

	dropTrailingSpace := func() {
		if prevSpace && len(pieces) > 0 && pieces[len(pieces)-1].b == ' ' {
			pieces = pieces[:len(pieces)-1]
		}
		prevSpace = false
	}

	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\r' {
			if i+size < len(s) && s[i+size] == '\n' {
				i += size
				continue
			}
			dropTrailingSpace()
			lineStart = true
			pieces = append(pieces, piece{'\n', i})
			i += size
			continue
		}
		if r == '\n' {
			dropTrailingSpace()
			lineStart = true
			pieces = append(pieces, piece{'\n', i})
			i += size
			continue
		}
		if isHorizontalWS(r) {
			if !lineStart && !prevSpace {
				pieces = append(pieces, piece{' ', i})
				prevSpace = true
			}
			i += size
			continue
		}
		prevSpace = false
		lineStart = false
		for k := 0; k < size; k++ {
			pieces = append(pieces, piece{s[i+k], i + k})
		}
		i += size
	}
	dropTrailingSpace()

	var b strings.Builder
	b.Grow(len(pieces))
	toOrig = make([]int, 0, len(pieces)+1)
	for _, p := range pieces {
		b.WriteByte(p.b)
		toOrig = append(toOrig, p.o)
	}
	toOrig = append(toOrig, len(s))
	return b.String(), toOrig
}

// matchSpaceRuns finds needle in haystack under flexible horizontal whitespace rules.
// Returns offsets into the CRLF-normalized strings. Ambiguous matches are rejected.
func matchSpaceRuns(haystack, needle string) (start, end int, ok bool) {
	normH, mapH := normalizeSpaceRunsWithMap(haystack)
	normN, _ := normalizeSpaceRunsWithMap(needle)
	if normN == "" {
		return 0, 0, false
	}
	if strings.Count(normH, normN) != 1 {
		return 0, 0, false
	}
	idx := strings.Index(normH, normN)
	if idx < 0 {
		return 0, 0, false
	}
	endIdx := idx + len(normN)
	if endIdx > len(mapH)-1 {
		endIdx = len(mapH) - 1
	}
	return mapH[idx], mapH[endIdx], true
}

func trailingNewlineVariants(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	out := []string{s}
	trimmed := strings.TrimRight(s, "\n")
	if trimmed != s {
		out = append(out, trimmed)
	}
	if !strings.HasSuffix(s, "\n") {
		out = append(out, s+"\n")
	}
	return out
}

func normalizeQuotes(s string) string {
	return strings.NewReplacer(
		"\u201c", "\"", "\u201d", "\"",
		"\u2018", "'", "\u2019", "'",
		"\u00ab", "\"", "\u00bb", "\"",
		"\u2039", "'", "\u203a", "'",
	).Replace(s)
}

// normalizeQuotesWithMap replaces curly quotes with ASCII and records byte mapping.
func normalizeQuotesWithMap(s string) (norm string, toOrig []int) {
	var b strings.Builder
	toOrig = make([]int, 0, len(s)+1)
	i := 0
	for i < len(s) {
		// Multi-byte curly quotes
		if i+2 < len(s) {
			tri := s[i : i+3]
			switch tri {
			case "\u201c", "\u201d", "\u00ab", "\u00bb":
				b.WriteByte('"')
				toOrig = append(toOrig, i)
				i += 3
				continue
			case "\u2018", "\u2019", "\u2039", "\u203a":
				b.WriteByte('\'')
				toOrig = append(toOrig, i)
				i += 3
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		b.WriteString(s[i : i+size])
		for k := 0; k < size; k++ {
			toOrig = append(toOrig, i+k)
		}
		_ = r
		i += size
	}
	toOrig = append(toOrig, len(s))
	return b.String(), toOrig
}

func mapQuoteNormalizedRange(original, _ string, start, end int) (int, int) {
	// Recompute map from original (ignore passed quotedNorm length drift).
	_, toOrig := normalizeQuotesWithMap(original)
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if start > len(toOrig)-1 {
		start = len(toOrig) - 1
	}
	if end > len(toOrig)-1 {
		end = len(toOrig) - 1
	}
	return toOrig[start], toOrig[end]
}

const (
	similarityAcceptScore = 0.88
	similarityUniqueGap   = 0.05
	autoLineAcceptScore   = 0.78
)

// similarityRatioPrenormalized is similarityRatio with the needle side already
// normalized. A sliding-window scan calls this once per window with the same
// needle every time — normalizing it on every call was pure waste since only
// the window text (a) actually changes between iterations.
func similarityRatioPrenormalized(a, normalizedB string, runesB []rune) float64 {
	na, _ := normalizeSpaceRunsWithMap(normalizeQuotes(a))
	if na == normalizedB {
		return 1
	}
	ra := []rune(na)
	if len(ra) == 0 && len(runesB) == 0 {
		return 1
	}
	dist := levenshteinRunes(ra, runesB)
	den := len(ra)
	if len(runesB) > den {
		den = len(runesB)
	}
	if den == 0 {
		return 1
	}
	score := 1 - float64(dist)/float64(den)
	if score < 0 {
		return 0
	}
	return score
}

func levenshteinRunes(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	// Two-row DP
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			cur[j] = del
			if ins < cur[j] {
				cur[j] = ins
			}
			if sub < cur[j] {
				cur[j] = sub
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// lineRangeBytes converts 1-based inclusive line numbers to byte offsets in content (LF-normalized preferred).
func lineRangeBytes(content string, startLine, endLine int) (start, end int, ok bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	if startLine < 1 || startLine > len(lines) {
		return 0, 0, false
	}
	if endLine < startLine {
		endLine = startLine
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	start = 0
	for i := 0; i < startLine-1; i++ {
		start += len(lines[i]) + 1
	}
	end = start
	for i := startLine - 1; i < endLine; i++ {
		end += len(lines[i]) + 1
	}
	if end > len(content) {
		end = len(content)
	}
	// If block is not at EOF and we included a trailing \n past last line content,
	// keep it (matches replaceByLineRange behavior).
	return start, end, true
}

// similarityScan is the outcome of sliding a same-line-count window across a
// haystack looking for the best Levenshtein-similarity match to a needle.
type similarityScan struct {
	bestI       int // 0-based index of the best window's first line
	nCount      int // window size in lines (== needle's line count)
	bestScore   float64
	secondScore float64
}

// scanSimilarityWindows runs the expensive O(lines × needle²) sliding-window
// Levenshtein scan exactly once. matchBySimilarity (fuzzyFind's strategy 13,
// high bar) and findAutoLineRange (the caller's lower-bar fallback once
// fuzzyFind has already failed) used to each run this same scan from scratch
// against the same haystack/needle — one scan, two thresholds applied by the
// two callers below, is the same result for half the CPU.
func scanSimilarityWindows(haystack, needle string) (similarityScan, bool) {
	needle = strings.ReplaceAll(needle, "\r\n", "\n")
	if stripped, ok := stripLineNumberPrefixes(needle); ok {
		needle = stripped
	}
	needle = strings.TrimRight(needle, "\n")
	nLines := strings.Split(needle, "\n")
	nCount := len(nLines)
	if nCount == 0 || strings.TrimSpace(needle) == "" {
		return similarityScan{}, false
	}
	hLines := strings.Split(haystack, "\n")
	if nCount > len(hLines) {
		return similarityScan{}, false
	}

	normNeedle, _ := normalizeSpaceRunsWithMap(normalizeQuotes(needle))
	needleRunes := []rune(normNeedle)

	bestScore, secondScore := -1.0, -1.0
	bestI := -1
	for i := 0; i+nCount <= len(hLines); i++ {
		window := strings.Join(hLines[i:i+nCount], "\n")
		sc := similarityRatioPrenormalized(window, normNeedle, needleRunes)
		if sc > bestScore {
			secondScore = bestScore
			bestScore = sc
			bestI = i
		} else if sc > secondScore {
			secondScore = sc
		}
	}
	if bestI < 0 {
		return similarityScan{}, false
	}
	return similarityScan{bestI: bestI, nCount: nCount, bestScore: bestScore, secondScore: secondScore}, true
}

func matchFromSimilarityScan(scan similarityScan, scanOK bool, normHaystack string) (matchResult, float64, bool) {
	if !scanOK {
		return matchResult{}, 0, false
	}
	if scan.bestScore < similarityAcceptScore {
		return matchResult{}, scan.bestScore, false
	}
	if scan.secondScore >= 0 && scan.bestScore-scan.secondScore < similarityUniqueGap {
		return matchResult{}, scan.bestScore, false
	}
	start, end, ok := lineRangeBytes(normHaystack, scan.bestI+1, scan.bestI+scan.nCount)
	if !ok {
		return matchResult{}, scan.bestScore, false
	}
	return matchResult{Start: start, End: end, Strategy: "similarity"}, scan.bestScore, true
}

// findAutoLineRange suggests a 1-based line range when old_string fails hard matching.
func findAutoLineRange(content, oldString string) (startLine, endLine int, score float64, ok bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	scan, scanOK := scanSimilarityWindows(content, oldString)
	return autoLineRangeFromScan(scan, scanOK)
}

// resolveAutoLineRange prefers a similarity scan fuzzyFindCore already computed
// (the common, expensive case — strategy 13 actually ran, whether it matched or
// not) over re-scanning. It only falls back to a fresh scan for the cheap edge
// case where an earlier, far cheaper strategy already matched ambiguously and
// strategy 13 never ran at all — that path still needs its own scan since
// fuzzyFindCore never computed one.
func resolveAutoLineRange(content, oldString string, scan similarityScan, scanOK bool) (startLine, endLine int, score float64, ok bool) {
	if scanOK {
		return autoLineRangeFromScan(scan, scanOK)
	}
	return findAutoLineRange(content, oldString)
}

// autoLineRangeFromScan applies the auto-line-range acceptance threshold to an
// already-computed scan, letting a caller that already has one (because
// fuzzyFind just ran strategy 13 against the same content/oldString) skip
// re-running scanSimilarityWindows entirely.
func autoLineRangeFromScan(scan similarityScan, scanOK bool) (startLine, endLine int, score float64, ok bool) {
	if !scanOK {
		return 0, 0, 0, false
	}
	if scan.bestScore < autoLineAcceptScore {
		return 0, 0, scan.bestScore, false
	}
	if scan.secondScore >= 0 && scan.bestScore-scan.secondScore < similarityUniqueGap {
		return 0, 0, scan.bestScore, false
	}
	return scan.bestI + 1, scan.bestI + scan.nCount, scan.bestScore, true
}

// ---------------------------------------------------------------------------
// Error helpers
// ---------------------------------------------------------------------------

// buildNotFoundError creates a detailed error message when old_string is not found.
func buildNotFoundError(path, oldString, content string, strategiesTried []string) error {
	totalLines := strings.Count(content, "\n") + 1
	lineCount := strings.Count(oldString, "\n") + 1

	var b strings.Builder
	fmt.Fprintf(&b, "在 %s 中未找到 old_string", path)

	if len(strategiesTried) > 0 {
		fmt.Fprintf(&b, "\n\n已尝试的匹配策略: %s", strings.Join(strategiesTried, ", "))
	}

	fmt.Fprintf(&b, "\n文件共 %d 行，搜索文本占 %d 行", totalLines, lineCount)
	fmt.Fprintf(&b, "\n\n💡 建议:")
	fmt.Fprintf(&b, "\n  1. 检查缩进和空白字符是否与文件一致")
	fmt.Fprintf(&b, "\n  2. 使用 start_line/end_line 按行号范围替换")
	fmt.Fprintf(&b, "\n  3. 将 old_string 拆分为更小的片段分步替换")
	if _, ok := stripLineNumberPrefixes(oldString); ok {
		fmt.Fprintf(&b, "\n  4. old_string 似乎含有 read 工具的行号前缀——请去掉行号后再试（或同时传 start_line）")
	}

	// Show a hint about where to look
	needleLines := strings.Split(oldString, "\n")
	if len(needleLines) > 0 {
		firstLine := strings.TrimSpace(needleLines[0])
		if firstLine != "" && len(firstLine) > 3 {
			// Search for first meaningful line in content
			fileLines := strings.Split(content, "\n")
			for i, line := range fileLines {
				trimmed := strings.TrimSpace(line)
				if strings.Contains(trimmed, firstLine) || strings.Contains(firstLine, trimmed) {
					fmt.Fprintf(&b, "\n  → 文件第 %d 行附近有相似内容", i+1)
					break
				}
			}
		}
	}

	return fmt.Errorf("%s", b.String())
}

// ---------------------------------------------------------------------------
// File I/O
// ---------------------------------------------------------------------------

func readFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取文件失败: %w", err)
	}
	return string(data), nil
}

func writeFile(path, content string) error {
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}
	return nil
}
