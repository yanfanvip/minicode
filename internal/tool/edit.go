package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// EditTool replaces a unique substring in a file with new content.
type EditTool struct{}

func (EditTool) ID() string            { return "edit" }
func (EditTool) PermitsParallel() bool { return false }

func (EditTool) Description() string {
	return `对文件应用单次搜索并替换编辑。
old_string 必须在文件中精确匹配一次。
匹配到的文本在文件中必须唯一——如果 old_string 出现多次，操作会失败。
对于多行匹配，使用与文件完全相同的缩进。

支持三种匹配模式（可同时提供 old_string 与 start_line）：
1. 默认模式：精确匹配（带智能容错，自动处理缩进/空白差异）
2. 正则模式：设置 use_regex=true，将 old_string 作为正则表达式
3. 行范围模式：设置 start_line/end_line，按行号范围替换
优先级：若同时提供 old_string 与 start_line，先尝试 old_string（或正则）；无唯一匹配时再回退到行范围。`
}

func (EditTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {
				"type": "string",
				"description": "要修改的文件路径"
			},
			"old_string": {
				"type": "string",
				"description": "要替换的文本。默认精确匹配；use_regex=true 时作为正则表达式。可与 start_line 同时提供（优先匹配 old_string）"
			},
			"new_string": {
				"type": "string",
				"description": "替换后的文本"
			},
			"use_regex": {
				"type": "boolean",
				"description": "将 old_string 视为正则表达式（默认 false）"
			},
			"start_line": {
				"type": "integer",
				"description": "替换起始行号（1-based，含）。可与 old_string 同时提供：old_string 无唯一匹配时回退到行范围"
			},
			"end_line": {
				"type": "integer",
				"description": "替换结束行号（1-based，含）。省略则仅替换 start_line 所在行"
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

func (EditTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path      string `json:"path"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
		UseRegex  bool   `json:"use_regex"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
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
	if input.UseRegex && input.OldString == "" {
		return Result{}, fmt.Errorf("use_regex=true 时 old_string 是必需的")
	}
	if input.StartLine <= 0 && input.OldString == "" {
		return Result{}, fmt.Errorf("old_string 是必需的（或使用 start_line 行范围模式）")
	}
	if input.EndLine > 0 && input.StartLine <= 0 {
		return Result{}, fmt.Errorf("end_line 需要配合 start_line 使用")
	}

	path := ResolveWorkspacePath(tctx.SessionDir, tctx.ProjectDir, input.Path)
	if err := GuardWritablePath(tctx.SessionDir, tctx.ProjectDir, path); err != nil {
		return Result{}, err
	}

	content, err := readFile(path)
	if err != nil {
		return Result{}, err
	}

	var newContent string
	var output string
	applied := false
	hasLineRange := input.StartLine > 0

	// Priority: old_string / regex first; fall back to line range when provided.
	if input.OldString != "" {
		if input.UseRegex {
			newContent, err = replaceByRegex(content, input.OldString, input.NewString)
			if err == nil {
				output = "已替换正则匹配到的内容。"
				applied = true
			} else if !hasLineRange {
				return Result{}, err
			}
		} else {
			match, strategiesTried, ok := fuzzyFind(content, input.OldString)
			if ok {
				matchedText := content[match.Start:match.End]
				count := strings.Count(content, matchedText)
				if count == 1 {
					newContent = content[:match.Start] + input.NewString + content[match.End:]
					if match.Strategy != "" {
						output = fmt.Sprintf("已替换（通过 %q 模式匹配成功）。", match.Strategy)
					} else {
						output = "已替换。"
					}
					applied = true
				} else if !hasLineRange {
					return Result{}, fmt.Errorf("匹配到的文本在文件中出现了 %d 次——编辑需要唯一匹配。请提供更长的上下文或使用行范围模式（start_line）", count)
				}
			} else if !hasLineRange {
				return Result{}, buildNotFoundError(path, input.OldString, content, strategiesTried)
			}
		}
	}

	if !applied && hasLineRange {
		newContent, err = replaceByLineRange(content, input.StartLine, input.EndLine, input.NewString)
		if err != nil {
			return Result{}, err
		}
		if input.OldString != "" {
			output = fmt.Sprintf("old_string 未唯一匹配，已回退并替换第 %d-%d 行。", input.StartLine, maxLine(input.StartLine, input.EndLine))
		} else {
			output = fmt.Sprintf("已替换第 %d-%d 行。", input.StartLine, maxLine(input.StartLine, input.EndLine))
		}
		applied = true
	}

	if !applied {
		return Result{}, fmt.Errorf("未能完成替换")
	}

	if err := writeFile(path, newContent); err != nil {
		return Result{}, err
	}

	SyncCallGraphAfterWrite(tctx, path)

	return Result{Title: input.Path, Output: output}, nil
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

// ---------------------------------------------------------------------------
// 正则模式
// ---------------------------------------------------------------------------

func replaceByRegex(content, pattern, replacement string) (string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("无效的正则表达式: %w", err)
	}

	allMatches := re.FindAllStringIndex(content, -1)
	if len(allMatches) == 0 {
		return "", fmt.Errorf("正则表达式未匹配到任何内容")
	}
	if len(allMatches) > 1 {
		return "", fmt.Errorf("正则表达式匹配到 %d 处内容——编辑需要唯一匹配。请优化正则使其更精确", len(allMatches))
	}

	loc := allMatches[0]
	return content[:loc[0]] + replacement + content[loc[1]:], nil
}

// ---------------------------------------------------------------------------
// 模糊匹配
// ---------------------------------------------------------------------------

// fuzzyFind tries exact match first, then a cascade of normalization strategies.
// It returns the match range in the original haystack, the list of strategies
// tried (for diagnostics), and whether a match was found.
func fuzzyFind(haystack, needle string) (matchResult, []string, bool) {
	tried := make([]string, 0, 8)

	// 1. Exact match (fast path — no normalization)
	if idx := strings.Index(haystack, needle); idx >= 0 {
		return matchResult{Start: idx, End: idx + len(needle)}, tried, true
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
			return matchResult{Start: start, End: end, Strategy: "strip-line-numbers"}, tried, true
		}
		// Combine with leading-ws-per-line on the stripped needle.
		lwHay := trimLeadingSpacePerLine(normHaystack)
		lwNeedle := trimLeadingSpacePerLine(strippedNeedle)
		if idx := strings.Index(lwHay, lwNeedle); idx >= 0 {
			tried = append(tried, "strip-line-numbers+leading-ws-per-line")
			normIdx := mapLeadingTrimmedToNorm(normHaystack, lwHay, idx)
			normEnd := mapLeadingTrimmedToNorm(normHaystack, lwHay, idx+len(lwNeedle))
			start, end := mapRange(haystack, normHaystack, normIdx, normEnd)
			return matchResult{Start: start, End: end, Strategy: "strip-line-numbers+leading-ws-per-line"}, tried, true
		}
	}

	// 2. CRLF → LF normalization (only if different from exact)
	if crlfNormalized {
		tried = append(tried, "crlf-normalized")
		if idx := strings.Index(normHaystack, normNeedle); idx >= 0 {
			start, end := mapRange(haystack, normHaystack, idx, idx+len(normNeedle))
			return matchResult{Start: start, End: end, Strategy: "crlf-normalized"}, tried, true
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
			return matchResult{Start: start, End: end, Strategy: "trailing-ws"}, tried, true
		}
	}

	// 4. Trim leading / trailing whitespace of the entire needle
	trimmedNeedle := strings.TrimSpace(normNeedle)
	if trimmedNeedle != normNeedle {
		tried = append(tried, "leading-ws")
		if idx := strings.Index(normHaystack, trimmedNeedle); idx >= 0 {
			start, end := mapRange(haystack, normHaystack, idx, idx+len(trimmedNeedle))
			return matchResult{Start: start, End: end, Strategy: "leading-ws"}, tried, true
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
			return matchResult{Start: start, End: end, Strategy: "leading-ws-per-line"}, tried, true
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
			return matchResult{Start: start, End: end, Strategy: "tab-normalized"}, tried, true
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
			return matchResult{Start: start, End: end, Strategy: "trailing+leading-ws-per-line"}, tried, true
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
			return matchResult{Start: start, End: end, Strategy: "full-normalization"}, tried, true
		}
	}

	return matchResult{}, tried, false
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
