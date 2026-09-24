package provider

import "fmt"

// DescribeKVCacheStatus returns a human-readable KV cache status for debug logs.
func DescribeKVCacheStatus(req StreamRequest, providerID string) string {
	if req.CacheControl == nil || !req.CacheControl.Enabled {
		return "disabled"
	}
	// api.openai.com does its own automatic prefix caching and doesn't use
	// (or document) the cache_control field — see the exclusion in
	// StreamChat/appendOpenAISystemMessages.
	if providerID == "openai" {
		return "skipped (provider does its own caching)"
	}
	if req.CacheControl.BreakpointMessages {
		return fmt.Sprintf("enabled (%s, system+messages+tools)", providerID)
	}
	return fmt.Sprintf("enabled (%s, system+tools)", providerID)
}
