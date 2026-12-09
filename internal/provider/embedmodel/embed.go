// Package embedmodel bundles a sentence-embedding model so agentic memory
// works with zero external dependencies — no API key, no network call (after
// the one-time model download), no separate model server required.
//
// The default model is BAAI/bge-small-zh-v1.5 (512-dimensional embeddings).
// Linux builds (fnpack) use the int8 export (~24 MB) on the ONNX Runtime CPU
// backend; other platforms keep the fp32 export (~90 MB) on Hugot's pure-Go
// (GoMLX simplego) backend — see model_int8.go / model_fp32.go. Because Hugot
// loads models from filesystem paths, the small tokenizer/config assets are
// embedded in the binary and lazily materialized to a cache directory on
// first use, while the large ONNX weight file is either copied from next to
// the executable (fnpack ships it) or downloaded on first use from the
// hf-mirror.com Hugging Face mirror rather than bloating the binary.
package embedmodel

import (
	"embed"
	"io/fs"
)

//go:embed all:assets
var assets embed.FS

// AssetNames is the ordered list of small files bundled in the binary, relative
// to the assets/ directory. Each is written verbatim to the cache dir. The
// large ONNX model file is NOT in this list — it is downloaded on first use
// (see ModelURL / ModelSHA256).
var AssetNames = []string{
	"tokenizer.json",
	"tokenizer_config.json",
	"special_tokens_map.json",
	"config.json",
	"vocab.txt",
}

// ModelName, ModelFileName, ModelURL and ModelSHA256 are declared per
// platform: model_int8.go (Linux, ONNX Runtime backend) and model_fp32.go
// (everything else, pure-Go backend).

// EmbeddingDim is the dimensionality of the vectors produced by the model.
const EmbeddingDim = 512

// HFMirrorBase is the default Hugging Face mirror used for model downloads in China.
const HFMirrorBase = "https://hf-mirror.com"

// ReadAsset returns the raw bytes of a bundled asset file. name must be one of
// AssetNames. It panics if the asset is missing (a build-time packaging bug).
func ReadAsset(name string) []byte {
	b, err := fs.ReadFile(assets, "assets/"+name)
	if err != nil {
		panic("embedmodel: missing asset " + name + ": " + err.Error())
	}
	return b
}
