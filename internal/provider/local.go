package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/options"
	"github.com/knights-analytics/hugot/pipelines"
	"github.com/prasenjeet-symon/minicode/internal/bundle"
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
// It uses the pure-Go simplego backend (CPU-only, CGO-free). The default
// model is BAAI/bge-small-zh-v1.5, producing 512-dim embeddings optimized
// for Chinese text.
type LocalEmbedder struct {
	id      string
	model   string
	baseDir string // cache directory where the model is materialized

	// mu serializes inference calls and guards the pipeline lifecycle: the
	// Go backend is not goroutine-safe, and the ORT session may be torn
	// down by the idle reaper while another goroutine waits to embed.
	mu        sync.Mutex
	initErr   error // sticky init failure (kept for process lifetime)
	inited    bool  // pipeline currently built
	session   *hugot.Session
	pipeline  *pipelines.FeatureExtractionPipeline
	idleTimer *time.Timer
	idleGen   uint64
}

const (
	// embedBatchLimit caps how many inputs go through one RunPipeline call.
	// ONNX Runtime's activation workspace scales with batch size and is not
	// returned to the OS afterwards: a single 500-input batch pinned ~6.5 GB
	// of anonymous RSS (measured), so large batches are chunked.
	embedBatchLimit = 16
	// idleReleaseInterval tears down the ORT session after this much inactivity.
	// The session holds the model weights plus the allocator arena (~150 MB
	// RSS); releasing it lets idle servers shrink back, at the cost of a
	// ~1 s rebuild on the next embed.
	idleReleaseInterval = 10 * time.Minute
)

// EmbedModelID is the default model identifier returned by EmbedModel().
// It is platform-dependent: int8 on Linux (ORT backend), fp32 elsewhere.
const EmbedModelID = embedmodel.ModelName

const localProviderID = "local"

// newLocalEmbedder is the internal constructor used by GlobalLocalEmbedder().
func newLocalEmbedder(cacheDir string) *LocalEmbedder {
	return &LocalEmbedder{
		id:      localProviderID,
		model:   embedmodel.ModelName,
		baseDir: cacheDir,
	}
}

// init materializes the embedded tokenizer assets to baseDir, ensures the ONNX
// model is present (downloading it on first use), and builds the Hugot
// pipeline. Re-entrant: the idle reaper may tear the session down, so each
// embed re-checks and rebuilds as needed. Safe for concurrent use (guarded by
// mu). initErr is sticky for the process lifetime: a failure that survives
// removal of the cached model is not retried on every call.
func (e *LocalEmbedder) init(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.inited {
		return nil
	}
	if e.initErr != nil {
		return e.initErr
	}
	if err := e.initLocked(ctx); err != nil {
		e.initErr = err
		// If the pipeline could not be built (e.g. the bundled int8 model on a
		// build without the ORT backend), drop the model file so a later run
		// can materialize a working copy instead of replaying the same failure
		// forever.
		e.removeModelBestEffort()
		return err
	}
	e.inited = true
	return nil
}

// removeModelBestEffort deletes the cached weights and their hash marker. It
// never fails: losing a re-downloadable file is preferable to a poisoned
// sticky init error.
func (e *LocalEmbedder) removeModelBestEffort() {
	for _, p := range []string{
		filepath.Join(e.baseDir, embedmodel.ModelFileName),
		filepath.Join(e.baseDir, ".minicode-model.sha256"),
	} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			slog.Warn("local embedder: failed to remove stale model file", "path", p, "err", err)
		}
	}
}

func (e *LocalEmbedder) initLocked(ctx context.Context) error {
	if err := e.prepareModel(ctx); err != nil {
		return err
	}
	return e.buildPipeline(ctx)
}

