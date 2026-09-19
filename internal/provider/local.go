package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/options"
	"github.com/knights-analytics/hugot/pipelines"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/provider/embedmodel"
)

// maxEmbedGoProcs caps GOMAXPROCS while the GoMLX simplego backend is active.
// The backend spawns 2*GOMAXPROCS parallel workers for tensor math; on large
// machines this can consume all cores and grow heap by >1 GB/min.  Limiting
// the CPU budget keeps inference responsive without starving the rest of the
// application.  Set via environment variable MINICODE_EMBED_MAXPROCS.
var maxEmbedGoProcs = func() int {
	if v := os.Getenv("MINICODE_EMBED_MAXPROCS"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			return n
		}
	}
	return 2 // sensible default: 2 OS threads → ≤4 GoMLX workers
}()

// httpClient is the shared HTTP client used for the one-time model download.
// It has a generous timeout because the ONNX weights are ~90 MB.
var httpClient = &http.Client{Timeout: 10 * time.Minute}

// ---------------------------------------------------------------------------
// Process-level singleton for LocalEmbedder
// ---------------------------------------------------------------------------

var (
	globalEmbedder     *LocalEmbedder
	globalEmbedderOnce sync.Once
)

// GlobalLocalEmbedder returns the process-wide unique LocalEmbedder instance.
// The instance is created lazily on first call. All Embed() calls on the
// returned instance are serialized via an internal mutex, so concurrent
// goroutines queue in order.
func GlobalLocalEmbedder() *LocalEmbedder {
	globalEmbedderOnce.Do(func() {
		globalEmbedder = newLocalEmbedder(paths.EmbedModelDir())
	})
	return globalEmbedder
}

// EnsureGlobalEmbedderModel guarantees the global embedder's model weights
// are on disk (downloading on first use). Safe to call multiple times;
// only the first invocation performs work.
func EnsureGlobalEmbedderModel(ctx context.Context) error {
	return GlobalLocalEmbedder().EnsureModelDownloaded(ctx)
}

// LocalEmbedder is a provider.Embedder implementation that runs a
// sentence-embedding model entirely in-process — no API key, no network
// call (after the one-time model download), no separate model server.
//
// The small tokenizer/config assets are embedded in the binary (see
// internal/provider/embedmodel) and lazily materialized to a cache directory
// on first use. The large ONNX weight file (~90 MB) is downloaded from
// hf-mirror.com on first use rather than embedded, so the distributable binary
// stays small — the large ONNX weight file is downloaded on first use instead.
//
// It first tries the XLA+CUDA backend (GPU) and falls back to the pure-Go
// simplego backend (CPU). The default model is BAAI/bge-small-zh-v1.5,
// producing 512-dim embeddings optimized for Chinese text.
type LocalEmbedder struct {
	id      string
	model   string
	baseDir string // cache directory where the model is materialized

	once     sync.Once
	initErr  error
	session  *hugot.Session
	pipeline *pipelines.FeatureExtractionPipeline
	mu       sync.Mutex // serializes inference calls (the Go backend is not goroutine-safe)
}

// EmbedModelID is the default model identifier returned by EmbedModel().
const EmbedModelID = "bge-small-zh-v1.5"

const localProviderID = "local"

// newLocalEmbedder is the internal constructor used by GlobalLocalEmbedder().
func newLocalEmbedder(cacheDir string) *LocalEmbedder {
	return &LocalEmbedder{
		id:      localProviderID,
		model:   embedmodel.ModelName,
		baseDir: cacheDir,
	}
}

// NewLocalEmbedder creates a LocalEmbedder. cacheDir overrides the default
// materialization location (~/.minicode/embed-model) when non-empty.
//
// Deprecated: Use GlobalLocalEmbedder() to obtain the process-wide singleton.
// This function remains only for backward compatibility with BuildEmbedder
// which may specify a custom cacheDir (currently never does).
func NewLocalEmbedder(cacheDir string) *LocalEmbedder {
	if cacheDir == "" {
		return GlobalLocalEmbedder()
	}
	return newLocalEmbedder(cacheDir)
}

