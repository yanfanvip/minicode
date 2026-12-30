package provider

// Image-cache tri-state values for the "keep already-sent images verbatim
// within a turn" control (see OpenAIProvider.imageCache).
const (
	ImageCacheOff  = "off"
	ImageCacheAuto = "auto"
	ImageCacheOn   = "on"
)

// imageCacheProvider is implemented by providers that expose the tri-state
// image-cache control.
type imageCacheProvider interface {
	ImageCacheMode() string
}

// imageCacheSetter is implemented by providers that accept the tri-state
// image-cache control (mirror of ReasoningContextSetter).
type imageCacheSetter interface {
	SetImageCache(mode string)
}

// ImageCacheMode returns the configured tri-state mode ("off" when unset or
// the provider does not implement the control).
func (p *OpenAIProvider) ImageCacheMode() string {
	switch p.imageCache {
	case ImageCacheAuto, ImageCacheOn:
		return p.imageCache
	default:
		return ImageCacheOff
	}
}

// PromptCacheCapable reports whether the endpoint has a usable cross-request
// prefix cache that makes re-sending an already-seen image cheap (cache-read
// pricing instead of fresh vision tokens).
//
// - llama.cpp local sessions keep no cross-request prefix cache, so repeated
//   images are billed as fresh input every step — never keep them there.
// - Every remote OpenAI-compatible gateway either honors cache_control (all
//   presets except real openai) or does its own automatic prefix caching
//   (api.openai.com) — both give cache-read pricing on a stable prefix.
func PromptCacheCapable(p Provider) bool {
	op, ok := p.(*OpenAIProvider)
	if !ok {
		return false
	}
	return op.presetType != "llamacpp"
}

// KeepOriginalSentImages reports whether already-sent images within the
// current turn should be kept verbatim (re-sent each step at cache-read
// pricing) instead of being degraded to text placeholders.
//
//	off  → always degrade (previous behavior, the default)
//	auto → keep only when the endpoint has a usable prefix cache
//	on   → always keep
func KeepOriginalSentImages(p Provider) bool {
	mode := ImageCacheOff
	if ic, ok := p.(imageCacheProvider); ok {
		switch ic.ImageCacheMode() {
		case ImageCacheAuto, ImageCacheOn:
			mode = ic.ImageCacheMode()
		}
	}
	switch mode {
	case ImageCacheOn:
		return true
	case ImageCacheAuto:
		return PromptCacheCapable(p)
	default:
		return false
	}
}
