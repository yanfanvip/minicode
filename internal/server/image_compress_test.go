package server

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

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// opaquePNG 生成一张不透明 PNG（长宽给定）。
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

// alphaPNG 生成一张带透明通道的 PNG。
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

// noisePNG 生成一张随机噪声 PNG（不可压缩，接近真实照片）。
func noisePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(7))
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

func decodeSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解码输出失败: %v", err)
	}
	b := img.Bounds()
	return b.Dx(), b.Dy()
}

func TestShrinkUploadedImage_LargeImageScaled(t *testing.T) {
	data := opaquePNG(t, 2000, 1000)
	out, mt := shrinkUploadedImage(data, "image/png")
	if mt != "image/jpeg" {
		t.Fatalf("不透明大图应输出 image/jpeg, got %s", mt)
	}
	// 注：体积不作断言——合成渐变图 PNG 压缩率极高，JPEG 重编码未必更小；
	// 核心收益是像素数（视觉 token ≈ 85+像素/750）而非字节数。
	w, h := decodeSize(t, out)
	if w != maxUploadImageSide || h != 784 {
		t.Fatalf("缩放尺寸 = %dx%d, want %dx784", w, h, maxUploadImageSide)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("输出应是合法 JPEG: %v", err)
	}
}

func TestShrinkUploadedImage_PNGWithAlphaKeepsPNG(t *testing.T) {
	data := alphaPNG(t, 3000, 1000)
	out, mt := shrinkUploadedImage(data, "image/png")
	if mt != "image/png" {
		t.Fatalf("带 alpha 的图应保留 PNG, got %s", mt)
	}
	w, h := decodeSize(t, out)
	if w != maxUploadImageSide {
		t.Fatalf("长边应缩到 %d, got %dx%d", maxUploadImageSide, w, h)
	}
	if h != 523 { // 1000/3000*1568 ≈ 522.7 → 523
		t.Fatalf("高度 = %d, want 523", h)
	}
}

// always 策略：小图同样重编码压缩（不透明→JPEG），不再原样透传。
func TestShrinkUploadedImage_SmallImageCompressed(t *testing.T) {
	data := noisePNG(t, 200, 200)
	out, mt := shrinkUploadedImage(data, "image/png")
	if mt != "image/jpeg" {
		t.Fatalf("不透明小图应转 image/jpeg, got %s", mt)
	}
	if len(out) >= len(data) {
		t.Fatalf("小图压缩后应变小: %d -> %d", len(data), len(out))
	}
	if w, h := decodeSize(t, out); w != 200 || h != 200 {
		t.Fatalf("小图不应改变尺寸: %dx%d", w, h)
	}
}

func TestShrinkUploadedImage_NonImageUntouched(t *testing.T) {
	data := []byte("plain text file content")
	out, mt := shrinkUploadedImage(data, "text/plain")
	if !bytes.Equal(out, data) || mt != "text/plain" {
		t.Fatal("非图片应原样返回")
	}
	// mediaType 缺失时按内容嗅探：PNG 头应被识别并压缩。
	pngData := opaquePNG(t, 2000, 2000)
	out2, mt2 := shrinkUploadedImage(pngData, "")
	if mt2 != "image/jpeg" {
		t.Fatalf("嗅探到 PNG 应压缩, got %s", mt2)
	}
	if w, _ := decodeSize(t, out2); w != maxUploadImageSide {
		t.Fatalf("嗅探压缩后长边 = %d, want %d", w, maxUploadImageSide)
	}
}

func TestShrinkUploadedImage_GIFUntouched(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 2000, 1000), color.Palette{color.Black, color.White})
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	out, mt := shrinkUploadedImage(buf.Bytes(), "image/gif")
	if !bytes.Equal(out, buf.Bytes()) || mt != "image/gif" {
		t.Fatal("GIF（动图风险）应原样返回")
	}
}

func TestShrinkUploadedImage_CorruptDataUntouched(t *testing.T) {
	data := []byte("not really a jpeg")
	out, mt := shrinkUploadedImage(data, "image/jpeg")
	if !bytes.Equal(out, data) || mt != "image/jpeg" {
		t.Fatal("解码失败应原样返回")
	}
}

func TestShrinkUploadedImage_JPEGReencoded(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	out, mt := shrinkUploadedImage(buf.Bytes(), "image/jpeg")
	if mt != "image/jpeg" {
		t.Fatalf("JPEG 大图输出应为 image/jpeg, got %s", mt)
	}
	w, _ := decodeSize(t, out)
	if w != maxUploadImageSide {
		t.Fatalf("长边应为 %d, got %d", maxUploadImageSide, w)
	}
}

// 随 prompt 内联上传的图片附件（/prompt files）同样被压缩落库：
// 大图缩到长边 ≤1568 且 MediaType/Size 同步更新；非图片保持原样。
func TestShrinkFilePartImages_InlinePromptFiles(t *testing.T) {
	big := opaquePNG(t, 2000, 1000)
	small := noisePNG(t, 200, 200)
	text := []byte("plain text file content")
	files := []session.FilePartData{
		{FileName: "big.png", MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(big), Size: len(big)},
		{FileName: "small.png", MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(small), Size: len(small)},
		{FileName: "note.txt", MediaType: "text/plain", Data: base64.StdEncoding.EncodeToString(text), Size: len(text)},
	}
	out := shrinkFilePartImages(files)
	if out[0].MediaType != "image/jpeg" {
		t.Fatalf("大图应转 image/jpeg, got %s", out[0].MediaType)
	}
	raw, err := base64.StdEncoding.DecodeString(out[0].Data)
	if err != nil {
		t.Fatalf("压缩后 base64 非法: %v", err)
	}
	if out[0].Size != len(raw) {
		t.Fatalf("Size 应与压缩后字节一致: %d vs %d", out[0].Size, len(raw))
	}
	w, h := decodeSize(t, raw)
	if w != maxUploadImageSide || h != 784 {
		t.Fatalf("缩放尺寸 = %dx%d, want %dx784", w, h, maxUploadImageSide)
	}
	smallRaw, err := base64.StdEncoding.DecodeString(out[1].Data)
	if err != nil {
		t.Fatalf("小图压缩后 base64 非法: %v", err)
	}
	if out[1].MediaType != "image/jpeg" {
		t.Fatalf("不透明小图应转 image/jpeg, got %s", out[1].MediaType)
	}
	if out[1].Size != len(smallRaw) || len(smallRaw) >= len(small) {
		t.Fatalf("小图应被压缩且 Size 同步: %d vs %d (原 %d)", out[1].Size, len(smallRaw), len(small))
	}
	if out[2].Data != files[2].Data || out[2].MediaType != "text/plain" {
		t.Fatal("非图片附件应原样保留")
	}
	if files[0].MediaType != "image/png" {
		t.Fatal("不得修改入参切片")
	}
}
