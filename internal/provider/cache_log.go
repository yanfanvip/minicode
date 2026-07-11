package provider

import "fmt"

// DescribeKVCacheStatus returns a human-readable KV cache status for debug logs.
func DescribeKVCacheStatus(req StreamRequest, presetType, providerID string) string {
	if req.CacheControl == nil || !req.CacheControl.Enabled {
		return "disabled"
	}
	switch {
	case presetType == WireOllama || presetType == WireAnthropicCompat || providerID == "ollama":
		return "skipped (provider unsupported)"
	case providerID == "openai":
		if req.CacheControl != nil && req.CacheControl.BreakpointMessages {
			return "enabled (system+messages+tools)"
		}
		return "enabled (system+tools)"
	default:
		if req.CacheControl != nil && req.CacheControl.BreakpointMessages {
			return fmt.Sprintf("enabled (%s, system+messages+tools)", providerID)
		}
		return fmt.Sprintf("enabled (%s, system+tools)", providerID)
	}
}
