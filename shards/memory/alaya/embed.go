package alaya

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	fastembed "github.com/anush008/fastembed-go"

	"zbot/zh/domain"
)

// BGEQueryPrefix is the instruction fastembed's bge models expect on
// query-side inputs (passage inputs take none).
const BGEQueryPrefix = "Represent this sentence for searching relevant passages: "

// Embedder is the trusted-host embedding producer (seam-visible only as
// an interface; the fastembed implementation lives here).
type Embedder interface {
	// EmbedQuery embeds one query string (with the BGE instruction
	// prefix).
	EmbedQuery(ctx context.Context, query string) ([]float64, error)
	// EmbedPassages embeds record contents.
	EmbedPassages(ctx context.Context, texts []string) ([][]float64, error)
	// Close releases the model.
	Close() error
}

// fastEmbedder wraps fastembed-go (ONNX Runtime, fully local once the
// model files are cached — the setup task warms the cache; the daemon
// never downloads at runtime when the cache is warm).
type fastEmbedder struct {
	model *fastembed.FlagEmbedding
}

// newFastEmbedder is NewFastEmbedder behind a variable so FetchModel's
// tests stand in for the download (no network in a unit test).
var newFastEmbedder = NewFastEmbedder

// NewFastEmbedder builds the producer. cacheDir holds the model files
// (setup-warmed — call EmbedModelCacheWarm first); model must match the
// configured alaya embedding model. Call UseORTLibrary first when the
// runtime is provisioned under the home.
func NewFastEmbedder(model string, cacheDir string) (Embedder, error) {
	// Map the config model id to the fastembed artifact.
	art, err := ArtifactFor(model)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "embedder cache dir: %v", err)
	}
	m, err := fastembed.NewFlagEmbedding(&fastembed.InitOptions{
		Model:                fastembed.EmbeddingModel(art),
		CacheDir:             cacheDir,
		ShowDownloadProgress: boolPtr(false),
	})
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "fastembed init: %v", err)
	}
	return &fastEmbedder{model: m}, nil
}

func (f *fastEmbedder) EmbedQuery(ctx context.Context, query string) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Embed, not QueryEmbed: the latter prepends "query: " on top of the
	// BGE instruction — two prefixes; the model card wants the instruction
	// alone (G2 P2-13). Passage inputs take none. Under the same lock as
	// the passage path; embedBatch makes the query — HTTP-supplied bytes —
	// safe for the tokenizer.
	embedMu.Lock()
	defer embedMu.Unlock()
	vec, err := f.embedBatch([]string{BGEQueryPrefix + query})
	if err != nil {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "query embed: %v", err)
	}
	if len(vec) != 1 {
		return nil, domain.NewAlayaError(domain.ErrUnavailable, "query embed: %d vectors for one query", len(vec))
	}
	vec32 := vec[0]
	return f32to64(vec32), nil
}

// embedMu serializes the embedder: one ONNX session and one tokenizer,
// called from the producer's drain and from the recall path. It was added
// on a misdiagnosis — the crash was a byte-sliced rune, not a race (see
// embedBatch) — and stays because a serial embedder is the simpler
// invariant and the lock costs nothing that matters.
var embedMu sync.Mutex

func (f *fastEmbedder) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	embedMu.Lock()
	defer embedMu.Unlock()
	vecs, err := f.embedBatch(texts)
	if err != nil {
		// embedBatch failed for the whole batch: one sequence at a time, so
		// one text never takes the rest.
		out := make([][]float64, 0, len(texts))
		for _, t := range texts {
			one, e := f.embedBatch([]string{t})
			if e != nil {
				return nil, domain.NewAlayaError(domain.ErrUnavailable, "passage embed: %v", e)
			}
			out = append(out, f32to64(one[0]))
		}
		return out, nil
	}
	out := make([][]float64, 0, len(vecs))
	for _, v := range vecs {
		out = append(out, f32to64(v))
	}
	return out, nil
}

// embedBatch is the ONE place text reaches the tokenizer, so it is where
// text is made safe for it. A string that is not valid UTF-8 — a BYTE slice
// through a multi-byte character — panics sugarme/tokenizer's normalizer
// ("slice bounds out of range" in RangeOriginal), on a goroutine fastembed
// spawns per batch, where NO caller can recover it; that took the daemon
// down twice. Every text is repaired here, whatever its origin: a dream
// briefing, a stored record, an HTTP query (`?q=`). The recover below is a
// belt for a panic on OUR goroutine only — it cannot see the tokenizer's.
func (f *fastEmbedder) embedBatch(texts []string) (vecs [][]float32, err error) {
	defer func() {
		if r := recover(); r != nil {
			vecs, err = nil, fmt.Errorf("embedder panicked: %v", r)
		}
	}()
	safe := make([]string, len(texts))
	for i, t := range texts {
		safe[i] = strings.ToValidUTF8(t, "\uFFFD") // the broken bytes become one replacement rune, never a split one
	}
	return f.model.Embed(safe, 1)
}

