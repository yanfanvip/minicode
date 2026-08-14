package server

import (
	"fmt"
	"testing"
)

func TestIsMergeConflictError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name:     "nil error",
			err:      nil,
			expected: false,
		},
		{
			name:     "conflict error",
			err:      fmt.Errorf("conflict in file.go"),
			expected: true,
		},
		{
			name:     "CONFLICT error",
			err:      fmt.Errorf("CONFLICT: merge conflict"),
			expected: true,
		},
		{
			name:     "merge error",
			err:      fmt.Errorf("merge failed"),
			expected: true,
		},
		{
			name:     "other error",
			err:      fmt.Errorf("network error"),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isMergeConflictError(tt.err)
			if result != tt.expected {
				t.Errorf("isMergeConflictError(%v) = %v, want %v", tt.err, result, tt.expected)
			}
		})
	}
}

func TestGetConflictFiles(t *testing.T) {
	// This test would require a git repository with conflicts
	// For now, we'll just test the function signature
	resolver := &MergeResolver{}
	
	// Test with empty repoDir (should return nil)
	files := resolver.getConflictFiles("")
	if files != nil {
		t.Errorf("Expected nil for empty repoDir, got %v", files)
	}
}