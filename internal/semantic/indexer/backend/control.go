package backend

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Runtime control over the precise backends.
//
// Automatic degradation covers the common case: a backend that cannot run reports
// why and the baseline stands. Two things that needs on top of it.
//
// First, an explicit off switch. Precise analysis costs real time - type-checking
// this repository takes about six times as long as the syntax baseline - so someone
// who wants fast indexing must be able to say no, even on a machine where every
// toolchain is present.
//
// Second, version checks. Probing only for presence meant an old toolchain failed
// deep inside a helper with a parse error, which tells the user nothing. A refusal
// up front naming the version is far more useful than a stack trace.

// DisableEnv lists backends to skip, comma-separated, or "all".
//
//	MINICODE_DISABLE_BACKENDS=all
//	MINICODE_DISABLE_BACKENDS=ts-compiler,clang
const DisableEnv = "MINICODE_DISABLE_BACKENDS"

// EnableEnv is the opt-in switch: precise backends are off by default because
// type-checking costs several times the syntax baseline (about 78% of a full
// build on this repository), and the tree-sitter baseline already covers every
// language. Explicit disable always wins over enable.
//
//	MINICODE_ENABLE_BACKENDS=all
//	MINICODE_ENABLE_BACKENDS=go-types,clang
const EnableEnv = "MINICODE_ENABLE_BACKENDS"

// Disabled reports whether a backend has been turned off. Backends are opt-in:
// an explicit entry in DisableEnv wins, otherwise the backend only runs when
// EnableEnv names it (or "all"). The reason string always says which side was
// responsible, so a recorded status reads as a choice rather than a failure.
func Disabled(name string) (bool, string) {
	if why, hit := matchEnv(DisableEnv, name); hit {
		return true, why
	}
	if _, hit := matchEnv(EnableEnv, name); hit {
		return false, "已通过 " + EnableEnv + " 开启该后端"
	}
	return true, "精确后端默认关闭（仅用 tree-sitter 基线），设 " + EnableEnv + "=all 或按名开启"
}

// matchEnv reports whether the comma-separated list in envVar mentions name
// (or "all"). The reason string is only meaningful when the second return is
// true.
func matchEnv(envVar, name string) (string, bool) {
	raw := strings.TrimSpace(os.Getenv(envVar))
	if raw == "" {
		return "", false
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if entry == "all" || entry == strings.ToLower(name) {
			return "已通过 " + envVar + "=" + entry + " 匹配", true
		}
	}
	return "", false
}

var versionRE = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

// ToolVersion runs a tool's version command and returns its major and minor
// numbers. Missing or unparsable output yields ok=false, which callers treat as
// "cannot confirm" rather than "too old": refusing to run because a version string
// could not be parsed would be worse than trying.
func ToolVersion(bin string, args ...string) (major, minor int, ok bool) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return 0, 0, false
	}
	out, err := exec.Command(path, args...).CombinedOutput()
	if err != nil && len(out) == 0 {
		return 0, 0, false
	}
	m := versionRE.FindStringSubmatch(string(out))
	if len(m) < 3 {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[1])
	minor, _ = strconv.Atoi(m[2])
	return major, minor, true
}

// AtLeast reports whether major.minor meets a floor.
func AtLeast(major, minor, wantMajor, wantMinor int) bool {
	if major != wantMajor {
		return major > wantMajor
	}
	return minor >= wantMinor
}