// releaseLocked tears down the ORT session, dropping the model weights and
// allocator arena (~150 MB RSS). The caller must hold mu and ensure no
// inference is in flight (Embed holds mu for its whole run). init rebuilds on
// the next embed.
func (e *LocalEmbedder) releaseLocked() {
	if !e.inited {
		return
	}
	// hugot pipelines have no Close: session.Destroy releases the loaded
	// model and ORT allocator arena; the pipeline wrapper is just dropped.
	e.pipeline = nil
	if e.session != nil {
		if err := e.session.Destroy(); err != nil {
			slog.Warn("local embedder: release session", "err", err)
		}
		e.session = nil
	}
	e.inited = false
	// The arena is only reclaimed once the C++ side is gone and Go releases
	// the memory it pinned for the pipeline wrappers.
	runtime.GC()
}

// scheduleIdle arms the idle reaper. Called with mu held after a successful
// init; cancelled by every subsequent embed.
func (e *LocalEmbedder) scheduleIdleLocked() {
	e.idleGen++
	gen := e.idleGen
	if e.idleTimer != nil {
		e.idleTimer.Stop()
	}
	e.idleTimer = time.AfterFunc(idleReleaseInterval, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.idleGen != gen || !e.inited {
			return // a newer embed superseded this timer
		}
		slog.Info("local embedder: idle release of ONNX session", "interval", idleReleaseInterval)
		e.releaseLocked()
	})
}

