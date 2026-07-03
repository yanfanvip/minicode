package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type EditTool struct{}

func (EditTool) ID() string          { return "edit" }
func (EditTool) Description() string { return "对文件进行搜索并替换编辑" }
func (EditTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "要编辑的文件路径"},
			"old_string": {"type": "string", "description": "要查找的文本"},
			"new_string": {"type": "string", "description": "替换后的文本"}
		},
		"required": ["path", "old_string", "new_string"]
	}`)
}

func (EditTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path      string `json:"path"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	path := ResolveSessionPath(tctx.SessionDir, input.Path)
	if err := GuardWritablePath(tctx.SessionDir, tctx.ProjectDir, path); err != nil {
		return Result{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("read file: %w", err)
	}

	content := string(data)

	match, ok := fuzzyFind(content, input.OldString)
	if !ok {
		return Result{}, fmt.Errorf("old_string not found in %s", path)
	}

	// Count occurrences of the matched span in the original content.
	count := strings.Count(content, content[match.Start:match.End])
	if count > 1 {
		return Result{}, fmt.Errorf("old_string appears %d times in %s — edit requires a unique match", count, path)
	}

	newContent := content[:match.Start] + input.NewString + content[match.End:]
	if err := os.WriteFile(path, []byte(newContent), 0o644); err != nil {
		return Result{}, fmt.Errorf("write file: %w", err)
	}

	SyncCallGraphAfterWrite(tctx, path)

	output := fmt.Sprintf("已编辑 %s（替换了 1 处）", path)
	if match.Strategy != "" {
		output += fmt.Sprintf("（通过 %s 匹配）", match.Strategy)
	}

	return Result{
		Title:  filepath.Base(path),
		Output: output,
	}, nil
}

// matchResult describes a successful fuzzy match.
type matchResult struct {
	// Start, End are byte offsets into the original (un-normalized) haystack.
	Start, End int
	// Strategy is a human-readable label for how the match was found;
	// empty string means exact match.
	Strategy string
}

