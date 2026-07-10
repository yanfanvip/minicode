package provider

import "testing"

func TestDescribeKVCacheStatus(t *testing.T) {
	req := StreamRequest{CacheControl: &CacheControl{Enabled: true}}
	if got := DescribeKVCacheStatus(req, WireOllama, "ollama"); got != "skipped (provider unsupported)" {
		t.Fatalf("ollama: got %q", got)
	}
	if got := DescribeKVCacheStatus(req, "", "openai"); got != "enabled (system+tools)" {
		t.Fatalf("openai: got %q", got)
	}
	if got := DescribeKVCacheStatus(StreamRequest{}, "", "openai"); got != "disabled" {
		t.Fatalf("disabled: got %q", got)
	}
}
