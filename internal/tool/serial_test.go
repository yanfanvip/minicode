package tool

import (
	"encoding/json"
	"testing"
)

func TestNeedsSerialExecution_editTool(t *testing.T) {
	reg := NewRegistry()
	reg.Register(EditTool{})
	input, _ := json.Marshal(map[string]string{"path": "a.go", "new_string": "x"})
	if !NeedsSerialExecution("edit", input, reg, nil) {
		t.Fatal("edit should be serial via PermitsParallel")
	}
}
