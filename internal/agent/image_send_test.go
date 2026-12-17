package agent

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"math/rand"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// agentNoisePNG 生成不透明噪声 PNG（不可压缩）。
func agentNoisePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(5))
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

// 发送出口兜底压缩：历史/遗漏入口未压缩的大图在发送前被缩放重编码。
func TestCompressMessageImages_CompressesAll(t *testing.T) {
	raw := agentNoisePNG(t, 2000, 1000)
	b64 := base64.StdEncoding.EncodeToString(raw)
	msgs := []provider.ModelMessage{
		{Role: "user", Images: []provider.MessageImage{{MediaType: "image/png", Data: b64}}},
		{Role: "tool", ToolCallID: "call_1", Images: []provider.MessageImage{{MediaType: "image/png", Data: b64}}},
		{Role: "assistant"},
	}
	out := compressMessageImages(msgs)
	// 入参不应被修改。
	if msgs[0].Images[0].MediaType != "image/png" || msgs[0].Images[0].Data != b64 {
		t.Fatal("不得修改入参消息")
	}
	for _, i := range []int{0, 1} {
		img := out[i].Images[0]
		if img.MediaType != "image/jpeg" {
			t.Fatalf("消息 %d 图片应压缩为 image/jpeg, got %s", i, img.MediaType)
		}
		if img.Data == b64 {
			t.Fatalf("消息 %d 图片应被压缩", i)
		}
		decoded, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			t.Fatalf("消息 %d base64 非法: %v", i, err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(decoded))
		if err != nil {
			t.Fatalf("消息 %d 应为合法图片: %v", i, err)
		}
		if cfg.Width != 1568 || cfg.Height != 784 {
			t.Fatalf("消息 %d 压缩后尺寸 = %dx%d, want 1568x784", i, cfg.Width, cfg.Height)
		}
	}
	if len(out) != len(msgs) {
		t.Fatalf("消息数应不变: %d vs %d", len(out), len(msgs))
	}
}

// 无图片消息原样返回（零拷贝路径）。
func TestCompressMessageImages_NoImagesPassthrough(t *testing.T) {
	msgs := []provider.ModelMessage{{Role: "user"}}
	out := compressMessageImages(msgs)
	if len(out) != 1 {
		t.Fatal("应原样返回")
	}
}
