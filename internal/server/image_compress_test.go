package server

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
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

func TestShrinkUploadedImage_SmallImageUntouched(t *testing.T) {
	data := opaquePNG(t, 64, 32)
	out, mt := shrinkUploadedImage(data, "image/png")
	if mt != "image/png" {
		t.Fatalf("小图 mediaType 不应变, got %s", mt)
	}
	if !bytes.Equal(out, data) {
		t.Fatalf("小图应原样返回（不重编码）")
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
