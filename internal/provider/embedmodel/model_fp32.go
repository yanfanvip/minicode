//go:build !linux

package embedmodel

// Non-Linux platforms keep the original fp32 export of BAAI/bge-small-zh-v1.5
// (~90 MB): they build without CGO/ORT (see build.sh), so only the pure-Go
// backend is available and it cannot execute the int8 model's quantized ops.
const (
	// ModelName is the human-readable identifier of the bundled model.
	ModelName = "BAAI/bge-small-zh-v1.5"

	// ModelFileName is the name of the ONNX weight file in the cache directory.
	ModelFileName = "model.onnx"

	// ModelURL is the download URL for the ONNX weights on hf-mirror.com. The
	// BAAI repo does not ship ONNX; Xenova publishes a compatible ONNX export
	// of the same model. The file is fetched on first use when not already
	// cached.
	ModelURL = HFMirrorBase + "/Xenova/bge-small-zh-v1.5/resolve/main/onnx/model.onnx"

	// ModelSHA256 is the expected SHA-256 of the downloaded ONNX file, used to
	// verify integrity and detect partial/corrupt downloads.
	ModelSHA256 = "69a0b846f4f116b5e6aabf9546ea6754d02264f3211a13a1bd69b31b8040749a"
)
