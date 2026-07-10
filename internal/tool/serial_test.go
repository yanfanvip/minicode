package tool

import (
	"encoding/json"
	"testing"
)

func TestNeedsSerialExecution_callgraphReadParallel(t *testing.T) {
	input, _ := json.Marshal(map[string]string{"action": "search", "query": "foo"})
	if NeedsSerialExecution("callgraph", input, nil, nil) {
		t.Fatal("callgraph search should allow parallel execution")
	}
}

func TestNeedsSerialExecution_callgraphWriteSerial(t *testing.T) {
	input, _ := json.Marshal(map[string]string{"action": "upsert_node"})
	if !NeedsSerialExecution("callgraph", input, nil, nil) {
		t.Fatal("callgraph upsert_node should be serial")
	}
}

func TestNeedsSerialExecution_editTool(t *testing.T) {
	reg := NewRegistry()
	reg.Register(EditTool{})
	input, _ := json.Marshal(map[string]string{"path": "a.go", "new_string": "x"})
	if !NeedsSerialExecution("edit", input, reg, nil) {
		t.Fatal("edit should be serial via PermitsParallel")
	}
}
