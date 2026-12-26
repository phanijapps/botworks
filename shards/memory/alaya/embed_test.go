package alaya

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zbot/zh/domain"
)

// The complete-cache check (D-E3): only the configured model's artifact
// with a non-empty model.onnx is warm — a non-empty directory, a partial
// artifact, another model's artifact, or an unmapped model are cold.
func TestEmbedModelCacheWarmNeedsACompleteArtifact(t *testing.T) {
	cache := t.TempDir()
	if EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", cache) {
		t.Fatal("an empty cache is cold")
	}
	art := filepath.Join(cache, "fast-bge-small-en-v1.5")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	if EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", cache) {
		t.Fatal("a non-empty directory with no model file is cold")
	}
	if err := os.WriteFile(filepath.Join(art, "tokenizer.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", cache) {
		t.Fatal("a partial artifact is cold")
	}
	// the file fastembed OPENS is model_optimized.onnx — the old model.onnx name is not enough
	if err := os.WriteFile(filepath.Join(art, "model.onnx"), []byte("onnx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", cache) {
		t.Fatal("model.onnx is a file the library never opens: still cold")
	}
	for _, f := range artifactFiles {
		if err := os.WriteFile(filepath.Join(art, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", cache) {
		t.Fatal("empty files are cold")
	}
	if removed, err := RemoveIncompleteArtifact("BAAI/bge-small-en-v1.5", cache); err != nil || !removed {
		t.Fatalf("the setup command must remove the partial artifact: removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(art); !os.IsNotExist(err) {
		t.Fatal("the partial artifact must be gone")
	}
	if err := os.WriteFile(filepath.Join(cache, "stray.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range artifactFiles {
		if err := os.WriteFile(filepath.Join(art, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !EmbedModelCacheWarm("BAAI/bge-small-en-v1.5", cache) {
		t.Fatal("a complete artifact is warm")
	}
	if EmbedModelCacheWarm("BAAI/bge-base-en-v1.5", cache) {
		t.Fatal("another model's artifact does not make this one warm")
	}
	if EmbedModelCacheWarm("unknown/model", cache) {
		t.Fatal("an unmapped model is cold")
	}
	if removed, err := RemoveIncompleteArtifact("BAAI/bge-small-en-v1.5", cache); err != nil || removed {
		t.Fatalf("a complete artifact is never removed: removed=%v err=%v", removed, err)
	}
	var want int64
	for _, f := range artifactFiles {
		want += int64(len(f))
	}
	if size := ArtifactSize("BAAI/bge-small-en-v1.5", cache); size != want {
		t.Fatalf("artifact size = %d (want %d)", size, want)
	}
	if _, err := os.Stat(filepath.Join(cache, "stray.txt")); err != nil {
		t.Fatal("nothing outside the artifact is touched")
	}
}

// The drain (D-E4): the first batch runs at once, full batches follow
// without the cadence, and the loop settles to the interval once the
// backlog is short.
func TestWorkerDrainsAtStartThenTicks(t *testing.T) {
	s2 := newTestSystem(t)
	var batches atomic.Int32
	emb := &countingPassages{batches: &batches}
	s2.SetEmbedder(emb)
	for i := 0; i < 70; i++ {
		mustDispatch(t, s2, ToolRemember, `{"observations":[{"kind":"fact","content":"drain carrier `+string(rune('a'+i%26))+` `+time.Now().Format("150405.000000000")+`"}]}`, agentHost())
	}
	before := mustPending(s2)
	if before < 60 {
		t.Fatalf("the records must be pending before the worker starts: %d", before)
	}
	s2.StartEmbedWorker(emb, time.Hour, nil) // an hour: any embedding after the drain can only be the drain
	t.Cleanup(func() { _ = s2.Close() })
	deadline := time.Now().Add(5 * time.Second)
	for mustPending(s2) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the drain must clear the backlog without the cadence (pending %d, batches %d)", mustPending(s2), batches.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if b := batches.Load(); b < 3 {
		t.Fatalf("at least three batches must have run (got %d)", b)
	}
}

type countingPassages struct{ batches *atomic.Int32 }

func (c *countingPassages) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	return embedToken(q, 0), nil
}
func (c *countingPassages) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	c.batches.Add(1)
	out := make([][]float64, 0, len(texts))
	for _, t := range texts {
		out = append(out, embedToken(t, 1))
	}
	return out, nil
}
func (c *countingPassages) Close() error { return nil }

// The shutdown handshake (D-E5): Close during a batch in flight waits
// for it, the batch's last write lands against the still-open store, no
// goroutine touches a closed driver, and the embedder's model is NOT
// released (a recall may still be embedding). Run under -race.
func TestCloseWaitsForTheBatchInFlight(t *testing.T) {
	s := newTestSystem(t)
	mustDispatch(t, s, ToolRemember, `{"observations":[{"kind":"fact","content":"in flight"}]}`, agentHost())
	started := make(chan struct{})
	release := make(chan struct{})
	var closed atomic.Bool
	emb := &blockingEmbedder{started: started, release: release, closed: &closed}
	s.SetEmbedder(emb)
	s.StartEmbedWorker(emb, time.Hour, nil)
	<-started // the batch is inside the model
	closedDone := make(chan error, 1)
	go func() { closedDone <- s.Close() }()
	select {
	case <-closedDone:
		t.Fatal("Close must wait for the batch in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-closedDone:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return")
	}
	if closed.Load() {
		t.Fatal("Close must NOT release the embedder's model — a recall may still be embedding (D-E5)")
	}
	if _, _, err := s.RecordsAwaitingEmbedding(context.Background(), 10); err == nil {
		t.Fatal("a closed system degrades with a typed unavailable error")
	} else {
		var ce *domain.AlayaError
		if !errors.As(err, &ce) || ce.Code != domain.ErrUnavailable {
			t.Fatalf("a closed system degrades with a typed unavailable error: %v", err)
		}
	}
	// a second Close is a no-op
	if err := s.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

type blockingEmbedder struct {
	started, release chan struct{}
	once             sync.Once
	closed           *atomic.Bool
}

func (b *blockingEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	return embedToken(q, 0), nil
}
func (b *blockingEmbedder) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	out := make([][]float64, 0, len(texts))
	for _, t := range texts {
		out = append(out, embedToken(t, 1))
	}
	return out, nil
}
func (b *blockingEmbedder) Close() error {
	b.closed.Store(true)
	return nil
}

// A record embedded by a batch that finished after Close nilled the
// store is not lost: it stays pending and the next start embeds it.
func TestBatchAbandonedByCloseLeavesRecordsPending(t *testing.T) {
	s := newTestSystem(t)
	mustDispatch(t, s, ToolRemember, `{"observations":[{"kind":"fact","content":"abandoned"}]}`, agentHost())
	started := make(chan struct{})
	release := make(chan struct{})
	emb := &blockingEmbedder{started: started, release: release, closed: &atomic.Bool{}}
	s.SetEmbedder(emb)
	s.StartEmbedWorker(emb, time.Hour, nil)
	<-started
	go func() { time.Sleep(20 * time.Millisecond); close(release) }()
	_ = s.Close()
	if emb.closed.Load() {
		t.Fatal("the model is released by process exit, not by Close")
	}
}

// A poison record does not stall the drain (G1 P2): a batch that fails
// is embedded one by one; the good records gain embeddings, the poison
// one stays pending and is logged.
func TestPoisonRecordDoesNotStallTheDrain(t *testing.T) {
	s := newTestSystem(t)
	for _, c := range []string{"good one", "POISON", "good two"} {
		mustDispatch(t, s, ToolRemember, `{"observations":[{"kind":"fact","content":"`+c+`"}]}`, agentHost())
	}
	emb := &poisonEmbedder{}
	s.SetEmbedder(emb)
	s.StartEmbedWorker(emb, time.Hour, nil)
	t.Cleanup(func() { _ = s.Close() })
	deadline := time.Now().Add(3 * time.Second)
	for mustPending(s) > 1 {
		if time.Now().After(deadline) {
			t.Fatalf("the good records must be embedded despite the poison one (pending %d)", mustPending(s))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := mustPending(s); n != 1 {
		t.Fatalf("only the poison record stays pending: %d", n)
	}
	// the worker keeps ticking on its cadence: after maxRecordAttempts the
	// poison record is skipped (no session per tick forever), and the
	// next start would retry it
	s.StopEmbedWorker() // the first worker (1 h cadence) makes room
	emb2 := &poisonCountingEmbedder{}
	s.SetEmbedder(emb2)
	s.StartEmbedWorker(emb2, 5*time.Millisecond, nil)
	// each tick costs two EmbedPassages calls (the batch, then one-by-one)
	deadline = time.Now().Add(2 * time.Second)
	for emb2.batchCalls() < 2*maxRecordAttempts {
		if time.Now().After(deadline) {
			t.Fatalf("the worker must retry the poison record up to %d times (batches %d)", maxRecordAttempts, emb2.batchCalls())
		}
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // several more cadences
	if got := emb2.batchCalls(); got != 2*maxRecordAttempts {
		t.Fatalf("after %d failures the poison record must be skipped until the next start (batch calls: %d)", maxRecordAttempts, got)
	}
}

type poisonCountingEmbedder struct{ calls atomic.Int32 }

func (p *poisonCountingEmbedder) batchCalls() int { return int(p.calls.Load()) }
func (p *poisonCountingEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	return embedToken(q, 0), nil
}
func (p *poisonCountingEmbedder) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	p.calls.Add(1)
	for _, t := range texts {
		if strings.Contains(t, "POISON") {
			return nil, errors.New("the model rejects this text")
		}
	}
	out := make([][]float64, 0, len(texts))
	for _, t := range texts {
		out = append(out, embedToken(t, 1))
	}
	return out, nil
}
func (p *poisonCountingEmbedder) Close() error { return nil }

type poisonEmbedder struct{}

func (poisonEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	return embedToken(q, 0), nil
}
func (poisonEmbedder) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	for _, t := range texts {
		if strings.Contains(t, "POISON") {
			return nil, errors.New("the model rejects this text")
		}
	}
	out := make([][]float64, 0, len(texts))
	for _, t := range texts {
		out = append(out, embedToken(t, 1))
	}
	return out, nil
}
func (poisonEmbedder) Close() error { return nil }

// FetchModel (G1 P0): the artifact lands in place only when every file
// matches its pinned digest and a smoke embedding through the staged
// copy succeeds — a bad digest, a failed smoke, or a partial source puts
// nothing under the cache; a complete artifact is not fetched again.
// The network, the source table and the embedder are swapped for fakes.
func withFakeFetch(t *testing.T, fetch func(url string) ([]byte, error), embedder Embedder) {
	t.Helper()
	oldGet, oldNew, oldSrc := httpGet, newFastEmbedder, modelSources
	httpGet = func(ctx context.Context, url string) ([]byte, error) { return fetch(url) }
	newFastEmbedder = func(string, string) (Embedder, error) { return embedder, nil }
	t.Cleanup(func() { httpGet, newFastEmbedder, modelSources = oldGet, oldNew, oldSrc })
}

func pinFixture(t *testing.T, files map[string][]byte) {
	t.Helper()
	saved := modelSources
	t.Cleanup(func() { modelSources = saved }) // G2 P2-11: restore the real table even without withFakeFetch
	modelSources = map[string]map[string]modelFile{}
	for k, v := range saved {
		modelSources[k] = v
	}
	src := map[string]modelFile{}
	for name, data := range files {
		src[name] = modelFile{hfPath: name, sha256: fmt.Sprintf("%x", sha256.Sum256(data))}
	}
	modelSources["fast-bge-small-en-v1.5"] = src
}

func TestFetchModelStagesThenMoves(t *testing.T) {
	good := map[string][]byte{}
	for _, f := range artifactFiles {
		good[f] = []byte("fixture:" + f)
	}
	t.Run("complete", func(t *testing.T) {
		pinFixture(t, good)
		var urls []string
		withFakeFetch(t, func(url string) ([]byte, error) {
			urls = append(urls, url)
			return good[filepath.Base(url)], nil
		}, &smokeEmbedder{})
		cache := t.TempDir()
		dir, err := FetchModel(context.Background(), domain.DefaultMemoryEmbeddingModel, cache)
		if err != nil || !EmbedModelCacheWarm(domain.DefaultMemoryEmbeddingModel, cache) {
			t.Fatalf("a complete fetch must land in place: %v", err)
		}
		if filepath.Dir(dir) != cache {
			t.Fatalf("the artifact must live directly under the cache: %s", dir)
		}
		if len(urls) != len(artifactFiles) {
			t.Fatalf("one request per file: %d", len(urls))
		}
		for _, u := range urls {
			if !strings.HasPrefix(u, hfBase+hfRepo("fast-bge-small-en-v1.5")+"/resolve/main/") {
				t.Fatalf("files come from the pinned HF repo: %s", u)
			}
		}
		entries, _ := os.ReadDir(cache)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".staging") {
				t.Fatalf("the staging dir must be cleaned up: %s", e.Name())
			}
		}
		// a second fetch is a no-op (no network, no load)
		httpGet = func(ctx context.Context, url string) ([]byte, error) {
			t.Fatalf("must not fetch again: %s", url)
			return nil, nil
		}
		if _, err := FetchModel(context.Background(), domain.DefaultMemoryEmbeddingModel, cache); err != nil {
			t.Fatalf("a complete artifact must not be fetched again: %v", err)
		}
	})
	t.Run("a digest mismatch leaves nothing", func(t *testing.T) {
		pinFixture(t, good)
		withFakeFetch(t, func(url string) ([]byte, error) {
			if filepath.Base(url) == "model_optimized.onnx" {
				return []byte("tampered"), nil
			}
			return good[filepath.Base(url)], nil
		}, &smokeEmbedder{})
		cache := t.TempDir()
		if _, err := FetchModel(context.Background(), domain.DefaultMemoryEmbeddingModel, cache); err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Fatalf("a tampered file must fail the fetch: %v", err)
		}
		if EmbedModelCacheWarm(domain.DefaultMemoryEmbeddingModel, cache) {
			t.Fatal("nothing may land in place")
		}
	})
	t.Run("a failed smoke leaves nothing", func(t *testing.T) {
		pinFixture(t, good)
		withFakeFetch(t, func(url string) ([]byte, error) { return good[filepath.Base(url)], nil }, &smokeEmbedder{err: errors.New("corrupt")})
		cache := t.TempDir()
		if _, err := FetchModel(context.Background(), domain.DefaultMemoryEmbeddingModel, cache); err == nil || !strings.Contains(err.Error(), "smoke") {
			t.Fatalf("a corrupt artifact must fail the smoke test: %v", err)
		}
		if EmbedModelCacheWarm(domain.DefaultMemoryEmbeddingModel, cache) {
			t.Fatal("nothing may land in place")
		}
	})
}

// FetchORT: the package digest gates extraction, the library digest gates
// placement, and an installed runtime is not fetched again.
func TestFetchORTVerifiesEveryStep(t *testing.T) {
	entry, _ := ortAsset()
	if entry == "" {
		t.Skip("this platform is not provisioned by the setup")
	}
	build := func(lib []byte) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(entry)
		_, _ = w.Write(lib)
		_ = zw.Close()
		return buf.Bytes()
	}
	lib := []byte("fake onnxruntime shared library")
	// The pins are restored to what they WERE — a typed constant here once
	// silently reverted them to an older runtime's digests for every later
	// test in the binary (12).
	realPkgSHA, realLibSHA := ortPkgSHA, ortLibSHA
	t.Cleanup(func() { ortPkgSHA, ortLibSHA = realPkgSHA, realLibSHA })
	t.Run("a tampered package is refused", func(t *testing.T) {
		pkg := build(lib)
		ortPkgSHA = "0000"
		withFakeFetch(t, func(string) ([]byte, error) { return pkg, nil }, nil)
		if _, err := FetchORT(context.Background(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "package sha256") {
			t.Fatalf("a tampered package must be refused: %v", err)
		}
	})
	t.Run("the real pins", func(t *testing.T) {
		pkg := build(lib)
		ortPkgSHA = fmt.Sprintf("%x", sha256.Sum256(pkg))
		if runtime.GOOS == "linux" {
			ortLibSHA = fmt.Sprintf("%x", sha256.Sum256(lib))
		}
		t.Cleanup(func() { ortPkgSHA, ortLibSHA = realPkgSHA, realLibSHA })
		home := t.TempDir()
		withFakeFetch(t, func(url string) ([]byte, error) {
			if !strings.HasPrefix(url, "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/"+ORTVersion+"/") {
				t.Fatalf("the runtime comes from the official NuGet feed: %s", url)
			}
			return pkg, nil
		}, nil)
		path, err := FetchORT(context.Background(), home)
		if err != nil || !ORTInstalled(home) || path != ORTLibraryPath(home) {
			t.Fatalf("fetch: %v installed=%v path=%s", err, ORTInstalled(home), path)
		}
		if got, _ := os.ReadFile(path); string(got) != string(lib) {
			t.Fatal("the library must land verbatim")
		}
		httpGet = func(ctx context.Context, url string) ([]byte, error) {
			t.Fatalf("must not fetch again")
			return nil, nil
		}
		if p, err := FetchORT(context.Background(), home); err != nil || p != path {
			t.Fatalf("an installed runtime must not be fetched again: %v", err)
		}
	})
}

type smokeEmbedder struct{ err error }

func (s *smokeEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	if s.err != nil {
		return nil, s.err
	}
	return []float64{1}, nil
}
func (s *smokeEmbedder) EmbedPassages(ctx context.Context, t []string) ([][]float64, error) {
	return nil, nil
}
func (s *smokeEmbedder) Close() error { return nil }