// init materializes the embedded tokenizer assets to baseDir, ensures the ONNX
// model is present (downloading it on first use), and builds the Hugot
// pipeline. It is idempotent (guarded by once) and safe for concurrent use.
func (e *LocalEmbedder) init(ctx context.Context) error {
	e.once.Do(func() {
		e.initErr = e.initLocked(ctx)
	})
	return e.initErr
}

// EnsureModelDownloaded guarantees the local embedder's model weights are
// present on disk (downloading them on first use and verifying the SHA-256)
// but does NOT build the inference pipeline. It is meant for a startup
// preflight: call it once at server boot so the one-time ~90 MB download
// completes before the server accepts requests.
//
// It is idempotent: a sidecar marker records the verified hash so subsequent
// calls skip both the download and the full-file hash check, returning
// immediately. Safe to call concurrently with init/Embed on another instance
// sharing the same cache directory (file writes are idempotent and the final
// rename is atomic).
func (e *LocalEmbedder) EnsureModelDownloaded(ctx context.Context) error {
	t0 := time.Now()
	if err := e.prepareModel(ctx); err != nil {
		return err
	}
	slog.Debug("local embedder: model ready", "duration", time.Since(t0))
	return nil
}

// EnsureLocalEmbedderModel is a convenience wrapper that delegates to the
// process-level singleton.
//
// Deprecated: Use EnsureGlobalEmbedderModel instead.
func EnsureLocalEmbedderModel(ctx context.Context) error {
	return EnsureGlobalEmbedderModel(ctx)
}

func (e *LocalEmbedder) initLocked(ctx context.Context) error {
	if err := e.prepareModel(ctx); err != nil {
		return err
	}
	return e.buildPipeline(ctx)
}

// prepareModel materializes the embedded tokenizer assets to baseDir and
// ensures the ONNX weight file is present, downloading it on first use and
// verifying its SHA-256. It does NOT build the inference pipeline, so it can be
// reused both by the lazy init path (which then builds the pipeline) and by the
// startup preflight (which only needs the file on disk). Idempotent: a sidecar
// marker records the verified hash so subsequent calls skip the download.
func (e *LocalEmbedder) prepareModel(ctx context.Context) error {
	if err := os.MkdirAll(e.baseDir, 0o755); err != nil {
		return fmt.Errorf("local embedder: create cache dir: %w", err)
	}

	// Materialize the small embedded assets (tokenizer/config). These are tiny
	// (~700 KB) so we always write them; they double as a freshness marker.
	slog.Debug("local embedder: materializing embedded tokenizer assets", "dir", e.baseDir)
	for _, name := range embedmodel.AssetNames {
		dest := filepath.Join(e.baseDir, name)
		if err := os.WriteFile(dest, embedmodel.ReadAsset(name), 0o644); err != nil {
			return fmt.Errorf("local embedder: write %s: %w", name, err)
		}
	}

	// Ensure the large ONNX model is present. Download it on first use; verify
	// integrity by SHA-256. A sidecar marker records the verified hash so
	// subsequent runs skip both the download and the (relatively expensive)
	// full-file hash check.
	modelPath := filepath.Join(e.baseDir, embedmodel.ModelFileName)
	markerPath := filepath.Join(e.baseDir, ".minicode-model.sha256")
	if existing, err := os.ReadFile(markerPath); err == nil &&
		string(existing) == embedmodel.ModelSHA256 {
		if _, statErr := os.Stat(modelPath); statErr == nil {
			slog.Debug("local embedder: using cached model", "dir", e.baseDir)
			return nil
		}
	}

	if err := e.ensureModel(ctx, modelPath); err != nil {
		return err
	}
	if err := os.WriteFile(markerPath, []byte(embedmodel.ModelSHA256), 0o644); err != nil {
		slog.Warn("local embedder: failed to write model marker", "err", err)
	}
	return nil
}

