package provider

import "testing"

// pushAll 把多段 content 依次送入 splitter，累积 reasoning/text，并返回 Flush 结果。
func pushAll(s *thinkSplitter, chunks ...string) (string, string) {
	var r, x string
	for _, c := range chunks {
		rr, xx := s.Push(c)
		r += rr
		x += xx
	}
	fr, fx := s.Flush()
	return r + fr, x + fx
}

func TestThinkSplit_NoTagsStaysText(t *testing.T) {
	s := &thinkSplitter{}
	in := "这是正文，含 ``` 代码围栏\n\n和空行。"
	r, x := pushAll(s, in)
	if r != "" {
		t.Fatalf("reasoning = %q, want empty (no think tags)", r)
	}
	if x != in {
		t.Fatalf("text = %q, want unchanged", x)
	}
}

func TestThinkSplit_SimpleRoundTrip(t *testing.T) {
	s := &thinkSplitter{}
	r, x := pushAll(s, thinkTagOpen+"思考内容"+thinkTagClose+"正文内容")
	if r != "思考内容" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "正文内容" {
		t.Fatalf("text = %q", x)
	}
}

// 用户痛点：思考内部含代码围栏「```」与两个换行符「\n\n」时，不得被误判为思考结束
// 而把后续思考/正文错位——切分严格按 think 标签边界，与内容字符无关。
func TestThinkSplit_ThinkWithCodeFenceAndBlankLines(t *testing.T) {
	s := &thinkSplitter{}
	chunks := []string{
		thinkTagOpen + "第一段思考\n\n",
		"```go\n",
		"func main() {}\n",
		"```\n\n",
		"第二段思考",
		thinkTagClose + "最终答复",
	}
	r, x := pushAll(s, chunks...)
	wantR := "第一段思考\n\n```go\nfunc main() {}\n```\n\n第二段思考"
	if r != wantR {
		t.Fatalf("reasoning = %q\nwant      = %q", r, wantR)
	}
	if x != "最终答复" {
		t.Fatalf("text = %q", x)
	}
}

// 跨 chunk 的开标签：前半 + 后半拼成完整开标签才触发进入思考。
func TestThinkSplit_OpenTagAcrossChunks(t *testing.T) {
	o := thinkTagOpen
	s := &thinkSplitter{}
	r, x := pushAll(s, "前文", o[:3], o[3:]+"思考", thinkTagClose, "正文")
	if r != "思考" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "前文正文" {
		t.Fatalf("text = %q", x)
	}
}

// 跨 chunk 的闭标签：前半 + 后半拼成完整闭标签才结束思考。
func TestThinkSplit_CloseTagAcrossChunks(t *testing.T) {
	c := thinkTagClose
	s := &thinkSplitter{}
	r, x := pushAll(s, thinkTagOpen+"思考"+c[:4], c[4:]+"正文")
	if r != "思考" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "正文" {
		t.Fatalf("text = %q", x)
	}
}

// 未闭合的 think 块：流结束时剩余全部归思考。
func TestThinkSplit_UnclosedThinkFlushesToReasoning(t *testing.T) {
	s := &thinkSplitter{}
	r, x := pushAll(s, thinkTagOpen+"只有思考，没有正文")
	if r != "只有思考，没有正文" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "" {
		t.Fatalf("text = %q, want empty", x)
	}
}

// 多个 think 块交错。
func TestThinkSplit_MultipleBlocks(t *testing.T) {
	s := &thinkSplitter{}
	r, x := pushAll(s, thinkTagOpen+"思一"+thinkTagClose+"答一"+thinkTagOpen+"思二"+thinkTagClose+"答二")
	if r != "思一思二" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "答一答二" {
		t.Fatalf("text = %q", x)
	}
}

// 正文里含代码围栏和空行但无 think 标签，不得被误切（不误伤纯正文）。
func TestThinkSplit_BacktickBlankLinesNoThinkUntouched(t *testing.T) {
	s := &thinkSplitter{}
	in := "开头\n\n```\ncode\n```\n\n结尾"
	r, x := pushAll(s, in)
	if r != "" {
		t.Fatalf("reasoning = %q, want empty", r)
	}
	if x != in {
		t.Fatalf("text = %q, want unchanged %q", x, in)
	}
}

// <thinking> 标签对。
func TestThinkSplit_ThinkingPair(t *testing.T) {
	s := &thinkSplitter{}
	r, x := pushAll(s, thinkTagOpenAlt+"思考"+thinkTagCloseAlt+"正文")
	if r != "思考" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "正文" {
		t.Fatalf("text = %q", x)
	}
}

// 正文里出现「<think」+ 非标签后续（如 thinkable）、或 think 后空格，均不得误入思考。
func TestThinkSplit_PartialTagLikeTextNotSplit(t *testing.T) {
	s := &thinkSplitter{}
	in := "考虑 thinkable 与 <think 无关的正文"
	r, x := pushAll(s, in)
	if r != "" {
		t.Fatalf("reasoning = %q, want empty (no real tag)", r)
	}
	if x != in {
		t.Fatalf("text = %q, want unchanged %q", x, in)
	}
}

// 思考内容里出现另一变体的闭标签时，不得提前闭合当前思考块：
// <think>...</thinking> 不是合法配对，思考应延续到真正的 </think>。
func TestThinkSplit_MismatchedCloseTagDoesNotClose(t *testing.T) {
	s := &thinkSplitter{}
	r, x := pushAll(s, thinkTagOpen+"思考A"+thinkTagCloseAlt+"仍在思考"+thinkTagClose+"正文")
	if r != "思考A"+thinkTagCloseAlt+"仍在思考" {
		t.Fatalf("reasoning = %q", r)
	}
	if x != "正文" {
		t.Fatalf("text = %q", x)
	}
}
