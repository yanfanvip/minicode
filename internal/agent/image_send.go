package agent

import (
	"github.com/prasenjeet-symon/minicode/internal/imageutil"
	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// compressMessageImages 发送前统一压缩所有图片附件（兜底出口）：
// 上传入口、read 工具与工具结果落库已各自压缩，这里覆盖旧库历史图片、
// 描述生成等任何遗漏入口，保证「无论什么时候发送图片都是压缩过的」。
// 压缩结果按内容 hash 缓存，重复调用只做一次 hash 开销。
func compressMessageImages(messages []provider.ModelMessage) []provider.ModelMessage {
	changed := false
	for i := range messages {
		if len(messages[i].Images) > 0 {
			changed = true
			break
		}
	}
	if !changed {
		return messages
	}
	out := make([]provider.ModelMessage, len(messages))
	copy(out, messages)
	for i := range out {
		if len(out[i].Images) == 0 {
			continue
		}
		imgs := make([]provider.MessageImage, len(out[i].Images))
		copy(imgs, out[i].Images)
		for j := range imgs {
			data, mt := imageutil.CompressBase64(imgs[j].Data, imgs[j].MediaType)
			imgs[j].Data, imgs[j].MediaType = data, mt
		}
		out[i].Images = imgs
	}
	return out
}
