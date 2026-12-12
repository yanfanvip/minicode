package agent

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// pngBase64 builds a base64 PNG of the given size (solid color compresses
// well, so payload length says nothing about pixel count).
func pngBase64(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestDecodeImageSize(t *testing.T) {
	data := pngBase64(t, 64, 32)
	w, h := decodeImageSize(data)
	if w != 64 || h != 32 {
		t.Fatalf("decodeImageSize = %dx%d, want 64x32", w, h)
	}
	if w, h := decodeImageSize(""); w != 0 || h != 0 {
		t.Fatalf("empty data must decode to 0x0, got %dx%d", w, h)
	}
	if w, h := decodeImageSize("not-an-image"); w != 0 || h != 0 {
		t.Fatalf("garbage must decode to 0x0, got %dx%d", w, h)
	}
}

func TestEstimateImageTokens(t *testing.T) {
	const w, h = 100, 50
	want := estimateImageBaseTokens + (w*h+estimateImagePixelsPerTok-1)/estimateImagePixelsPerTok
	if got := estimateImageTokens(pngBase64(t, w, h)); got != want {
		t.Fatalf("estimateImageTokens = %d, want %d", got, want)
	}
	// Unparseable payloads fall back to a conservative constant — never to
	// the payload length.
	if got := estimateImageTokens(strings.Repeat("A", 3*1024*1024)); got != estimateImageBaseTokens+estimateImageFallback {
		t.Fatalf("garbage estimate = %d, want %d", got, estimateImageBaseTokens+estimateImageFallback)
	}
}

// TestEstimateMessageTokens_ImagesNotByteScaled is the regression for the
// "compaction fires every step but reclaims nothing" incident: image payloads
// were estimated as len(base64)/4, scoring a screenshot at hundreds of
// thousands of tokens. Padding the base64 must not change the estimate, and
// the total must stay in the vision-token ballpark.
func TestEstimateMessageTokens_ImagesNotByteScaled(t *testing.T) {
	data := pngBase64(t, 256, 256)
	padded := data + strings.Repeat("A", 3*1024*1024)

	m := providerMessageWithImage(data)
	got := estimateMessageTokens(m)
	if got > 5000 {
		t.Fatalf("image message estimated %d tokens, want vision ballpark (<5000)", got)
	}

	mPad := providerMessageWithImage(padded)
	if gotPad := estimateMessageTokens(mPad); gotPad != got {
		t.Fatalf("estimate changed with base64 padding: %d vs %d", gotPad, got)
	}
}

func providerMessageWithImage(base64Data string) provider.ModelMessage {
	var msg provider.ModelMessage
	msg.Role = "user"
	msg.Images = []provider.MessageImage{{MediaType: "image/png", Data: base64Data}}
	return msg
}

func TestDropStaleImages_ProtectsRecentUserTurns(t *testing.T) {
	img := pngBase64(t, 8, 8)
	content, _ := json.Marshal("看看这张图")
	msgs := []provider.ModelMessage{
		{Role: "user", Content: content, Images: []provider.MessageImage{{MediaType: "image/png", Data: img}}}, // 0: old turn
		{Role: "assistant", Content: jsonText("收到")},
		{Role: "user", Content: content, Images: []provider.MessageImage{{MediaType: "image/png", Data: img}}}, // 2: old turn
		{Role: "assistant", Content: jsonText("收到")},
		{Role: "user", Content: content, Images: []provider.MessageImage{{MediaType: "image/png", Data: img}}}, // 4: recent turn (protected)
		{Role: "assistant", Content: jsonText("收到")},
		{Role: "user", Content: content, Images: []provider.MessageImage{{MediaType: "image/png", Data: img}}}, // 6: newest turn (protected)
	}

	out := dropStaleImages(msgs, 2, nil)
	if len(out) != len(msgs) {
		t.Fatalf("message count changed: %d", len(out))
	}
	for _, i := range []int{4, 6} {
		if len(out[i].Images) != 1 {
			t.Fatalf("msg %d images dropped but must be protected", i)
		}
	}
	for _, i := range []int{0, 2} {
		if len(out[i].Images) != 0 {
			t.Fatalf("msg %d stale images not dropped", i)
		}
		var text string
		if err := json.Unmarshal(out[i].Content, &text); err != nil {
			t.Fatalf("msg %d content invalid: %v", i, err)
		}
		if !strings.Contains(text, "历史图片已省略") || !strings.Contains(text, "看看这张图") {
			t.Fatalf("msg %d placeholder/original text missing: %q", i, text)
		}
	}
	// Assistant messages must stay untouched.
	if out[1].Content == nil || len(out[1].Images) != 0 {
		t.Fatalf("assistant msg mutated")
	}
}

func TestDropStaleImages_EmptyContentGetsPlaceholderOnly(t *testing.T) {
	img := pngBase64(t, 4, 4)
	msgs := []provider.ModelMessage{
		{Role: "user", Images: []provider.MessageImage{{MediaType: "image/png", Data: img}}},
		{Role: "user", Content: jsonText("最新问题"), Images: []provider.MessageImage{{MediaType: "image/png", Data: img}}},
	}
	out := dropStaleImages(msgs, 1, nil)
	if len(out[0].Images) != 0 {
		t.Fatal("stale image must be dropped")
	}
	var text string
	if err := json.Unmarshal(out[0].Content, &text); err != nil {
		t.Fatalf("placeholder content invalid: %v", err)
	}
	if !strings.HasPrefix(text, "[历史图片已省略") {
		t.Fatalf("placeholder text = %q", text)
	}
	if len(out[1].Images) != 1 {
		t.Fatal("newest turn image must be protected")
	}
}

func jsonText(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}
