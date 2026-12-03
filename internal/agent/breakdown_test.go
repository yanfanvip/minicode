package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBreakdownPrompt_ChineseRules(t *testing.T) {
	prompt := BreakdownPrompt("## 目标\n实现 X", nil, nil)
	if strings.Contains(prompt, "任务分解规则") {
		t.Fatalf("rules should live in BreakdownAgent system, not user prompt")
	}
	if !strings.Contains(prompt, "submit_task_breakdown") {
		t.Fatalf("expected tool name preserved")
	}
	if !strings.Contains(prompt, "最终确认计划") {
		t.Fatalf("expected plan section in prompt")
	}
}

func TestTaskDefinition_StringNumbers(t *testing.T) {
	raw := `[{"title":"t1","description":"d1","dependencies":["0"],"orderIndex":"1"},
		{"title":"t2","dependencies":[],"orderIndex":2.0}]`
	var tasks []TaskDefinition
	if err := json.Unmarshal([]byte(raw), &tasks); err != nil {
		t.Fatalf("quoted/float numbers should be accepted: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("got %d tasks, want 2", len(tasks))
	}
	if tasks[0].OrderIndex != 1 || len(tasks[0].Dependencies) != 1 || tasks[0].Dependencies[0] != 0 {
		t.Fatalf("task 0 parsed wrong: %+v", tasks[0])
	}
	if tasks[1].OrderIndex != 2 || len(tasks[1].Dependencies) != 0 {
		t.Fatalf("task 1 parsed wrong: %+v", tasks[1])
	}
}

func TestParseTasks_StringNumbers(t *testing.T) {
	tasks, err := ParseTasks(`[{"title":"a","description":"b","effort":"s","complexity":"low","dependencies":["1"],"orderIndex":"0"}]`)
	if err != nil {
		t.Fatalf("ParseTasks should accept quoted numbers: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(tasks))
	}
	// orderIndex "0" is the zero value, so ParseTasks fills in the positional default.
	if tasks[0].OrderIndex != 0 {
		t.Fatalf("orderIndex parsed wrong: %d", tasks[0].OrderIndex)
	}
	if len(tasks[0].Dependencies) != 1 || tasks[0].Dependencies[0] != 1 {
		t.Fatalf("dependencies parsed wrong: %v", tasks[0].Dependencies)
	}
}

func TestTaskDefinition_RejectsNonNumeric(t *testing.T) {
	var tasks []TaskDefinition
	if err := json.Unmarshal([]byte(`[{"title":"a","orderIndex":"abc"}]`), &tasks); err == nil {
		t.Fatal("expected an error for a non-numeric orderIndex")
	}
}
