//go:build linux

package embedmodel

// The ONNX weight file shipped for Linux is the int8 dynamic-quantized export
// of BAAI/bge-small-zh-v1.5 (~24 MB instead of ~90 MB). It runs on the
// ONNX Runtime CPU backend (built with -tags ORT, see build.sh), which is
// both much smaller to bundle in the fnpack package and dramatically faster
// than the pure-Go backend (measured 82x on a 65-sentence batch; quantization
// error vs fp32 measured at mean cosine 0.964).
//
// Non-Linux builds (e.g. the CGO-free Windows cross-build) keep the original
// fp32 export and run on the pure-Go backend, so the runtime behavior there
// is unchanged.
const (
	// ModelName is the human-readable identifier of the bundled model.
	ModelName = "BAAI/bge-small-zh-v1.5-int8"

	// ModelFileName is the name of the ONNX weight file in the cache directory.
	ModelFileName = "model.onnx"

	// ModelURL is the download URL for the ONNX weights on hf-mirror.com.
	// It is only used when no bundled copy ships next to the executable and
	// no verified cache exists yet (fallback for non-fnpack deployments).
	ModelURL = HFMirrorBase + "/Xenova/bge-small-zh-v1.5/resolve/main/onnx/model_int8.onnx"

	// ModelSHA256 is the expected SHA-256 of the downloaded ONNX file, used to
	// verify integrity and detect partial/corrupt downloads.
	ModelSHA256 = "b9837c19ce154ff0726d398ee77abbc03a7faf0476c6f93016c84e531be7ebb5"
)