func (f *fastEmbedder) Close() error { return f.model.Destroy() }

func f32to64(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return out
}

func boolPtr(b bool) *bool { return &b }

// The producer's batch: records per tick (one ONNX call; fastembed's
// internal batch is 16) and the drain's bound — consecutive full ticks
// at start before the cadence takes over (64 × 32 = 2,048 records per
// drain; a larger backlog continues on the cadence).
const (
	embedBatch        = 32
	maxDrainTicks     = 64
	maxRecordAttempts = 3
	defaultTickEvery  = 30 * time.Second
	embedTickTimeout  = 5 * time.Minute
)

// embedWorker is the background batch producer: finds records lacking
// embeddings and writes them through the trusted seam. At start it
// drains — the first batch at once, the next while the previous was
// full, bounded — then ticks on its interval. Failures degrade to
// keyword+graph recall — never a recall error. The loop exits on stop
// (Close) and reports that by closing done; Close waits for it, so a
// batch in flight finishes against a store that is still open.
type embedWorker struct {
	sys      *System
	embedder Embedder
	interval time.Duration
	stop     chan struct{}
	done     chan struct{}
	log      func(format string, args ...any)
	// failed counts a record's embedding failures; a record that keeps
	// failing (the model rejects its text) is skipped after
	// maxRecordAttempts until the next start, so one poison record never
	// costs a session per tick forever (G2 P2-1).
	failed map[string]int
}

// lockedEmbedder serializes one model between the producer's batches and
// the write path's synchronous candidates (X1) — the library does not
// promise concurrent use.
type lockedEmbedder struct {
	mu sync.Mutex
	e  Embedder
}

func (l *lockedEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.e.EmbedQuery(ctx, q)
}

func (l *lockedEmbedder) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.e.EmbedPassages(ctx, texts)
}

func (l *lockedEmbedder) Close() error { return l.e.Close() }

// StartEmbedWorker launches the background producer (one per System): the
// first batch at start, then every interval. It is a no-op when the
// embedder is nil (producer not configured). The worker shares the
// System's (wrapped) model with recall and the write path (X1).
func (s *System) StartEmbedWorker(e Embedder, interval time.Duration, log func(string, ...any)) {
	if e == nil {
		return
	}
	if s.Embedder() == nil { // the piece calls SetEmbedder first; a direct caller's embedder is attached here — wrapped, once
		s.SetEmbedder(e)
	}
	if interval <= 0 {
		interval = defaultTickEvery
	}
	// One wrapped model for the worker, recall and the write path (X1).
	w := &embedWorker{sys: s, embedder: s.Embedder(), interval: interval, stop: make(chan struct{}), done: make(chan struct{}), failed: map[string]int{}}
	if log == nil {
		log = func(string, ...any) {}
	}
	w.log = log
	s.mu.Lock()
	if s.closed || s.worker != nil {
		s.mu.Unlock()
		return
	}
	s.worker = w
	s.mu.Unlock()
	go w.loop()
}

// StopEmbedWorker stops the producer and waits for its loop (and any
// batch in flight) to exit. Close calls it; tests may call it directly.
func (s *System) StopEmbedWorker() {
	s.mu.Lock()
	w := s.worker
	s.worker = nil
	s.mu.Unlock()
	if w == nil {
		return
	}
	close(w.stop)
	<-w.done
}

func (w *embedWorker) loop() {
	defer close(w.done)
	for ticks := 0; ticks < maxDrainTicks; ticks++ {
		if !w.tick() { // a short batch: the backlog is drained (or the store is closing)
			break
		}
		select {
		case <-w.stop:
			return
		default:
		}
	}
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-t.C:
			w.tick()
		}
	}
}

