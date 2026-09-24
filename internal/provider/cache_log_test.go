package provider

import "testing"

func TestDescribeKVCacheStatus(t *testing.T) {
	req := StreamRequest{CacheControl: &CacheControl{Enabled: true}}
	if got := DescribeKVCacheStatus(req, "openai"); got != "skipped (provider does its own caching)" {
		t.Fatalf("openai: got %q", got)
	}
	if got := DescribeKVCacheStatus(req, "custom/foo"); got != "enabled (custom/foo, system+tools)" {
		t.Fatalf("custom: got %q", got)
	}
	if got := DescribeKVCacheStatus(StreamRequest{}, "openai"); got != "disabled" {
		t.Fatalf("disabled: got %q", got)
	}
}
