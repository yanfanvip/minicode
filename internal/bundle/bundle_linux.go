//go:build linux

// Package bundle embeds the Linux runtime files — the int8 ONNX embedding
// model and the ONNX Runtime shared library — into the minicode binary so the
// fnpack package ships a single executable (plus the CGI scripts) instead of
// scattering model.onnx / libonnxruntime.so next to it.
//
// The assets are staged here by source/build.sh from .embed-deps/ before
// `go build`; they are gitignored (only the assets/.gitkeep placeholder is
// committed). Non-Linux builds use bundle_other.go, which reports no
// embedded data, so cross-builds never touch this directory.
package bundle

import (
	"embed"
	"io/fs"
)

// assets holds the staged runtime files. The `all:` prefix includes the
// dot-file placeholder so the directory is never empty (an empty embed
// pattern is a build error), while the large .onnx/.so files are optional.
//
//go:embed all:assets
var assets embed.FS

// Size returns the byte size of an embedded asset without reading its
// contents — fs.Stat on an embed.FS touches only metadata, so callers can
// cheaply verify a materialized on-disk copy instead of pulling the whole
// payload (e.g. the 34 MB ONNX Runtime library) out of the binary.
func Size(name string) int64 {
	st, err := fs.Stat(assets, name)
	if err != nil {
		return -1
	}
	return st.Size()
}

// Model returns the embedded int8 ONNX model (~24 MB), or nil when the build
// was made without staging the model into assets/.
func Model() []byte {
	return read("assets/model.onnx")
}

// OrtLibrary returns the embedded ONNX Runtime CPU shared library (~34 MB),
// or nil when it was not staged into assets/. ONNX Runtime cannot be linked
// statically here (the Go bindings dlopen it at runtime), so callers
// materialize these bytes to disk before loading.
func OrtLibrary() []byte {
	return read("assets/libonnxruntime.so")
}

func read(name string) []byte {
	b, err := assets.ReadFile(name)
	if err != nil {
		return nil
	}
	return b
}
