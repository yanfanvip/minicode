package tool

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestProjectOverviewTool_ID(t *testing.T) {
	tool := ProjectOverviewTool{}
	if tool.ID() != "project_overview" {
		t.Fatalf("unexpected id: %s", tool.ID())
	}
}

func TestProjectOverviewTool_Execute_EmptyStores(t *testing.T) {
	tool := NewProjectOverviewTool(ProjectOverviewOpts{CallGraphOn: true})
	res, err := tool.Execute(context.Background(), json.RawMessage(`{}`), Context{
		SessionID:  session.SessionID("sess-1"),
		ProjectDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Output == "" {
		t.Fatal("expected non-empty overview")
	}
}