// tick runs one batch; it reports whether the batch was full.
func (w *embedWorker) tick() bool {
	ctx, cancel := context.WithTimeout(context.Background(), embedTickTimeout) // ctx-ok: F-19 embedding worker root
	defer cancel()
	drv := w.sys.storeSnapshot()
	if drv == nil {
		return false
	}
	ids, texts, err := drv.RecordsLackingEmbeddings(ctx, embedBatch)
	if err != nil {
		w.log("alaya embedder: scan: %v", err)
		return false
	}
	// drop the records that have failed too often since this start
	kept := ids[:0]
	keptTexts := texts[:0]
	for i, id := range ids {
		if w.failed[id] < maxRecordAttempts {
			kept = append(kept, id)
			keptTexts = append(keptTexts, texts[i])
		}
	}
	ids, texts = kept, keptTexts
	if len(ids) == 0 {
		return false
	}
	vecs, err := w.embedder.EmbedPassages(ctx, texts)
	if err != nil {
		// A batch is all-or-nothing: one poison record (a text the model
		// rejects) would stall the drain forever, since the scan is
		// oldest-first. Embed one by one and let the failures through.
		w.log("alaya embedder: batch failed (%v); embedding one by one", err)
		return w.tickOneByOne(ctx, drv, ids, texts)
	}
	emb := make([]domain.RecordEmbedding, 0, len(ids))
	for i, id := range ids {
		if i < len(vecs) {
			emb = append(emb, domain.RecordEmbedding{RecordID: id, Embedding: vecs[i]})
		}
	}
	// the store may have closed while the model ran: the write then fails
	// (logged), the records stay pending, and the next start embeds them
	drv = w.sys.storeSnapshot()
	if drv == nil {
		return false
	}
	if err := drv.SetEmbeddings(ctx, emb); err != nil {
		w.log("alaya embedder: write degraded: %v", err)
	}
	return len(ids) == embedBatch
}

// tickOneByOne embeds each record alone after a batch failure: the
// successes are written, the failures logged and left pending (they
// retry on later ticks without blocking the others).
func (w *embedWorker) tickOneByOne(ctx context.Context, drv driver, ids, texts []string) bool {
	written := 0
	for i, id := range ids {
		vecs, err := w.embedder.EmbedPassages(ctx, texts[i:i+1])
		if err != nil || len(vecs) != 1 {
			w.failed[id]++
			if w.failed[id] >= maxRecordAttempts {
				w.log("alaya embedder: record %s failed %d times — skipped until the next start: %v", id, w.failed[id], err)
			} else {
				w.log("alaya embedder: record %s: %v", id, err)
			}
			continue
		}
		if err := drv.SetEmbeddings(ctx, []domain.RecordEmbedding{{RecordID: id, Embedding: vecs[0]}}); err != nil {
			w.log("alaya embedder: write degraded: %v", err)
			return false
		}
		written++
	}
	// the batch was full before the fallback: the drain continues past it
	// (G2 P2-1 — a short return here ended the drain on every poison batch)
	return len(ids) == embedBatch
}

// PendingEmbeddings counts records still lacking an embedding.
func (s *System) PendingEmbeddings(ctx context.Context) (int, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return 0, closedErr
	}
	return drv.CountRecordsLackingEmbeddings(ctx)
}

// EmbedModelDir is the setup-warmed model cache UNDER THE DAEMON HOME
// (<home>/data/cache/fastembed) — never the user's ~/.cache, so a
// throwaway or relocated home leaves no trace elsewhere (daemon-parity-2
// D-N4; the setup tool warms the same path for the same home).
func EmbedModelDir(home string) string {
	return filepath.Join(home, "data", "cache", "fastembed")
}

// TokenizerCacheDir is where the tokenizer library keeps its files:
// <home>/data/cache/tokenizer. The library reads GO_TOKENIZER at ITS
// package init (and creates the directory then, before main runs), so
// only a LAUNCHER can put it under the home — `zbot daemon start` and the
// conformance fixture set the variable to this path. A directly launched
// zbotd leaves the library's default (an empty ~/.cache/tokenizer).
func TokenizerCacheDir(home string) string {
	return filepath.Join(home, "data", "cache", "tokenizer")
}

// EnsureTokenizerCache creates the tokenizer cache directory under the
// home, so the derived caches all live there (daemon-parity-2 D-N4)
// regardless of the library's internals. The tokenizer used to create it
// as a package-init side effect; sugarme/tokenizer v0.3.0 made that
// lazy (an unexported initCachePath, run on first use), so a daemon that
// never embedded left the directory absent — the conformance fixture
// caught it (2026-12-02). Karta owns its own home layout; a dependency's
// init is not a contract.
func EnsureTokenizerCache(home string) error {
	dir := TokenizerCacheDir(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("alaya: tokenizer cache %s: %w", dir, err)
	}
	return nil
}

// EmbeddingStatus is the producer's state for the composition root
// (health, logs): the contract's codes, not free text.
type EmbeddingStatus struct {
	Producer string
	Reason   string
	Model    string
	Pending  int
}

// The producer's states and the contract's reason codes.
const (
	EmbeddingsOn         = "on"
	EmbeddingsOff        = "off"
	EmbeddingsColdCache  = "cold_cache"
	EmbeddingsInitFailed = "init_failed"
	EmbeddingsNoModel    = "no_model"
)
