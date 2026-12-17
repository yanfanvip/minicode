package server

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // register webp decoder for image.Decode

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// maxUploadImageSide 上传图片压缩后的长边上限。视觉 token ≈ 85+像素/750，
// 且 API 无状态——历史图片每轮全量重发、每轮重新计费，因此在上传入口
// 一次性缩小像素是从源头降低多轮成本的唯一手段。1568 是业界常用上限
// （Claude API 图片长边上限），细节损失肉眼基本不可见。
const maxUploadImageSide = 1568

// shrinkUploadedImage 对上传的静态位图（PNG/JPEG/WEBP）做等比缩放，使长边
// 不超过 maxUploadImageSide，并重编码（无 alpha 转 JPEG q85、有 alpha 保留
// PNG）以减小请求 payload。以下情况原样返回（含 mediaType）：
//   - 非图片数据（按 mediaType 或内容嗅探判定）；
//   - GIF 及动画 WEBP（动图，解码器只取首帧，压了会丢动画）；
//   - 解码失败的数据；
//   - 长边已不超过上限的小图（不重编码，保持原始字节）。
//
// 返回的 mediaType 与输出编码一致，供 FilePartData 落库。
func shrinkUploadedImage(data []byte, mediaType string) ([]byte, string) {
	if !isShrinkableImage(data, mediaType) {
		return data, mediaType
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, mediaType
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 || (w <= maxUploadImageSide && h <= maxUploadImageSide) {
		return data, mediaType
	}

	scale := float64(maxUploadImageSide) / float64(max(w, h))
	nw := int(float64(w)*scale + 0.5)
	nh := int(float64(h)*scale + 0.5)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)

	var out bytes.Buffer
	if opaque, ok := img.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
			return data, mediaType
		}
		return out.Bytes(), "image/jpeg"
	}
	if err := png.Encode(&out, dst); err != nil {
		return data, mediaType
	}
	return out.Bytes(), "image/png"
}

// isShrinkableImage 判定数据是否为可安全压缩的静态位图。
func isShrinkableImage(data []byte, mediaType string) bool {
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

// shrinkFilePartImages 对随 prompt 内联传入的图片附件做与 /upload 入口相同的
// 压缩（长边 ≤1568 重编码）：普通会话前端把文件随 prompt 一起发送
// （session.tsx inline files），不经过 /upload 端点，在这里补齐压缩。
// 非图片/小图/解码失败原样保留（返回新切片，不修改入参）。
func shrinkFilePartImages(files []session.FilePartData) []session.FilePartData {
	if len(files) == 0 {
		return files
	}
	out := make([]session.FilePartData, len(files))
	copy(out, files)
	for i := range out {
		f := &out[i]
		if f.Data == "" {
			continue
		}
		mt := strings.ToLower(strings.TrimSpace(f.MediaType))
		if mt != "" && !strings.HasPrefix(mt, "image/") {
			continue // 非图片附件不处理
		}
		raw, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			continue
		}
		shrunk, newMT := shrinkUploadedImage(raw, f.MediaType)
		if bytes.Equal(shrunk, raw) && newMT == f.MediaType {
			continue
		}
		f.Data = base64.StdEncoding.EncodeToString(shrunk)
		f.MediaType = newMT
		f.Size = len(shrunk)
	}
	return out
}