// ensureModel downloads the ONNX weights to modelPath, streaming to a temp
// file and verifying the SHA-256 before atomically renaming into place. It
// respects context cancellation.
func (e *LocalEmbedder) ensureModel(ctx context.Context, modelPath string) error {
	slog.Debug("local embedder: downloading model weights", "url", embedmodel.ModelURL, "dir", e.baseDir)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, embedmodel.ModelURL, nil)
	if err != nil {
		return fmt.Errorf("local embedder: build download request: %w", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("local embedder: download model: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("local embedder: download model: HTTP %d", resp.StatusCode)
	}

	tmpPath := modelPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("local embedder: create temp model file: %w", err)
	}

	hasher := sha256.New()
	start := time.Now()
	n, err := io.Copy(io.MultiWriter(f, hasher), resp.Body)
	if err != nil {
		f.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("local embedder: write model: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("local embedder: close model file: %w", err)
	}

	got := hex.EncodeToString(hasher.Sum(nil))
	if got != embedmodel.ModelSHA256 {
		os.Remove(tmpPath)
		return fmt.Errorf("local embedder: model checksum mismatch: got %s, want %s", got, embedmodel.ModelSHA256)
	}
	if err := os.Rename(tmpPath, modelPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("local embedder: move model into place: %w", err)
	}
	slog.Debug("local embedder: model downloaded",
		"bytes", n, "duration", time.Since(start), "path", modelPath)
	return nil
}

// buildPipeline creates the Hugot session and inference pipeline.
//
// Backend selection order:
//  1. If MINICODE_EMBED_BACKEND=xla  → try XLA+CUDA (GPU), fail hard
//  2. If MINICODE_EMBED_BACKEND=cpu  → force simplego (CPU only)
//  3. Otherwise (default)            → try XLA+CUDA first, fallback to simplego
//
// The GoMLX simplego backend is pure-Go and CGO-free; XLA requires CGO and
// the PJRT CUDA plugin (auto-downloaded by GoMLX on first use).
func (e *LocalEmbedder) buildPipeline(ctx context.Context) error {
	backend := os.Getenv("MINICODE_EMBED_BACKEND")

	switch backend {
	case "cpu":
		return e.buildSimpleGoPipeline(ctx)
	case "xla":
		return e.buildXLAPipeline(ctx)
	default:
		// Auto-detect: try GPU first, fallback to CPU.
		if err := e.buildXLAPipeline(ctx); err != nil {
			slog.Warn("local embedder: XLA+CUDA unavailable, falling back to CPU",
				"err", err)
			return e.buildSimpleGoPipeline(ctx)
		}
		return nil
	}
}

// buildXLAPipeline creates a Hugot session using the XLA backend with CUDA
// acceleration (NVIDIA GPU). Requires CGO and the PJRT CUDA plugin.
func (e *LocalEmbedder) buildXLAPipeline(ctx context.Context) error {
	origProcs := runtime.GOMAXPROCS(maxEmbedGoProcs)
	slog.Info("local embedder: trying XLA+CUDA backend", "GOMAXPROCS", maxEmbedGoProcs)

	session, err := hugot.NewXLASession(ctx, options.WithCuda(nil))
	if err != nil {
		runtime.GOMAXPROCS(origProcs)
		return fmt.Errorf("xla+cuda session: %w", err)
	}

	pipeline, err := hugot.NewPipeline(session, hugot.FeatureExtractionConfig{
		ModelPath: e.baseDir,
		Name:      "minicode-embeddings",
	})
	if err != nil {
		runtime.GOMAXPROCS(origProcs)
		_ = session.Destroy()
		return fmt.Errorf("xla pipeline: %w", err)
	}

	e.session = session
	e.pipeline = pipeline

	// Warm up: run a single dummy inference so the JIT compiler finishes
	// its one-time graph compilation under the capped parallelism.
	if _, werr := e.pipeline.RunPipeline(ctx, []string{"hello"}); werr != nil {
		slog.Warn("local embedder: XLA warmup inference failed (non-fatal)", "err", werr)
	}
	runtime.GOMAXPROCS(origProcs)

	slog.Info("local embedder ready (GPU/XLA)", "model", e.model, "dim", embedmodel.EmbeddingDim, "dir", e.baseDir)
	return nil
}

// buildSimpleGoPipeline creates a Hugot session using the pure-Go simplego
// backend (CPU-only, CGO-free).
func (e *LocalEmbedder) buildSimpleGoPipeline(ctx context.Context) error {
	origProcs := runtime.GOMAXPROCS(maxEmbedGoProcs)
	slog.Info("local embedder: using simplego CPU backend", "GOMAXPROCS", maxEmbedGoProcs)

	session, err := hugot.NewGoSession(ctx)
	if err != nil {
		runtime.GOMAXPROCS(origProcs)
		return fmt.Errorf("local embedder: create session: %w", err)
	}
	e.session = session

	pipeline, err := hugot.NewPipeline(session, hugot.FeatureExtractionConfig{
		ModelPath: e.baseDir,
		Name:      "minicode-embeddings",
	})
	if err != nil {
		runtime.GOMAXPROCS(origProcs)
		_ = session.Destroy()
		e.session = nil
		return fmt.Errorf("local embedder: build pipeline: %w", err)
	}
	e.pipeline = pipeline

	// Warm up: run a single dummy inference so the GoMLX JIT compiler
	// finishes its one-time graph compilation under the capped parallelism.
	// Without this, the first real Embed() call would still trigger the
	// expensive compilation at full GOMAXPROCS after we restore it.
	if _, werr := e.pipeline.RunPipeline(ctx, []string{"hello"}); werr != nil {
		slog.Warn("local embedder: warmup inference failed (non-fatal)", "err", werr)
	}
	runtime.GOMAXPROCS(origProcs)

	slog.Info("local embedder ready (CPU/simplego)", "model", e.model, "dim", embedmodel.EmbeddingDim, "dir", e.baseDir)
	return nil
}

// Embed returns embedding vectors for the given inputs. It lazily initializes
// the model on first call. Inference is serialized because the pure-Go GoMLX
// backend is not safe for concurrent use from multiple goroutines.
func (e *LocalEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if err := e.init(ctx); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	// Temporarily cap GOMAXPROCS to limit GoMLX worker parallelism during
	// inference.  See buildPipeline for rationale.
	origProcs := runtime.GOMAXPROCS(maxEmbedGoProcs)
	defer runtime.GOMAXPROCS(origProcs)

	truncated := make([]string, len(inputs))
	for i, input := range inputs {
		truncated[i] = embedmodel.TruncateInput(input)
	}

	result, err := e.pipeline.RunPipeline(ctx, truncated)
	if err != nil {
		return nil, fmt.Errorf("local embedder: inference: %w", err)
	}
	vecs := make([][]float32, len(inputs))
	for i, emb := range result.Embeddings {
		// Guarantee the declared dimension even if the model returns a padded slice.
		if len(emb) >= embedmodel.EmbeddingDim {
			vecs[i] = emb[:embedmodel.EmbeddingDim]
		} else {
			vecs[i] = emb
		}
	}
	return vecs, nil
}

// EmbedModel returns the identifier of the model used for embeddings.
func (e *LocalEmbedder) EmbedModel() string {
	return e.model
}

// --- provider.Provider (minimal, so it can live in the registry) ---

// ID returns the provider identifier.
func (e *LocalEmbedder) ID() string { return e.id }

// Models returns an empty model list: the local embedder is embedding-only
// and not selectable as a chat provider.
func (e *LocalEmbedder) Models() []ModelInfo { return nil }

// StreamChat is not supported — the local embedder is embedding-only.
func (e *LocalEmbedder) StreamChat(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error) {
	return nil, fmt.Errorf("local embedder does not support chat")
}

// Close releases the Hugot session and model resources. Safe to call
// multiple times.
func (e *LocalEmbedder) Close() error {
	if e.session != nil {
		return e.session.Destroy()
	}
	return nil
}