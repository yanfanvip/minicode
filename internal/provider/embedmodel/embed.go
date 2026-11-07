// Package embedmodel bundles a sentence-embedding model so agentic memory
// works with zero external dependencies — no API key, no network call (after
// the one-time model download), no separate model server required.
//
// The default model is BAAI/bge-small-zh-v1.5 (512-dimensional embeddings),
// run via Hugot's pure-Go (GoMLX simplego) backend. Because Hugot loads models
// from filesystem paths, the small tokenizer/config assets are embedded in the
// binary and lazily materialized to a cache directory on first use, while the
// large ONNX weight file (~90 MB) is downloaded on first use from the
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

// ModelName is the human-readable identifier of the bundled model.
const ModelName = "BAAI/bge-small-zh-v1.5"

// ModelFileName is the name of the ONNX weight file in the cache directory.
const ModelFileName = "model.onnx"

// HFMirrorBase is the default Hugging Face mirror used for model downloads in China.
const HFMirrorBase = "https://hf-mirror.com"

// ModelURL is the download URL for the ONNX weights on hf-mirror.com. The BAAI
// repo does not ship ONNX; Xenova publishes a compatible ONNX export of the
// same model. The file is fetched on first use when not already cached.
const ModelURL = HFMirrorBase + "/Xenova/bge-small-zh-v1.5/resolve/main/onnx/model.onnx"

// ModelSHA256 is the expected SHA-256 of the downloaded ONNX file, used to
// verify integrity and detect partial/corrupt downloads.
const ModelSHA256 = "69a0b846f4f116b5e6aabf9546ea6754d02264f3211a13a1bd69b31b8040749a"

// EmbeddingDim is the dimensionality of the vectors produced by the model.
const EmbeddingDim = 512

// ReadAsset returns the raw bytes of a bundled asset file. name must be one of
// AssetNames. It panics if the asset is missing (a build-time packaging bug).
func ReadAsset(name string) []byte {
	b, err := fs.ReadFile(assets, "assets/"+name)
	if err != nil {
		panic("embedmodel: missing asset " + name + ": " + err.Error())
	}
	return b
}
