package provider

import "testing"

// TestKeepOriginalSentImages pins the tri-state semantics of the P4 image
// cache switch: off (default) always degrades, auto keeps only when the
// endpoint has a usable prefix cache, on always keeps.
func TestKeepOriginalSentImages(t *testing.T) {
	cases := []struct {
		name  string
		id    string
		wire  string
		mode  string
		keep  bool
	}{
		{"默认 off 降级（openai_compat）", "custom/a", WireOpenAICompat, ImageCacheOff, false},
		{"空模式视作 off", "custom/a", WireOpenAICompat, "", false},
		{"auto 且有前缀缓存→保留", "custom/a", WireOpenAICompat, ImageCacheAuto, true},
		{"auto 且 llamacpp 无缓存→降级", "custom/a", "llamacpp", ImageCacheAuto, false},
		{"on 强制保留", "custom/a", WireOpenAICompat, ImageCacheOn, true},
		{"on 也覆盖 llamacpp", "custom/a", "llamacpp", ImageCacheOn, true},
		{"on 强制保留（preset 型）", "deepseek", "deepseek", ImageCacheOn, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := NewCompatibleProvider(c.id, "key", "http://x/v1", c.wire)
			p.SetImageCache(c.mode)
			if got := KeepOriginalSentImages(p); got != c.keep {
				t.Fatalf("KeepOriginalSentImages = %v, want %v (mode=%q wire=%q)", got, c.keep, c.mode, c.wire)
			}
		})
	}
}

// TestKeepOriginalSentImages_NonOpenAIProvider guards the type assertion:
// providers without the tri-state control must behave as "off".
func TestKeepOriginalSentImages_NonOpenAIProvider(t *testing.T) {
	if KeepOriginalSentImages(nil) {
		t.Fatal("nil provider must not keep images")
	}
	type stub struct{ Provider }
	if KeepOriginalSentImages(stub{}) {
		t.Fatal("provider without the image-cache control must not keep images")
	}
}

// TestPromptCacheCapable pins the auto-mode capability table: llama.cpp local
// sessions have no cross-request prefix cache, everything remote does.
func TestPromptCacheCapable(t *testing.T) {
	llama := NewCompatibleProvider("custom/l", "", "http://localhost:11434/v1", "llamacpp")
	if PromptCacheCapable(llama) {
		t.Fatal("llamacpp must report no usable prefix cache")
	}
	for _, wire := range []string{WireOpenAICompat, "deepseek", "mimo", "qianfan"} {
		p := NewCompatibleProvider("custom/x", "", "http://x/v1", wire)
		if !PromptCacheCapable(p) {
			t.Fatalf("wire %q must report a usable prefix cache", wire)
		}
	}
}
