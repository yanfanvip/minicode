package tool

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/imageutil"
)

type ReadTool struct{}

func (ReadTool) ID() string { return "read" }
func (ReadTool) Description() string {
	return "读取文件内容（支持 offset/limit 分页），或列出目录树（默认 max_depth=3）。图片文件会以压缩后的图片附件随结果发送给支持视觉的模型（无需再调用 bash 查看图片）；模型不支持视觉时返回文字说明。"
}
func (ReadTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "文件或目录路径（相对路径基于工作目录；省略子目录前缀时会自动纠正并提示）"},
			"max_depth": {
				"type": "integer",
				"description": "当路径是目录时，展开的最大深度（默认 3）。设为 0 表示无限制。"
			},
			"offset": {"type": "number", "description": "开始读取的行偏移量"},
			"limit": {"type": "number", "description": "要读取的最大行数（文件默认 70）"}
		},
		"required": ["path"]
	}`)
}

func (ReadTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path     string   `json:"path"`
		MaxDepth *flexInt `json:"max_depth"`
		Offset   flexInt  `json:"offset"`
		Limit    flexInt  `json:"limit"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	path, note := ResolveWorkspacePathRelaxed(tctx.SessionDir, tctx.ProjectDir, input.Path)

	info, err := os.Stat(path)
	if err != nil {
		return Result{}, fmt.Errorf("stat %s (resolved from %s): %w%s", path, input.Path, err, pathErrorHint(tctx.SessionDir, tctx.ProjectDir, path))
	}

	if info.IsDir() {
		maxDepth := defaultFilesystemTreeMaxDepth
		if input.MaxDepth != nil {
			maxDepth = resolveProjectTreeMaxDepth((*int)(input.MaxDepth))
		}
		out, err := formatFilesystemTree(path, maxDepth)
		if err != nil {
			return Result{}, fmt.Errorf("list dir: %w", err)
		}
		return Result{
			Title:  filepath.Base(path) + "/",
			Output: LimitToolOutputForTool("read", prependPathNote(note, out)),
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("read file: %w", err)
	}

	// 图片文件：二进制按文本读会乱码，改为随结果发送压缩后的图片附件
	// （模型支持视觉时），让模型真正看到图片；不支持视觉时给出文字说明。
	if mt := imageutil.MediaType(data); mt != "" {
		return readImageFile(path, data, mt, note, tctx)
	}

	lines := strings.Split(string(data), "\n")
	start := int(input.Offset)
	if start < 0 {
		start = 0
	}
	if start > len(lines) {
		start = len(lines)
	}
	limit := int(input.Limit)
	if limit <= 0 {
		limit = DefaultReadFileLineLimit
	}
	end := len(lines)
	if start+limit < end {
		end = start + limit
	}

	// Add line numbers
	var numbered []string
	for i := start; i < end; i++ {
		numbered = append(numbered, fmt.Sprintf("%6d\t%s", i+1, lines[i]))
	}
	out := strings.Join(numbered, "\n")
	if end < len(lines) {
		out += fmt.Sprintf("\n\n[%d more lines — use offset=%d to continue]", len(lines)-end, end)
	}

	return Result{
		Title:  filepath.Base(path),
		Output: LimitToolOutputForTool("read", prependPathNote(note, out)),
	}, nil
}

// maxReadImageBytes 可读取/发送的图片文件大小上限（防超大文件拖垮内存与请求体）。
const maxReadImageBytes = 20 << 20

// readImageFile 处理 read 命中图片文件：模型支持视觉时把压缩后的图片作为
// Result.Image 返回（由 agent 随工具结果发送给模型），文本只给元信息与提示；
// 模型不支持视觉时返回可读的文字说明，不再把二进制当文本输出乱码。
func readImageFile(path string, data []byte, mt, note string, tctx Context) (Result, error) {
	name := filepath.Base(path)
	if len(data) > maxReadImageBytes {
		return Result{}, fmt.Errorf("图片 %s 过大（%d 字节 > %d 字节上限），无法直接读取发送", name, len(data), maxReadImageBytes)
	}
	w, h := 0, 0
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return Result{}, fmt.Errorf("图片 %s（%s）无法解码：%v", name, mt, err)
	} else {
		w, h = cfg.Width, cfg.Height
	}

	info := fmt.Sprintf("图片文件 %s：%s，%dx%d，原始大小 %d 字节", name, mt, w, h, len(data))
	if !tctx.ModelSupportsImages {
		out := info + "。\n当前模型不支持图片输入（vision），无法查看图片内容。" +
			"请勿用 read 读取图片；可改用 bash（如 file/identify/ocr 等工具）获取信息，或请用户用支持视觉的模型处理该图片。"
		return Result{
			Title:  name,
			Output: prependPathNote(note, out),
		}, nil
	}

	b64 := base64.StdEncoding.EncodeToString(data)
	sentB64, sentMT := imageutil.CompressBase64(b64, mt)
	sentSize := base64.StdEncoding.DecodedLen(len(sentB64))
	out := info + fmt.Sprintf("。已压缩为 %s（约 %d 字节）并作为图片附件随本结果发送，请直接查看图片内容，无需再调用 read 读取该文件。", sentMT, sentSize)
	return Result{
		Title:  name,
		Output: prependPathNote(note, out),
		Image: &ResultImage{
			MediaType: sentMT,
			Data:      sentB64,
		},
	}, nil
}