// fuzzyFind tries to locate needle in haystack using progressively relaxed
// matching strategies. It returns the byte range in the original haystack
// that should be replaced.
//
// Strategies (tried in order):
//  1. Exact match
//  2. Normalize CRLF → LF
//  3. Trim trailing whitespace on each line
//  4. Trim leading/trailing whitespace of the entire needle
//  5. Trim leading whitespace per line (ignore indentation differences)
//  6. Normalize tabs ↔ spaces (4-space tab width)
func fuzzyFind(haystack, needle string) (matchResult, bool) {
	// 1. Exact match
	if idx := strings.Index(haystack, needle); idx >= 0 {
		return matchResult{Start: idx, End: idx + len(needle)}, true
	}

	// 2. Normalize CRLF → LF
	normHaystack := strings.ReplaceAll(haystack, "\r\n", "\n")
	normNeedle := strings.ReplaceAll(needle, "\r\n", "\n")
	if normHaystack != haystack || normNeedle != needle {
		if idx := strings.Index(normHaystack, normNeedle); idx >= 0 {
			start, end := mapNormToOrig(haystack, idx, len(normNeedle))
			return matchResult{Start: start, End: end, Strategy: "CRLF normalization"}, true
		}
	}

	// 3. Trim trailing whitespace on each line
	trimHaystack := trimLinesTrailingSpace(normHaystack)
	trimNeedle := trimLinesTrailingSpace(normNeedle)
	if trimHaystack != normHaystack || trimNeedle != normNeedle {
		if idx := strings.Index(trimHaystack, trimNeedle); idx >= 0 {
			// Map trimmed position back to normalized, then to original
			normIdx := mapTrimmedToNorm(normHaystack, trimHaystack, idx)
			normEnd := mapTrimmedToNorm(normHaystack, trimHaystack, idx+len(trimNeedle))
			start, end := mapNormToOrig(haystack, normIdx, normEnd-normIdx)
			return matchResult{Start: start, End: end, Strategy: "line trailing whitespace trimmed"}, true
		}
	}

	// 4. Trim leading/trailing whitespace of entire needle
	finalNeedle := strings.TrimSpace(trimNeedle)
	if finalNeedle != trimNeedle {
		if idx := strings.Index(trimHaystack, finalNeedle); idx >= 0 {
			normIdx := mapTrimmedToNorm(normHaystack, trimHaystack, idx)
			normEnd := mapTrimmedToNorm(normHaystack, trimHaystack, idx+len(finalNeedle))
			start, end := mapNormToOrig(haystack, normIdx, normEnd-normIdx)
			return matchResult{Start: start, End: end, Strategy: "whitespace trimmed"}, true
		}
	}

	// 5. Trim leading whitespace per line (ignore indentation differences)
	//    Applied on CRLF-normalized string (independent of strategies 3-4)
	lwHaystack := trimLinesLeadingSpace(normHaystack)
	lwNeedle := trimLinesLeadingSpace(normNeedle)
	if lwHaystack != normHaystack || lwNeedle != normNeedle {
		if idx := strings.Index(lwHaystack, lwNeedle); idx >= 0 {
			normIdx := mapLeadingTrimmedToNorm(normHaystack, lwHaystack, idx)
			normEnd := mapLeadingTrimmedToNorm(normHaystack, lwHaystack, idx+len(lwNeedle))
			start, end := mapNormToOrig(haystack, normIdx, normEnd-normIdx)
			return matchResult{Start: start, End: end, Strategy: "leading whitespace trimmed per line"}, true
		}
	}

	// 6. Normalize tabs ↔ spaces (4-space tab width)
	//    Applied on leading-whitespace-trimmed string
	tabHaystack := normalizeTabs(lwHaystack)
	tabNeedle := normalizeTabs(lwNeedle)
	if tabHaystack != lwHaystack || tabNeedle != lwNeedle {
		if idx := strings.Index(tabHaystack, tabNeedle); idx >= 0 {
			lwIdx := mapTabNormalizedToTrimmed(lwHaystack, tabHaystack, idx)
			lwEnd := mapTabNormalizedToTrimmed(lwHaystack, tabHaystack, idx+len(tabNeedle))
			normIdx := mapLeadingTrimmedToNorm(normHaystack, lwHaystack, lwIdx)
			normEnd := mapLeadingTrimmedToNorm(normHaystack, lwHaystack, lwEnd)
			start, end := mapNormToOrig(haystack, normIdx, normEnd-normIdx)
			return matchResult{Start: start, End: end, Strategy: "tabs normalized to spaces"}, true
		}
	}

	return matchResult{}, false
}

// trimLinesTrailingSpace trims trailing whitespace (spaces/tabs) from each line.
func trimLinesTrailingSpace(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.Join(lines, "\n")
}

// trimLinesLeadingSpace trims leading whitespace (spaces/tabs) from each line.
func trimLinesLeadingSpace(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimLeft(line, " \t")
	}
	return strings.Join(lines, "\n")
}

// normalizeTabs replaces tabs with spaces (4-space tab width).
func normalizeTabs(s string) string {
	return strings.ReplaceAll(s, "\t", "    ")
}

// trimLeadingTrailingBlankLines removes leading and trailing blank lines (only \n) from a string.
func trimLeadingTrailingBlankLines(s string) string {
	// Trim leading blank lines
	for len(s) > 0 && s[0] == '\n' {
		s = s[1:]
	}
	// Trim trailing blank lines
	for len(s) > 0 && s[len(s)-1] == '\n' {
		s = s[:len(s)-1]
	}
	return s
}

