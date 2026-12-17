package tool

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTool_NegativeOffsetDoesNotPanic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "foo.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": "foo.go", "offset": -1})
	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("expected a clean result (or validation error), got panic-recovered error: %v", err)
	}
	if result.Output == "" {
		t.Fatal("expected non-empty output when offset is clamped to 0")
	}
}

func TestReadTool_StringLineNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "foo.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Models often quote numbers or emit float literals despite the schema;
	// both must parse as line numbers instead of failing the whole call.
	for _, args := range []map[string]any{
		{"path": "foo.go", "offset": "1", "limit": "1"},
		{"path": "foo.go", "offset": 1.0, "limit": 1e0},
		{"path": "foo.go", "offset": "1", "limit": 1},
		{"path": "foo.go", "offset": 1, "limit": "1"},
	} {
		raw, _ := json.Marshal(args)
		result, err := ReadTool{}.Execute(context.Background(), raw, Context{SessionDir: dir})
		if err != nil {
			t.Fatalf("args %v: unexpected error: %v", args, err)
		}
		if !strings.Contains(result.Output, "line2") {
			t.Fatalf("args %v: expected line2 in output, got %q", args, result.Output)
		}
		if strings.Contains(result.Output, "line1") {
			t.Fatalf("args %v: offset=1 should skip line1, got %q", args, result.Output)
		}
	}
}

func TestReadTool_StringMaxDepth(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "x.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": ".", "max_depth": "1"})
	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("string max_depth should be accepted: %v", err)
	}
	if strings.Contains(result.Output, "x.txt") {
		t.Fatalf("max_depth=1 should not descend into sub/, got %q", result.Output)
	}
}

func TestReadTool_RejectsNonNumericLineNumbers(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"path": ".", "limit": "abc"})
	read := ReadTool{}
	if _, err := read.Execute(context.Background(), args, Context{SessionDir: dir}); err == nil {
		t.Fatal("expected an error for a non-numeric limit")
	}
}

// 多仓工作区：模型漏写子目录前缀时 read 仍能命中，并在输出中披露解析结果。
func TestReadTool_SubdirFallbackDisclosed(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "source", "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "source", "internal", "foo.go"), []byte("package internal\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": "internal/foo.go"})
	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: root})
	if err != nil {
		t.Fatalf("expected subdir fallback to resolve, got: %v", err)
	}
	if !strings.Contains(result.Output, "package internal") {
		t.Fatalf("expected file content, got %q", result.Output)
	}
	if !strings.Contains(result.Output, "[路径提示]") || !strings.Contains(result.Output, "source") {
		t.Fatalf("expected path note about subdir, got %q", result.Output)
	}
}

// 文件确实不存在时，错误信息里要带上子目录说明，帮模型自行纠正路径。
func TestReadTool_NotFoundHintListsSubdirs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "source"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": "nope/missing.go"})
	_, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: root})
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	msg := err.Error()
	if !strings.Contains(msg, "source/") || !strings.Contains(msg, "子目录前缀") {
		t.Fatalf("error should disclose subdirs, got %q", msg)
	}
}

// readImageFixture 生成一张不透明噪声 PNG（不可压缩，便于断言压缩效果）。
func readImageFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(11))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = uint8(rng.Intn(256))
		img.Pix[i+1] = uint8(rng.Intn(256))
		img.Pix[i+2] = uint8(rng.Intn(256))
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// 模型支持视觉：read 图片返回压缩后的 Result.Image 附件 + 元信息说明，而不是二进制乱码。
func TestReadTool_ImageReturnsCompressedAttachment(t *testing.T) {
	dir := t.TempDir()
	raw := readImageFixture(t, 2000, 1000)
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"path": "shot.png"})
	res, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir, ModelSupportsImages: true})
	if err != nil {
		t.Fatalf("读取图片不应报错: %v", err)
	}
	if res.Image == nil {
		t.Fatal("支持视觉的模型应收到图片附件 Result.Image")
	}
	if res.Image.MediaType != "image/jpeg" {
		t.Fatalf("不透明大图应压缩为 image/jpeg, got %s", res.Image.MediaType)
	}
	sent, err := base64.StdEncoding.DecodeString(res.Image.Data)
	if err != nil {
		t.Fatalf("附件 base64 非法: %v", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(sent))
	if err != nil {
		t.Fatalf("附件应为合法图片: %v", err)
	}
	if cfg.Width != 1568 || cfg.Height != 784 {
		t.Fatalf("压缩后尺寸 = %dx%d, want 1568x784", cfg.Width, cfg.Height)
	}
	if len(sent) >= len(raw) {
		t.Fatalf("图片应被压缩: %d -> %d", len(raw), len(sent))
	}
	if !strings.Contains(res.Output, "shot.png") || !strings.Contains(res.Output, "图片") {
		t.Fatalf("输出应说明图片元信息, got %q", res.Output)
	}
	if strings.ContainsAny(res.Output, "\x00") {
		t.Fatal("输出不应包含二进制乱码")
	}
}

// 模型不支持视觉：不打附件、不输出乱码，返回可读说明。
func TestReadTool_ImageWithoutVisionExplains(t *testing.T) {
	dir := t.TempDir()
	raw := readImageFixture(t, 64, 32)
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"path": "shot.png"})
	res, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("读取图片不应报错: %v", err)
	}
	if res.Image != nil {
		t.Fatal("不支持视觉的模型不应返回图片附件")
	}
	if !strings.Contains(res.Output, "不支持图片输入") {
		t.Fatalf("应说明模型不支持图片输入, got %q", res.Output)
	}
	if !strings.Contains(res.Output, "64x32") {
		t.Fatalf("应给出图片尺寸信息, got %q", res.Output)
	}
}

// 损坏的图片数据应报错而非把二进制当文本吐给模型。
func TestReadTool_ImageCorruptErrors(t *testing.T) {
	dir := t.TempDir()
	bad := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0xFF}, 16)...)
	if err := os.WriteFile(filepath.Join(dir, "bad.jpg"), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{"path": "bad.jpg"})
	if _, err := (ReadTool{}).Execute(context.Background(), args, Context{SessionDir: dir, ModelSupportsImages: true}); err == nil {
		t.Fatal("损坏图片应返回错误")
	}
}
