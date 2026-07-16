package agent

import (
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// authorizeToolCall enforces per-agent tool policy for built-in and MCP tools.
func authorizeToolCall(a Agent, toolName string, isMCP bool) error {
	if isMCP {
		if !a.AllowMCP {
			return fmt.Errorf("MCP tool %q is not available to the %s agent", toolName, a.ID)
		}
		return nil
	}
	canonical := tool.CanonicalName(toolName)
	if !a.HasTool(canonical) {
		return fmt.Errorf("tool %q is not available to the %s agent", toolName, a.ID)
	}
	return nil
}

// shouldPublishAskUserWaiting reports whether a tool metadata update should emit
// the ask_user.waiting bus event (only the ask_user tool).
func shouldPublishAskUserWaiting(canonicalToolName string) bool {
	return canonicalToolName == "ask_user"
}
