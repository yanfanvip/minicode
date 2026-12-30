//go:build !linux

// Package bundle reports no embedded runtime files on non-Linux platforms:
// only the Linux/fnpack build stages the int8 model and ONNX Runtime library
// into assets/ (see bundle_linux.go and source/build.sh).
package bundle

// Model returns nil — non-Linux builds download the fp32 model on first use.
func Model() []byte { return nil }

// OrtLibrary returns nil — non-Linux builds use the pure-Go backend.
func OrtLibrary() []byte { return nil }

// Size returns -1: there are no embedded runtime assets on non-Linux builds.
func Size(name string) int64 { return -1 }
