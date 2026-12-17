// Package imageutil 提供发送侧图片统一压缩：无论上传（/upload）、随 prompt
// 内联、read 工具读取还是历史消息回传，凡是要发给模型的图片都经过 Compress。
//
// 视觉 token ≈ 85 + 像素/750，且 API 无状态——历史图片每轮全量重发、每轮
// 重新计费，因此图片必须在发送前统一压缩，从源头降低多轮成本。
package imageutil

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register webp decoder for image.Decode
)

const (
	// MaxSide 压缩后长边上限（1568 是 Claude API 图片长边上限惯例）。
	MaxSide = 1568
	// MaxBytes 压缩后字节上限：超过则逐级降质量/缩小尺寸。
	MaxBytes = 400 << 10
	// minSide 字节上限缩小循环的最小长边。
	minSide = 320
	// jpegQuality 不透明图默认 JPEG 质量。
	jpegQuality = 85
	// decodeMaxPixels 拒绝解码的超大图（防 OOM），原样返回。
	decodeMaxPixels = 64_000_000
)

// Compress 压缩一张待发送图片，返回压缩后的字节与匹配的 mediaType。
//
// 策略（always-cap）：
//   - 长边 > MaxSide 先等比缩放（CatmullRom）；
//   - 无论大小一律重编码：不含透明通道转 JPEG q85，含透明通道保留 PNG
//     （BestCompression）；重编码未使体积变小且未缩放时保留原图（不劣于原图）；
//   - 输出仍超过 MaxBytes 时，不透明图逐级降 JPEG 质量，再逐级缩小尺寸；
//   - GIF、动画 WEBP（解码器只取首帧，压了会丢动画）、非图片数据、解码失败
//     或超大图原样返回（mediaType 会按内容嗅探补全）。
func Compress(data []byte, mediaType string) ([]byte, string) {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if !strings.HasPrefix(mt, "image/") {
		if sniffed := strings.ToLower(http.DetectContentType(data)); strings.HasPrefix(sniffed, "image/") {
			mt = sniffed
		}
	}
	if !isCompressible(data, mt) {
		return data, mediaType
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return data, mediaType
	}
	if int64(cfg.Width)*int64(cfg.Height) > decodeMaxPixels {
		return data, mediaType
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, mediaType
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return data, mediaType
	}
	opaque := isOpaque(img)

	// 第一步：长边超过上限则等比缩放。
	resized := false
	base := img
	if w > MaxSide || h > MaxSide {
		scale := float64(MaxSide) / float64(max(w, h))
		nw := max(1, int(float64(w)*scale+0.5))
		nh := max(1, int(float64(h)*scale+0.5))
		base = scaleImage(img, nw, nh)
		resized = true
	}

	// 第二步：一律重编码（不透明 → JPEG，透明 → PNG）。
	out, outMT, ok := encodeImage(base, opaque, jpegQuality)
	if !ok {
		return data, mediaType
	}

	// 第三步：超过字节上限 → 不透明图逐级降质量，再逐级缩小尺寸。
	if len(out) > MaxBytes && opaque {
		for _, q := range []int{75, 65, 50, 35, 25} {
			smaller, qMT, qok := encodeImage(base, opaque, q)
			if qok && len(smaller) < len(out) {
				out, outMT = smaller, qMT
			}
			if len(out) <= MaxBytes {
				break
			}
		}
	}
	cur := base
	curSide := max(base.Bounds().Dx(), base.Bounds().Dy())
	for len(out) > MaxBytes && curSide > minSide {
		nextSide := curSide * 3 / 4
		if nextSide < minSide {
			nextSide = minSide
		}
		scale := float64(nextSide) / float64(curSide)
		cur = scaleImage(cur, max(1, int(float64(cur.Bounds().Dx())*scale+0.5)), max(1, int(float64(cur.Bounds().Dy())*scale+0.5)))
		curSide = nextSide
		resized = true
		smaller, sMT, sok := encodeImage(cur, opaque, jpegQuality)
		if !sok {
			continue
		}
		out, outMT = smaller, sMT
		if opaque {
			for _, q := range []int{70, 55, 40} {
				if len(out) <= MaxBytes {
					break
				}
				qb, qMT, qok := encodeImage(cur, opaque, q)
				if qok && len(qb) < len(out) {
					out, outMT = qb, qMT
				}
			}
		}
	}

	// 未缩放且重编码没有变小（如极小图/纯色 PNG）：保留原图，发送体积不劣化。
	if !resized && len(out) >= len(data) {
		if strings.HasPrefix(mt, "image/") && mediaType != mt {
			return data, mt
		}
		return data, mediaType
	}
	return out, outMT
}

// CompressBase64 是 Compress 的 base64 版本，带进程内缓存：同一图片跨轮次
// 重发（无状态 API 每轮全量回传历史）只编码一次，结果确定（KV cache 友好）。
func CompressBase64(data, mediaType string) (string, string) {
	if data == "" {
		return data, mediaType
	}
	key := cacheKey(data, mediaType)
	if d, mt, ok := compressCache.get(key); ok {
		return d, mt
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return data, mediaType
	}
	out, outMT := Compress(raw, mediaType)
	res := base64.StdEncoding.EncodeToString(out)
	compressCache.put(key, res, outMT)
	return res, outMT
}

func cacheKey(data, mediaType string) string {
	h := sha256.New()
	h.Write([]byte(mediaType))
	h.Write([]byte{0})
	h.Write([]byte(data))
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// compressCache 进程内有界缓存（最多 128 项，超出清空重来）。
type compressCacheT struct {
	mu      sync.Mutex
	entries map[string]cacheEntry
}

type cacheEntry struct {
	data      string
	mediaType string
}

const compressCacheMax = 128

var compressCache = &compressCacheT{entries: map[string]cacheEntry{}}

func (c *compressCacheT) get(key string) (string, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e.data, e.mediaType, ok
}

func (c *compressCacheT) put(key, data, mediaType string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= compressCacheMax {
		c.entries = map[string]cacheEntry{}
	}
	c.entries[key] = cacheEntry{data: data, mediaType: mediaType}
}

// MediaType 按数据内容嗅探图片 media type，非图片返回空串。
func MediaType(data []byte) string {
	ct := strings.ToLower(http.DetectContentType(data))
	if strings.HasPrefix(ct, "image/") {
		return ct
	}
	return ""
}

// IsImageData 报告数据是否是可识别的图片（按内容嗅探或可解码为图片）。
func IsImageData(data []byte) bool {
	return MediaType(data) != ""
}

// isCompressible 判定数据是否为可安全压缩的静态位图。
func isCompressible(data []byte, mediaType string) bool {
	ct := strings.ToLower(strings.TrimSpace(mediaType))
	if !strings.HasPrefix(ct, "image/") {
		ct = http.DetectContentType(data)
	}
	switch ct {
	case "image/png", "image/jpeg":
		return true
	case "image/webp":
		// x/image/webp 只解码首帧：动画 WEBP（RIFF 头部含 ANIM 块）压成
		// 静态图会丢动画，跳过；静态 WEBP 正常压缩。
		return !bytes.Contains(data[:min(len(data), 256)], []byte("ANIM"))
	default:
		// GIF（image/gif 同样只解首帧）与其他类型不动。
		return false
	}
}

func isOpaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}

func scaleImage(img image.Image, nw, nh int) image.Image {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

func encodeImage(img image.Image, opaque bool, quality int) ([]byte, string, bool) {
	var buf bytes.Buffer
	if opaque {
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, "", false
		}
		return buf.Bytes(), "image/jpeg", true
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, "", false
	}
	return buf.Bytes(), "image/png", true
}
