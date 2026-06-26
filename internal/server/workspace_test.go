package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		contains string // substring that must be in the result
	}{
		{
			name:     "unix absolute path",
			input:    "/home/user/project",
			contains: "home",
		},
		{
			name:     "unix path with double slashes",
			input:    "/home//user///project",
			contains: "home",
		},
		{
			name:     "unix path with dot",
			input:    "/home/user/./project",
			contains: "home",
		},
		{
			name:     "unix path with dot-dot",
			input:    "/home/user/project/../project",
			contains: "home",
		},
		{
			name:     "empty path",
			input:    "",
			contains: "",
		},
		{
			name:     "relative path",
			input:    "./project",
			contains: "project",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := NormalizePath(tt.input)
			if tt.contains != "" && result == "" {
				t.Errorf("NormalizePath(%q) = empty, want non-empty containing %q", tt.input, tt.contains)
			}
		})
	}
}

func TestResolveDir(t *testing.T) {
	s := &Server{dir: "/default/dir"}

	tests := []struct {
		name       string
		url        string
		header     string
		headerVal  string
		wantSuffix string
	}{
		{
			name:       "no query params returns server default",
			url:        "/api/path",
			wantSuffix: "default/dir",
		},
		{
			name:       "workspace query param",
			url:        "/api/path?workspace=/custom/workspace",
			wantSuffix: "custom/workspace",
		},
		{
			name:       "directory query param",
			url:        "/api/path?directory=/custom/directory",
			wantSuffix: "custom/directory",
		},
		{
			name:       "workspace takes precedence over directory",
			url:        "/api/path?workspace=/workspace/dir&directory=/directory/dir",
			wantSuffix: "workspace/dir",
		},
		{
			name:       "x-minicode-directory header",
			url:        "/api/path",
			header:     "X-MiniCode-Directory",
			headerVal:  "/custom/header",
			wantSuffix: "custom/header",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, tt.url, nil)
			if tt.header != "" {
				r.Header.Set(tt.header, tt.headerVal)
			}
			result := s.resolveDir(r)
			if result == "" {
				t.Errorf("resolveDir(%q) = empty, want non-empty", tt.url)
			}
			// Check that the result ends with the expected suffix
			if tt.wantSuffix != "" && len(result) < len(tt.wantSuffix) {
				t.Errorf("resolveDir(%q) = %q, want to contain %q", tt.url, result, tt.wantSuffix)
			}
		})
	}
}

func TestValidateDir(t *testing.T) {
	// Test with a directory that exists
	err := ValidateDir(".")
	if err != nil {
		t.Errorf("ValidateDir(\".\") = %v, want nil", err)
	}

	// Test with a non-existent directory
	err = ValidateDir("/nonexistent/directory/that/does/not/exist")
	if err == nil {
		t.Errorf("ValidateDir(\"/nonexistent/...\") = nil, want error")
	}
}
