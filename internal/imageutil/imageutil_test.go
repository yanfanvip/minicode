package imageutil

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
)

// opaquePNG 生成一张不透明 PNG（长宽给定，渐变色）。
func opaquePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// noiseImage 生成一张随机噪声图（不可压缩，接近真实照片复杂度）。
func noiseImage(t *testing.T, w, h int) image.Image {
	t.Helper()
	rng := rand.New(rand.NewSource(42))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = uint8(rng.Intn(256))
		img.Pix[i+1] = uint8(rng.Intn(256))
		img.Pix[i+2] = uint8(rng.Intn(256))
		img.Pix[i+3] = 255
	}
	return img
}

func alphaPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 64, A: uint8(x % 256)})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodeSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解码输出失败: %v", err)
	}
	b := img.Bounds()
	return b.Dx(), b.Dy()
}

func TestCompress_LargeOpaqueScaledAndJPEG(t *testing.T) {
	data := opaquePNG(t, 2000, 1000)
	out, mt := Compress(data, "image/png")
	if mt != "image/jpeg" {
		t.Fatalf("不透明大图应输出 image/jpeg, got %s", mt)
	}
	w, h := decodeSize(t, out)
	if w != MaxSide || h != 784 {
		t.Fatalf("缩放尺寸 = %dx%d, want 1568x784", w, h)
	}
}

func TestCompress_AlphaKeepsPNG(t *testing.T) {
	data := alphaPNG(t, 3000, 1000)
	out, mt := Compress(data, "image/png")
	if mt != "image/png" {
		t.Fatalf("带 alpha 的图应保留 PNG, got %s", mt)
	}
	w, h := decodeSize(t, out)
	if w != MaxSide || h != 523 {
		t.Fatalf("缩放尺寸 = %dx%d, want 1568x523", w, h)
	}
}

// 小图同样重编码（always 策略）：高质量小 JPEG 重编码后体积应下降。
func TestCompress_SmallJPEGAlwaysReencoded(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, noiseImage(t, 400, 300), &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	orig := buf.Bytes()
	out, mt := Compress(orig, "image/jpeg")
	if mt != "image/jpeg" {
		t.Fatalf("输出应为 image/jpeg, got %s", mt)
	}
	if len(out) >= len(orig) {
		t.Fatalf("小图重编码后应变小: %d -> %d", len(orig), len(out))
	}
	if w, h := decodeSize(t, out); w != 400 || h != 300 {
		t.Fatalf("小图不应改变尺寸: %dx%d", w, h)
	}
}

// 不透明小 PNG 转 JPEG：噪声图 PNG 体积大，JPEG 应显著更小。
func TestCompress_SmallOpaquePNGToJPEG(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, noiseImage(t, 400, 300)); err != nil {
		t.Fatal(err)
	}
	out, mt := Compress(buf.Bytes(), "image/png")
	if mt != "image/jpeg" {
		t.Fatalf("不透明小图应转 image/jpeg, got %s", mt)
	}
	if len(out) >= buf.Len() {
		t.Fatalf("转 JPEG 后应变小: %d -> %d", buf.Len(), len(out))
	}
}

func TestCompress_MaxBytesCap(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, noiseImage(t, 1200, 1200), &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= MaxBytes {
		t.Fatalf("测试前提不成立：源图 %d 字节应超过 MaxBytes", buf.Len())
	}
	out, mt := Compress(buf.Bytes(), "image/jpeg")
	if mt != "image/jpeg" {
		t.Fatalf("输出应为 image/jpeg, got %s", mt)
	}
	if len(out) > MaxBytes {
		t.Fatalf("压缩后应 ≤ %d 字节, got %d", MaxBytes, len(out))
	}
	if w, h := decodeSize(t, out); w == 0 || h == 0 {
		t.Fatal("输出应是可解码图片")
	}
}

func TestCompress_NonImageUntouched(t *testing.T) {
	data := []byte("plain text file content")
	out, mt := Compress(data, "text/plain")
	if !bytes.Equal(out, data) || mt != "text/plain" {
		t.Fatal("非图片应原样返回")
	}
	// mediaType 缺失时按内容嗅探：大 PNG 应被识别并压缩。
	pngData := opaquePNG(t, 2000, 2000)
	out2, mt2 := Compress(pngData, "")
	if mt2 != "image/jpeg" {
		t.Fatalf("嗅探到 PNG 应压缩, got %s", mt2)
	}
	if w, _ := decodeSize(t, out2); w != MaxSide {
		t.Fatalf("嗅探压缩后长边 = %d, want %d", w, MaxSide)
	}
}

func TestCompress_GIFUntouched(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 2000, 1000), color.Palette{color.Black, color.White})
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	out, mt := Compress(buf.Bytes(), "image/gif")
	if !bytes.Equal(out, buf.Bytes()) || mt != "image/gif" {
		t.Fatal("GIF（动图风险）应原样返回")
	}
}

func TestCompress_CorruptDataUntouched(t *testing.T) {
	data := []byte("not really a jpeg")
	// 强制当作 image/jpeg 声明传入，解码失败应原样返回。
	out, mt := Compress([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}, "image/jpeg")
	if !bytes.Equal(out, []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}) || mt != "image/jpeg" {
		t.Fatal("解码失败应原样返回")
	}
	_ = data
}

func TestCompressBase64_DeterministicAndCached(t *testing.T) {
	data := opaquePNG(t, 2000, 1000)
	b64 := base64.StdEncoding.EncodeToString(data)
	out1, mt1 := CompressBase64(b64, "image/png")
	out2, mt2 := CompressBase64(b64, "image/png")
	if out1 != out2 || mt1 != mt2 {
		t.Fatal("同一图片多次压缩结果应一致")
	}
	if mt1 != "image/jpeg" {
		t.Fatalf("大不透明图应转 image/jpeg, got %s", mt1)
	}
	if out1 == b64 {
		t.Fatal("大图应被压缩")
	}
	// 非法 base64 原样返回。
	in, _ := CompressBase64("!!!notbase64", "image/png")
	if in != "!!!notbase64" {
		t.Fatal("非法 base64 应原样返回")
	}
}

func TestMediaType(t *testing.T) {
	if MediaType([]byte("hello")) != "" {
		t.Fatal("文本不应识别为图片")
	}
	if MediaType(opaquePNG(t, 8, 8)) != "image/png" {
		t.Fatal("PNG 应识别为 image/png")
	}
}
