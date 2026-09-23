package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// grepBinaryProbeSize 是读取文件头用于二进制检测的字节数（与 grep 的 BUFSIZ 相当）。
const grepBinaryProbeSize = 8192

type GrepTool struct{}

func (GrepTool) ID() string          { return "grep" }
func (GrepTool) Description() string { return "正则搜索文件内容（可按文件 glob 过滤）" }
func (GrepTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "要搜索的正则表达式模式"},
			"path": {"type": "string", "description": "要搜索的目录或文件"},
			"include": {"type": "string", "description": "要包含的文件 glob（例如 *.go）"}
		},
		"required": ["pattern"]
	}`)
}

func (GrepTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Include string `json:"include"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	re, err := regexp.Compile(input.Pattern)
	if err != nil {
		return Result{}, fmt.Errorf("compile pattern: %w", err)
	}

	searchDir := tctx.SessionDir
	if input.Path != "" {
		if filepath.IsAbs(input.Path) {
			// Absolute paths are an intentional escape hatch (matches read.go).
			searchDir = input.Path
		} else {
			searchDir = filepath.Join(tctx.SessionDir, input.Path)
			// A relative path is expected to stay within the sandbox; reject
			// one that escapes via ".." (e.g. "../../etc") instead of
			// silently searching (and matching) outside SessionDir.
			if !underDir(filepath.Clean(searchDir), filepath.Clean(tctx.SessionDir)) {
				return Result{}, fmt.Errorf("path 超出会话目录范围: %s", input.Path)
			}
		}
	}

	includePattern := input.Include
	if includePattern == "" {
		includePattern = "*"
	}

	var results []string
	filepath.Walk(searchDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			// Skip hidden dirs and common non-source dirs
			name := info.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}

		matched, _ := filepath.Match(includePattern, info.Name())
		if !matched && includePattern != "*" {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()

		// 二进制文件检测：读取文件头，若含 NUL 字节则视为二进制并跳过
		// （等价于 grep -I / --binary-files=without-match）。
		head := make([]byte, grepBinaryProbeSize)
		n, _ := f.Read(head)
		if bytes.IndexByte(head[:n], 0) >= 0 {
			return nil
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil
		}

		rel, _ := filepath.Rel(searchDir, path)
		scanner := bufio.NewScanner(f)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			if re.MatchString(scanner.Text()) {
				results = append(results, fmt.Sprintf("%s:%d: %s", rel, lineNum, scanner.Text()))
				if len(results) >= GrepMaxMatches {
					results = append(results, "... (已截断，匹配过多)")
					return fmt.Errorf("max results")
				}
			}
		}
		return nil
	})

	if len(results) == 0 {
		return Result{
			Title:  input.Pattern,
			Output: "未找到匹配项",
		}, nil
	}

	return Result{
		Title:  fmt.Sprintf("%s（%d 个匹配）", input.Pattern, len(results)),
		Output: LimitToolOutputForTool("grep", strings.Join(results, "\n")),
	}, nil
}