// mapLeadingTrimmedToNorm maps a byte position in the leading-whitespace-trimmed
// string back to the corresponding position in the pre-trimmed (norm) string.
// Leading whitespace (spaces/tabs) is removed from each line, so we account for
// the removed bytes by adding back the leading whitespace length.
func mapLeadingTrimmedToNorm(norm, trimmed string, trimmedPos int) int {
	normLines := strings.Split(norm, "\n")
	trimmedLines := strings.Split(trimmed, "\n")

	normPos := 0
	trimmedConsumed := 0

	for i := 0; i < len(normLines) && i < len(trimmedLines); i++ {
		normLineLen := len(normLines[i])
		trimmedLineLen := len(trimmedLines[i])

		if trimmedConsumed+trimmedLineLen >= trimmedPos {
			offset := trimmedPos - trimmedConsumed
			// Compute how many leading whitespace bytes were removed
			leadingLen := normLineLen - trimmedLineLen
			if offset >= trimmedLineLen {
				return normPos + normLineLen
			}
			return normPos + leadingLen + offset
		}

		normPos += normLineLen + 1
		trimmedConsumed += trimmedLineLen + 1
	}

	return normPos + (trimmedPos - trimmedConsumed)
}

// mapTabNormalizedToTrimmed maps a position in the tab-normalized string back
// to the corresponding position in the pre-tab-normalized string.
// Since tabs are replaced with exactly 4 spaces, each tab in the original maps
// to 4 characters in the normalized version.
func mapTabNormalizedToTrimmed(lead, tabNorm string, tabPos int) int {
	leadPos := 0
	tabConsumed := 0

	for leadPos < len(lead) && tabConsumed < tabPos {
		if lead[leadPos] == '\t' {
			tabLen := 4 // each tab becomes 4 spaces
			if tabConsumed+tabLen > tabPos {
				return leadPos + (tabPos - tabConsumed)
			}
			tabConsumed += tabLen
			leadPos++
		} else {
			tabConsumed++
			leadPos++
		}
	}

	return leadPos
}

// mapNormToOrig maps a position+length in the CRLF-normalized haystack back
// to the byte range in the original haystack. The normalization only removes
// \r from \r\n sequences, so each normalized byte maps 1:1 to an original byte,
// except that a \r\n pair in the original becomes a single \n in the normalized
// version. We walk the original, counting how many bytes we've consumed.
func mapNormToOrig(orig string, normStart, normLen int) (start, end int) {
	origPos := 0
	normPos := 0

	// Find start
	for origPos < len(orig) && normPos < normStart {
		if origPos+1 < len(orig) && orig[origPos] == '\r' && orig[origPos+1] == '\n' {
			origPos += 2
		} else {
			origPos++
		}
		normPos++
	}
	start = origPos

	// Find end
	normEnd := normStart + normLen
	for origPos < len(orig) && normPos < normEnd {
		if origPos+1 < len(orig) && orig[origPos] == '\r' && orig[origPos+1] == '\n' {
			origPos += 2
		} else {
			origPos++
		}
		normPos++
	}
	end = origPos

	return start, end
}

// mapTrimmedToNorm maps a byte position in the line-trimmed string back to
// the corresponding position in the pre-trimmed (normHaystack) string.
// Trailing whitespace is removed from each line, so we need to account for
// the removed bytes.
func mapTrimmedToNorm(norm, trimmed string, trimmedPos int) int {
	normLines := strings.Split(norm, "\n")
	trimmedLines := strings.Split(trimmed, "\n")

	normPos := 0
	trimmedConsumed := 0

	for i := 0; i < len(normLines) && i < len(trimmedLines); i++ {
		normLineLen := len(normLines[i])
		trimmedLineLen := len(trimmedLines[i])

		if trimmedConsumed+trimmedLineLen >= trimmedPos {
			// Position falls within this line's content (or at its end)
			offset := trimmedPos - trimmedConsumed
			if offset >= trimmedLineLen {
				// At or past end of trimmed line → map to end of norm line
				// (includes any trailing whitespace that was trimmed away)
				return normPos + normLineLen
			}
			return normPos + offset
		}

		// Move past this line's content and the trailing \n
		normPos += normLineLen + 1
		trimmedConsumed += trimmedLineLen + 1
	}

	// Position beyond known lines — return as-is relative to normPos
	return normPos + (trimmedPos - trimmedConsumed)
}
