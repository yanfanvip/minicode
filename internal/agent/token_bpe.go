package agent

import (
	"log/slog"
	"sync"

	"github.com/tiktoken-go/tokenizer"
)

// bpeOnce lazily initializes the shared BPE tokenizer. The codec embeds its
// vocabulary (no network); any failure permanently falls back to the
// character heuristic below — estimation must never block or fail a turn.
var bpeOnce sync.Once

var bpeCodec tokenizer.Codec

func bpeTokenizer() tokenizer.Codec {
	bpeOnce.Do(func() {
		// cl100k_base is closest to the tokenizers used by DeepSeek/Qwen/MiMo
		// style models and over-estimates CJK slightly (safe for window
		// budgeting; GlobalTokenCalibrator removes the residual bias).
		c, err := tokenizer.Get(tokenizer.Cl100kBase)
		if err != nil {
			slog.Warn("bpe tokenizer unavailable, using char heuristic", "err", err)
			return
		}
		bpeCodec = c
	})
	return bpeCodec
}
