package server

import (
	"bytes"
	"encoding/base64"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/imageutil"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// maxUploadImageSide 保留旧名供测试/文档引用：长边上限见 imageutil.MaxSide。
const maxUploadImageSide = imageutil.MaxSide

// shrinkUploadedImage 对上传的静态位图做发送前压缩（长边 ≤1568 缩放、
// ≤1568 也重编码、超 400KB 逐级降质量/缩小）。具体策略见 imageutil.Compress。
func shrinkUploadedImage(data []byte, mediaType string) ([]byte, string) {
	return imageutil.Compress(data, mediaType)
}

// shrinkFilePartImages 对随 prompt 内联传入的图片附件做与 /upload 入口相同的
// 压缩（session.tsx inline files 不经过 /upload 端点，在这里补齐压缩）。
// 非图片/解码失败原样保留（返回新切片，不修改入参）。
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
		shrunk, newMT := imageutil.Compress(raw, f.MediaType)
		if bytes.Equal(shrunk, raw) && newMT == f.MediaType {
			continue
		}
		f.Data = base64.StdEncoding.EncodeToString(shrunk)
		f.MediaType = newMT
		f.Size = len(shrunk)
	}
	return out
}
