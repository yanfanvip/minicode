package agent

import (
	"strings"
	"testing"
)

// --- ThinkingLoopDetector ---

func TestThinkingLoopCheck_PeriodicRepeat(t *testing.T) {
	// 短片段（<20 字）连续重复 ≥5 次应判定死循环。
	text := strings.Repeat("我需要读取文件确认内容", 6)
	looping, reason := ThinkingLoopCheck(text)
	if !looping {
		t.Fatalf("periodic repeat not detected, reason=%q", reason)
	}
}

func TestThinkingLoopCheck_PeriodicRepeatLongSegment(t *testing.T) {
	// 长片段（≥20 字）连续重复 ≥3 次应判定死循环。
	seg := "接下来我要重新分析这个问题的各个组成部分并逐一检查是否存在遗漏"
	looping, _ := ThinkingLoopCheck(strings.Repeat(seg, 3))
	if !looping {
		t.Fatal("long segment repeat not detected")
	}
}

func TestThinkingLoopCheck_NormalTextNotLooping(t *testing.T) {
	// 正常的长思考（内容各异）不应误报。
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		sb.WriteString("第")
		sb.WriteString(string(rune('a' + i%26)))
		sb.WriteString("步需要分析函数 f")
		sb.WriteString(strings.Repeat("x", i%17))
		sb.WriteString(" 的行为并记录结论。")
	}
	if looping, reason := ThinkingLoopCheck(sb.String()); looping {
		t.Fatalf("false positive on normal text: %s", reason)
	}
}

func TestThinkingLoopCheck_PunctuationBurstNotLooping(t *testing.T) {
	// 纯标点连发（「。。。。」）不应判定为循环。
	text := strings.Repeat("。", 200)
	if looping, _ := ThinkingLoopCheck(text); looping {
		t.Fatal("punctuation burst must not be a loop")
	}
}

func TestThinkingLoopCheck_BlockRepeat(t *testing.T) {
	// 1000+ 字整段重复应被大块检测捕获。
	block := strings.Repeat("这里是一段很长的思考内容，用来验证大块重复检测。", 40) // >1000 字
	text := block + block
	looping, _ := ThinkingLoopCheck(text)
	if !looping {
		t.Fatal("block repeat not detected")
	}
}

func TestThinkingLoopDetector_ChecksEvery1000Chars(t *testing.T) {
	d := NewThinkingLoopDetector()
	seg := strings.Repeat("重复的思考片段", 4) // 24 字片段
	// 前 1000 字内不应触发检查（sinceCheck 未满）。
	var fed strings.Builder
	for fed.Len() < ThinkingLoopCheckInterval*3 {
		fed.WriteString(seg)
		if looping, _ := d.Add(seg); looping {
			return // 检测到即通过
		}
	}
	t.Fatal("detector never flagged repetitive input after 3000+ chars")
}

func TestThinkingLoopDetector_ShortInputNoCheck(t *testing.T) {
	d := NewThinkingLoopDetector()
	if looping, _ := d.Add("短思考"); looping {
		t.Fatal("short input must not trigger")
	}
}

// --- ToolLoopDetector ---

func pendingCalls(name, input string, n int) []pendingToolCall {
	calls := make([]pendingToolCall, n)
	for i := range calls {
		calls[i] = pendingToolCall{Name: name, Input: []byte(input)}
	}
	return calls
}

func TestToolLoopDetector_IdenticalCallStreak(t *testing.T) {
	d := NewToolLoopDetector()
	calls := pendingCalls("read", `{"path":"a.go"}`, 1)
	if looping, _ := d.Observe(calls); looping {
		t.Fatal("round 1 must not loop")
	}
	if looping, _ := d.Observe(calls); looping {
		t.Fatal("round 2 must not loop")
	}
	looping, reason := d.Observe(calls)
	if !looping {
		t.Fatal("round 3 identical calls must be a loop")
	}
	if !strings.Contains(reason, "read") {
		t.Fatalf("reason should mention tool name, got %q", reason)
	}
}

func TestToolLoopDetector_DifferentInputResets(t *testing.T) {
	d := NewToolLoopDetector()
	// 同名但参数不同：同参指纹每轮清零，不会在 3 轮触发（轮数保持低于同名阈值）。
	for i := 0; i < MaxIdenticalToolCallStreak+2; i++ {
		input := `{"path":"f` + string(rune('a'+i)) + `.go"}`
		if looping, _ := d.Observe(pendingCalls("read", input, 1)); looping {
			t.Fatalf("different args at round %d must not loop", i)
		}
	}
}

func TestToolLoopDetector_MixedToolsResetNameStreak(t *testing.T) {
	d := NewToolLoopDetector()
	// 每轮 read + edit 混合且参数各异：既非同参也非「整轮同名」，不构成死循环。
	for i := 0; i < MaxSameToolNameStreak+2; i++ {
		mixed := append(
			pendingCalls("read", `{"path":"a`+string(rune('a'+i))+`"}`, 1),
			pendingCalls("edit", `{"path":"b`+string(rune('a'+i))+`"}`, 1)...,
		)
		if looping, _ := d.Observe(mixed); looping {
			t.Fatalf("mixed tools round %d must not loop", i)
		}
	}
}

func TestToolLoopDetector_SameNameStreak(t *testing.T) {
	d := NewToolLoopDetector()
	// 整轮只有 bash 但参数不同：连续 8 轮触发同名死循环。
	for i := 0; i < MaxSameToolNameStreak-1; i++ {
		input := `{"command":"ls ` + string(rune('a'+i)) + `"}`
		if looping, _ := d.Observe(pendingCalls("bash", input, 1)); looping {
			t.Fatalf("round %d must not loop yet", i)
		}
	}
	input := `{"command":"ls z"}`
	looping, reason := d.Observe(pendingCalls("bash", input, 1))
	if !looping {
		t.Fatal("same-name streak must loop at threshold")
	}
	if !strings.Contains(reason, "bash") {
		t.Fatalf("reason should mention bash, got %q", reason)
	}
}

func TestToolLoopDetector_EmptyReset(t *testing.T) {
	d := NewToolLoopDetector()
	calls := pendingCalls("read", `{"path":"a.go"}`, 1)
	d.Observe(calls)
	d.Observe(calls)
	d.Observe(nil) // 文本轮清空
	if looping, _ := d.Observe(calls); looping {
		t.Fatal("streak must reset after empty round")
	}
}

func TestLoopDetectorConstants(t *testing.T) {
	if ThinkingLoopCheckInterval != 1000 {
		t.Errorf("ThinkingLoopCheckInterval = %d, want 1000", ThinkingLoopCheckInterval)
	}
	if MaxIdenticalToolCallStreak <= 1 {
		t.Errorf("MaxIdenticalToolCallStreak = %d, want > 1", MaxIdenticalToolCallStreak)
	}
	if MaxSameToolNameStreak <= 1 {
		t.Errorf("MaxSameToolNameStreak = %d, want > 1", MaxSameToolNameStreak)
	}
}
