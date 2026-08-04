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

// Disabled reports whether a backend has been turned off explicitly.
func Disabled(name string) (bool, string) {
	raw := strings.TrimSpace(os.Getenv(DisableEnv))
	if raw == "" {
		return false, ""
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if entry == "all" {
			return true, "已通过 " + DisableEnv + "=all 关闭全部精确后端，仅使用 tree-sitter 基线"
		}
		if entry == strings.ToLower(name) {
			return true, "已通过 " + DisableEnv + " 显式关闭该后端，保留 tree-sitter 基线"
		}
	}
	return false, ""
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
