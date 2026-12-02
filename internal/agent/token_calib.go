package agent

import "sync"

// tokenCalibrator keeps a per-model ratio between the static token estimator
// and the provider's actual input-token count (usage.prompt_tokens). Tokenizers
// vary widely on CJK and code, so a stable per-model factor removes most of
// that bias: tier thresholds are declared in provider tokens (derived from the
// real context window) while estimates live on the heuristic's scale.
//
// The ratio is smoothed with an exponential moving average and clamped so a
// single pathological response cannot poison the calibration. Shared across
// loops (process-wide) so every session benefits from earlier observations.
type tokenCalibrator struct {
	mu    sync.Mutex
	scale map[string]float64
}

const (
	// tokenCalibMinEstimate skips calibration from tiny requests where the
	// ratio is dominated by fixed overheads and rounding noise.
	tokenCalibMinEstimate = 2000
	// tokenCalibMinScale / tokenCalibMaxScale clamp the learned factor.
	tokenCalibMinScale = 0.3
	tokenCalibMaxScale = 3.0
	// tokenCalibEMAAlpha is the weight of each new observation.
	tokenCalibEMAAlpha = 0.3
)

// GlobalTokenCalibrator is the process-wide estimator calibration.
var GlobalTokenCalibrator = newTokenCalibrator()

func newTokenCalibrator() *tokenCalibrator {
	return &tokenCalibrator{scale: make(map[string]float64)}
}

// Scale returns the estimate→actual multiplier for modelID (1.0 until the
// first observation). Apply it to estimator output to land on the provider's
// token scale.
func (c *tokenCalibrator) Scale(modelID string) float64 {
	if c == nil {
		return 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.scale[modelID]; ok {
		return s
	}
	return 1
}

// Observe records one request's estimated vs actual input tokens. No-op for
// nil calibrators, empty model IDs or noisy samples (see tokenCalibMinEstimate).
func (c *tokenCalibrator) Observe(modelID string, estimated, actual int) {
	if c == nil || modelID == "" || estimated < tokenCalibMinEstimate || actual <= 0 {
		return
	}
	ratio := float64(actual) / float64(estimated)
	if ratio < tokenCalibMinScale {
		ratio = tokenCalibMinScale
	}
	if ratio > tokenCalibMaxScale {
		ratio = tokenCalibMaxScale
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.scale[modelID]; ok {
		c.scale[modelID] = old*(1-tokenCalibEMAAlpha) + ratio*tokenCalibEMAAlpha
	} else {
		c.scale[modelID] = ratio
	}
}
