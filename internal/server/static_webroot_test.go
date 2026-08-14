package server

import (
	"strings"
	"testing"
)

func TestInjectWebRootHTML_WithWebRoot(t *testing.T) {
	s := &Server{webRoot: "/app/minicode"}

	indexHTML := []byte(`<!DOCTYPE html>
<html>
<head>
  <link rel="icon" type="image/svg+xml" href="/favicon.svg" />
</head>
<body>
  <script type="module" src="/assets/index-D1vmfY31.js"></script>
</body>
</html>`)

	result := s.injectWebRootHTML(indexHTML)
	resultStr := string(result)

	// Check that root-absolute paths are prefixed with webroot
	if !containsString(resultStr, `href="/app/minicode/favicon.svg"`) {
		t.Errorf("Expected href to be prefixed with webroot, got: %s", resultStr)
	}
	if !containsString(resultStr, `src="/app/minicode/assets/index-D1vmfY31.js"`) {
		t.Errorf("Expected src to be prefixed with webroot, got: %s", resultStr)
	}

	// Check that base href is injected
	if !containsString(resultStr, `<base href="/app/minicode/">`) {
		t.Errorf("Expected base href to be injected, got: %s", resultStr)
	}

	// Check that window.__MINICODE_WEBROOT__ is set
	if !containsString(resultStr, `window.__MINICODE_WEBROOT__="/app/minicode"`) {
		t.Errorf("Expected window.__MINICODE_WEBROOT__ to be set, got: %s", resultStr)
	}
}

func TestInjectWebRootHTML_WithoutWebRoot(t *testing.T) {
	s := &Server{webRoot: ""}

	indexHTML := []byte(`<!DOCTYPE html>
<html>
<head>
  <link rel="icon" type="image/svg+xml" href="/favicon.svg" />
</head>
<body>
  <script type="module" src="/assets/index-D1vmfY31.js"></script>
</body>
</html>`)

	result := s.injectWebRootHTML(indexHTML)
	resultStr := string(result)

	// Without webroot, HTML should be returned as-is (no prefix added)
	if !containsString(resultStr, `href="/favicon.svg"`) {
		t.Errorf("Expected href to remain unchanged, got: %s", resultStr)
	}
	if !containsString(resultStr, `src="/assets/index-D1vmfY31.js"`) {
		t.Errorf("Expected src to remain unchanged, got: %s", resultStr)
	}

	// Check that base href is NOT injected (no webroot)
	if containsString(resultStr, "<base href=") {
		t.Errorf("Expected base href to NOT be injected when no webroot, got: %s", resultStr)
	}
}

func TestInjectWebRootHTML_RootAbsolutePaths(t *testing.T) {
	s := &Server{webRoot: "/app/minicode"}

	indexHTML := []byte(`<!DOCTYPE html>
<html>
<head>
  <link rel="icon" type="image/svg+xml" href="/favicon.svg" />
</head>
<body>
  <script type="module" src="/src/index.tsx"></script>
</body>
</html>`)

	result := s.injectWebRootHTML(indexHTML)
	resultStr := string(result)

	// Check that root-absolute paths are also prefixed
	if !containsString(resultStr, `href="/app/minicode/favicon.svg"`) {
		t.Errorf("Expected href to be prefixed with webroot, got: %s", resultStr)
	}
	if !containsString(resultStr, `src="/app/minicode/src/index.tsx"`) {
		t.Errorf("Expected src to be prefixed with webroot, got: %s", resultStr)
	}
}

func containsString(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestRewriteViteJSPaths(t *testing.T) {
	// Simulate Vite's runtime code with Rs function
	input := `const Rs=function(e){return"/"+e},Tr={},Fe=function(t,n,o){}`
	result := rewriteViteJSPaths(strings.NewReader(input))
	resultStr := string(result)

	// Should rewrite Rs to return relative path
	if !containsString(resultStr, `const Rs=function(e){return e}`) {
		t.Errorf("Expected Rs function to be rewritten, got: %s", resultStr)
	}
	if containsString(resultStr, `return"/"+e`) {
		t.Errorf("Expected original Rs function to be replaced, got: %s", resultStr)
	}
}

func TestRewriteViteJSPaths_NoMatch(t *testing.T) {
	// Input without Vite's Rs function should pass through unchanged
	input := `const foo = "bar"; function test() { return "/"+e; }`
	result := rewriteViteJSPaths(strings.NewReader(input))
	resultStr := string(result)

	if resultStr != input {
		t.Errorf("Expected input to pass through unchanged, got: %s", resultStr)
	}
}
