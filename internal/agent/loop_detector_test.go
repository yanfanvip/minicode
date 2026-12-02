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
	// 同名但参数持续变化：每轮都出现新参数，视为正常探索，永不判循环。
	for i := 0; i < 20; i++ {
		input := `{"path":"f` + string(rune('a'+i)) + `.go"}`
		if looping, _ := d.Observe(pendingCalls("read", input, 1)); looping {
			t.Fatalf("different args at round %d must not loop", i)
		}
	}
}

func TestToolLoopDetector_MixedToolsResetNameStreak(t *testing.T) {
	d := NewToolLoopDetector()
	// 每轮 read + edit 混合且参数各异：既非同参也非「整轮同名」，不构成死循环。
	for i := 0; i < 12; i++ {
		mixed := append(
			pendingCalls("read", `{"path":"a`+string(rune('a'+i))+`"}`, 1),
			pendingCalls("edit", `{"path":"b`+string(rune('a'+i))+`"}`, 1)...,
		)
		if looping, _ := d.Observe(mixed); looping {
			t.Fatalf("mixed tools round %d must not loop", i)
		}
	}
}

func TestToolLoopDetector_SameNameStaleArgsLoop(t *testing.T) {
	d := NewToolLoopDetector()
	// 整轮只有 bash，在两个旧参数间打转（A→B→A→B）：参数不再变化，判定死循环。
	a, b := `{"command":"ls a"}`, `{"command":"ls b"}`
	seq := []string{a, b}
	for i := 0; i < MaxStaleArgStreak+1; i++ {
		if looping, _ := d.Observe(pendingCalls("bash", seq[i%2], 1)); looping {
			t.Fatalf("round %d must not loop yet", i)
		}
	}
	looping, reason := d.Observe(pendingCalls("bash", seq[(MaxStaleArgStreak+1)%2], 1))
	if !looping {
		t.Fatal("stale-args streak must loop at threshold")
	}
	if !strings.Contains(reason, "bash") {
		t.Fatalf("reason should mention bash, got %q", reason)
	}
}

func TestToolLoopDetector_RevisitWithNewArgsNotLoop(t *testing.T) {
	d := NewToolLoopDetector()
	// 偶尔回头重读旧文件，但每轮夹杂新参数：不算打转。
	seq := []string{`{"path":"a"}`, `{"path":"b"}`, `{"path":"a"}`, `{"path":"c"}`, `{"path":"a"}`, `{"path":"d"}`}
	for i, input := range seq {
		if looping, _ := d.Observe(pendingCalls("read", input, 1)); looping {
			t.Fatalf("round %d must not loop (new args keep appearing)", i)
		}
	}
}

func TestToolLoopDetector_MixedOldNewArgsNotLoop(t *testing.T) {
	d := NewToolLoopDetector()
	// 同轮内新旧参数混合（每轮一个旧参数+一个新参数）：只要出现新参数就
	// 视为探索，重置打转计数。注意旧参数不连续 3 轮出现，避开同参规则。
	rounds := [][]string{
		{`{"path":"a"}`, `{"path":"b"}`},
		{`{"path":"b"}`, `{"path":"c"}`},
		{`{"path":"c"}`, `{"path":"d"}`},
		{`{"path":"d"}`, `{"path":"e"}`},
		{`{"path":"e"}`, `{"path":"f"}`},
	}
	for i, inputs := range rounds {
		var calls []pendingToolCall
		for _, input := range inputs {
			calls = append(calls, pendingCalls("read", input, 1)...)
		}
		if looping, _ := d.Observe(calls); looping {
			t.Fatalf("round %d must not loop (mixed old/new args)", i)
		}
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

// 回归：空名工具调用（上游误解析产物，工具名为空串）曾因 name=="" 哨兵
// 冲突跳过 seenArgs 初始化，Observe 内向 nil map 赋值 panic（「会话异常中断:
// assignment to entry in nil map」）。空名单工具轮、空名与正常名混轮、
// 混合轮后紧接空名轮，均不得 panic 且跟踪状态保持一致。
func TestToolLoopDetector_EmptyToolNameNoPanic(t *testing.T) {
	d := NewToolLoopDetector()
	// 单个空名调用一轮：旧代码在第一轮就 panic。
	if looping, _ := d.Observe(pendingCalls("", `{}`, 1)); looping {
		t.Fatal("empty-name round 1 must not loop")
	}
	// 连续空名轮同样不应 panic（同参连续达阈值时应能正常报循环）。
	for i := 0; i < MaxIdenticalToolCallStreak+2; i++ {
		d.Observe(pendingCalls("", `{}`, 1))
	}

	// 空名 + 正常名混轮：走 sameName=false 分支清空状态。
	d = NewToolLoopDetector()
	mixed := append(pendingCalls("", `{}`, 1), pendingCalls("read", `{"path":"a"}`, 1)...)
	if looping, _ := d.Observe(mixed); looping {
		t.Fatal("mixed empty-name round must not loop")
	}
	// 混合轮把 seenArgs 清成 nil，紧接空名单工具轮：曾是 nil map 赋值点。
	if looping, _ := d.Observe(pendingCalls("", `{}`, 1)); looping {
		t.Fatal("empty-name round after mixed round must not loop")
	}

	// Reset 后空名轮（seenArgs==nil + name 与零值相等）同样安全。
	d = NewToolLoopDetector()
	d.Reset()
	if looping, _ := d.Observe(pendingCalls("", `{}`, 1)); looping {
		t.Fatal("empty-name round after reset must not loop")
	}
}

func TestLoopDetectorConstants(t *testing.T) {
	if ThinkingLoopCheckInterval != 1000 {
		t.Errorf("ThinkingLoopCheckInterval = %d, want 1000", ThinkingLoopCheckInterval)
	}
	if MaxIdenticalToolCallStreak <= 1 {
		t.Errorf("MaxIdenticalToolCallStreak = %d, want > 1", MaxIdenticalToolCallStreak)
	}
	if MaxStaleArgStreak <= 0 {
		t.Errorf("MaxStaleArgStreak = %d, want > 0", MaxStaleArgStreak)
	}
}
