package server

import (
	"testing"
)

func TestInjectWebRootHTML_WithWebRoot(t *testing.T) {
	s := &Server{webRoot: "/app/minicode"}
	
	indexHTML := []byte(`<!DOCTYPE html>
<html>
<head>
  <link rel="icon" type="image/svg+xml" href="{webroot}/favicon.svg" />
</head>
<body>
  <script type="module" src="{webroot}/src/index.tsx"></script>
</body>
</html>`)

	result := s.injectWebRootHTML(indexHTML)
	resultStr := string(result)

	// Check that {webroot} placeholders are replaced
	if !containsString(resultStr, `href="/app/minicode/favicon.svg"`) {
		t.Errorf("Expected href to be replaced with webroot prefix, got: %s", resultStr)
	}
	if !containsString(resultStr, `src="/app/minicode/src/index.tsx"`) {
		t.Errorf("Expected src to be replaced with webroot prefix, got: %s", resultStr)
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
  <link rel="icon" type="image/svg+xml" href="{webroot}/favicon.svg" />
</head>
<body>
  <script type="module" src="{webroot}/src/index.tsx"></script>
</body>
</html>`)

	result := s.injectWebRootHTML(indexHTML)
	resultStr := string(result)

	// Check that {webroot} placeholders are replaced with empty string
	if !containsString(resultStr, `href="/favicon.svg"`) {
		t.Errorf("Expected href to be replaced with empty webroot, got: %s", resultStr)
	}
	if !containsString(resultStr, `src="/src/index.tsx"`) {
		t.Errorf("Expected src to be replaced with empty webroot, got: %s", resultStr)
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