// cancelIdleLocked invalidates any pending idle release. Called with mu held.
func (e *LocalEmbedder) cancelIdleLocked() {
	e.idleGen++
	if e.idleTimer != nil {
		e.idleTimer.Stop()
		e.idleTimer = nil
	}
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

	modelPath := filepath.Join(e.baseDir, embedmodel.ModelFileName)
	markerPath := filepath.Join(e.baseDir, ".minicode-model.sha256")

	// Prefer the model embedded in the binary (the fnpack package ships no
	// separate model file anymore); fall back to a model next to the
	// executable for pre-3.1.1 layouts when the build carries no embedded
	// copy. Copy it into the cache dir when the cache is missing or out of
	// date; otherwise keep using the cache.
	if !modelCacheFresh(e.baseDir) {
		src, srcName, ok := bundledModelSource()
		if ok && sha256Hex(src) == embedmodel.ModelSHA256 {
			if werr := os.WriteFile(modelPath, src, 0o644); werr == nil {
				if err := os.WriteFile(markerPath, []byte(embedmodel.ModelSHA256), 0o644); err != nil {
					slog.Warn("local embedder: failed to write model marker", "err", err)
				}
				slog.Debug("local embedder: materialized bundled model", "src", srcName, "dir", e.baseDir)
				return nil
			} else {
				slog.Warn("local embedder: failed to copy bundled model, falling back", "err", werr)
			}
		} else if ok {
			slog.Warn("local embedder: bundled model checksum mismatch, ignoring", "src", srcName)
		}
	}

	// Ensure the large ONNX model is present. Download it on first use; verify
	// integrity by SHA-256. A sidecar marker records the verified hash so
	// subsequent runs skip both the download and the (relatively expensive)
	// full-file hash check.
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

// modelCacheFresh reports whether the sidecar marker matches the current
// platform's expected hash (the cached file must also exist).
func modelCacheFresh(baseDir string) bool {
	existing, err := os.ReadFile(filepath.Join(baseDir, ".minicode-model.sha256"))
	if err != nil || string(existing) != embedmodel.ModelSHA256 {
		return false
	}
	_, statErr := os.Stat(filepath.Join(baseDir, embedmodel.ModelFileName))
	return statErr == nil
}

// bundledModelPath returns the path of a model shipped next to the executable
// (the pre-3.1.1 fnpack layout that installed model.onnx into app/server/)
// when one exists there.
func bundledModelPath() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	p := filepath.Join(filepath.Dir(exe), embedmodel.ModelFileName)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// bundledModelSource resolves model weights bundled with the binary: the copy
// embedded in the executable on Linux builds (see internal/bundle) wins, then
// a model.onnx next to the executable (pre-3.1.1 fnpack layout). The caller
// must verify the hash. ok=false when neither source exists.
func bundledModelSource() ([]byte, string, bool) {
	if runtime.GOOS == "linux" {
		if b := bundle.Model(); len(b) > 0 {
			return b, "embedded", true
		}
	}
	if p, ok := bundledModelPath(); ok {
		if b, err := os.ReadFile(p); err == nil {
			return b, p, true
		}
	}
	return nil, "", false
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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

// buildPipeline creates the Hugot session and inference pipeline. It prefers
// the ONNX Runtime backend (built with -tags ORT): ORT runs the bundled int8
// model roughly 80x faster than the pure-Go backend. When ORT is unavailable
// (CGO-free build, missing libonnxruntime.so) it falls back to the pure-Go
// simplego backend.
func (e *LocalEmbedder) buildPipeline(ctx context.Context) error {
	err := e.buildORTPipeline(ctx)
	if err == nil {
		return nil
	}
	slog.Warn("local embedder: ORT backend unavailable, falling back to pure-Go backend", "err", err)
	// The model may be unusable on the fallback backend (e.g. the bundled
	// int8 model needs ORT). Drop it so a later run can materialize a working
	// copy instead of sync.Once replaying the same failure forever.
	e.removeModelBestEffort()
	return e.buildSimpleGoPipeline(ctx)
}

// buildORTPipeline creates a Hugot session on the ONNX Runtime CPU backend.
// The shared library is resolved from MINICODE_ORT_LIB, then next to the
// executable (the fnpack package ships it in app/server/).
func (e *LocalEmbedder) buildORTPipeline(ctx context.Context) error {
	var libOpts []options.WithOption
	if p := ortLibraryPath(); p != "" {
		libOpts = append(libOpts, options.WithOnnxLibraryPath(p))
	}
	// ORT CPU BFCArena 默认开启：预分配并长期持有大块 arena（实测 embedder
	// 初始化 +145MB 常驻）。MINICODE_ORT_ARENA=0/false/off 关闭 arena，改用
	// 每次分配即时归还的路径，验证关掉后 RSS 下降（内存优化批量方案项 4）。
	if v := strings.TrimSpace(os.Getenv("MINICODE_ORT_ARENA")); v == "0" ||
		strings.EqualFold(v, "false") || strings.EqualFold(v, "off") {
		libOpts = append(libOpts, options.WithCPUMemArena(false))
	}

	origProcs := runtime.GOMAXPROCS(maxEmbedGoProcs)
	session, err := hugot.NewORTSession(ctx, libOpts...)
	if err != nil {
		runtime.GOMAXPROCS(origProcs)
		return err
	}

	pipeline, err := hugot.NewPipeline(session, hugot.FeatureExtractionConfig{
		ModelPath: e.baseDir,
		Name:      "minicode-embeddings",
	})
	if err != nil {
		runtime.GOMAXPROCS(origProcs)
		_ = session.Destroy()
		return fmt.Errorf("local embedder: build ORT pipeline: %w", err)
	}

	e.session = session
	e.pipeline = pipeline

	// Warm up so the first real Embed() call does not pay one-time session
	// setup costs while a request is waiting.
	if _, werr := e.pipeline.RunPipeline(ctx, []string{"hello"}); werr != nil {
		slog.Warn("local embedder: warmup inference failed (non-fatal)", "err", werr)
	}
	runtime.GOMAXPROCS(origProcs)

	slog.Info("local embedder ready (onnxruntime CPU)", "model", e.model, "dim", embedmodel.EmbeddingDim, "dir", e.baseDir)
	return nil
}

// ortLibraryPath locates libonnxruntime.so: MINICODE_ORT_LIB wins, then the
// copy embedded in the binary (materialized into a content-addressed dir
// under the embed cache), then the directory of the executable (pre-3.1.1
// fnpack layout). Returns "" to let the ORT library use its default search
// path. ONNX Runtime cannot be linked statically — the Go bindings dlopen it
// — so the embedded bytes are written to disk before loading.
func ortLibraryPath() string {
	if v := strings.TrimSpace(os.Getenv("MINICODE_ORT_LIB")); v != "" {
		return v
	}
	if dir, ok := embeddedOrtLibDir(); ok {
		return dir
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, name := range []string{"libonnxruntime.so", "onnxruntime.dll"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return dir
		}
	}
	return ""
}

// embeddedOrtLibDir materializes the ONNX Runtime shared library embedded in
// the binary (Linux builds) into <embed-cache>/ort-<sha8>/libonnxruntime.so
// and returns that directory. Idempotent: an existing file with the expected
// size is reused (skipping the hash of 34 MB), otherwise the bytes are
// written through a temp file and renamed into place. Returns ok=false when
// the build carries no embedded library or the cache dir cannot be written,
// letting the caller fall back to other locations.
func embeddedOrtLibDir() (string, bool) {
	// Fast path: verify a materialized copy by size only. bundle.Size reads
	// embed metadata, not the 34 MB payload — the session rebuild path calls
	// this on every idle-release re-init, so reading + hashing the embedded
	// bytes each time would add a needless 34 MB spike per rebuild.
	if want := bundle.Size("assets/libonnxruntime.so"); want > 0 {
		base := paths.EmbedModelDir()
		if matches, err := filepath.Glob(filepath.Join(base, "ort-*", "libonnxruntime.so")); err == nil {
			for _, lib := range matches {
				if st, err := os.Stat(lib); err == nil && st.Size() == want {
					return filepath.Dir(lib), true
				}
			}
		}
	}
	data := bundle.OrtLibrary()
	if len(data) == 0 {
		return "", false
	}
	dir := filepath.Join(paths.EmbedModelDir(), "ort-"+sha256Hex(data)[:8])
	lib := filepath.Join(dir, "libonnxruntime.so")
	if st, err := os.Stat(lib); err == nil && st.Size() == int64(len(data)) {
		return dir, true
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		slog.Warn("local embedder: cannot materialize embedded ONNX Runtime", "dir", dir, "err", err)
		return "", false
	}
	tmp, err := os.CreateTemp(dir, ".so-*")
	if err != nil {
		slog.Warn("local embedder: cannot stage embedded ONNX Runtime", "dir", dir, "err", err)
		return "", false
	}
	tmpPath := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpPath)
		slog.Warn("local embedder: cannot write embedded ONNX Runtime", "path", tmpPath, "err", errors.Join(werr, cerr))
		return "", false
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		_ = os.Remove(tmpPath)
		slog.Warn("local embedder: cannot chmod embedded ONNX Runtime", "path", tmpPath, "err", err)
		return "", false
	}
	if err := os.Rename(tmpPath, lib); err != nil {
		_ = os.Remove(tmpPath)
		slog.Warn("local embedder: cannot install embedded ONNX Runtime", "path", lib, "err", err)
		return "", false
	}
	slog.Info("local embedder: materialized embedded ONNX Runtime", "path", lib)
	return dir, true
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
	e.cancelIdleLocked()
	defer e.scheduleIdleLocked()

	// Temporarily cap GOMAXPROCS to limit GoMLX worker parallelism during
	// inference.  See buildPipeline for rationale.
	origProcs := runtime.GOMAXPROCS(maxEmbedGoProcs)
	defer runtime.GOMAXPROCS(origProcs)

	truncated := make([]string, len(inputs))
	for i, input := range inputs {
		truncated[i] = embedmodel.TruncateInput(input)
	}

	// Chunk large batches: the ORT activation workspace grows with batch size
	// and its arena is not returned to the OS afterwards (a 500-input batch
	// pinned ~6.5 GB RSS). Small chunks keep the arena bounded.
	vecs := make([][]float32, len(inputs))
	for start := 0; start < len(truncated); start += embedBatchLimit {
		end := min(start+embedBatchLimit, len(truncated))
		result, err := e.pipeline.RunPipeline(ctx, truncated[start:end])
		if err != nil {
			return nil, fmt.Errorf("local embedder: inference: %w", err)
		}
		for j, emb := range result.Embeddings {
			i := start + j
			if i >= len(vecs) {
				break
			}
			// Guarantee the declared dimension even if the model returns a padded slice.
			if len(emb) >= embedmodel.EmbeddingDim {
				vecs[i] = emb[:embedmodel.EmbeddingDim]
			} else {
				vecs[i] = emb
			}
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
// multiple times; the embedder rebuilds lazily on the next Embed.
func (e *LocalEmbedder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cancelIdleLocked()
	e.releaseLocked()
	return nil
}
