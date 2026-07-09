package embedmodel

// MaxInputRunes is the hard cap on embedding input length for bge-small-zh-v1.5.
// The model supports 512 tokens (max_position_embeddings); we stay below that
// because metadata and subword tokenization can expand the token count slightly.
const MaxInputRunes = 480

// TruncateInput shortens text to at most MaxInputRunes runes.
func TruncateInput(text string) string {
	runes := []rune(text)
	if len(runes) <= MaxInputRunes {
		return text
	}
	return string(runes[:MaxInputRunes])
}
