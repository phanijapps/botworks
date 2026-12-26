//go:build !einohand

package boot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
)

func TestIndependentReviewerRechecksLocalityBeforeDispatch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "{}"}}}})
	}))
	defer srv.Close()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: srv.URL}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	model := providers.Model{ID: "other", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}
	catalog.Set("p", []providers.Model{model})
	reg := registry.New()
	req := einoengine.EvidenceReviewRequest{SessionID: "s", Agent: "root", Provider: "p", Model: "root", ProviderFingerprint: providers.RoutingFingerprint(p), RequireLocal: true, Packet: einoengine.EvidenceReviewPacket{Sources: []store.SynthesisEvidence{testRecoveryEvidence("s", "root", "approved")}}}
	expiring := req
	expiring.Packet.Sources = append([]store.SynthesisEvidence(nil), req.Packet.Sources...)
	expiring.Packet.Sources[0].FetchedAt = time.Now()
	finishedWithError := false
	expiringReviewer := independentEvidenceReviewer(catalog, ps, reg, nil, nil, testReviewGuard)
	expiredErr := expiringReviewer(context.Background(), expiring, func(string) error {
		expiring.Packet.Sources[0].FetchedAt = time.Now().Add(-store.SourceReuseTTL)
		return nil
	}, func(_ einoengine.EvidenceReviewResult, err error) error { finishedWithError = err != nil; return err })
	if expiredErr == nil || !finishedWithError || calls.Load() != 0 {
		t.Fatal("expired source reached provider after review-start delay")
	}
	// Local policy runs after the first freshness check and may itself wait.
	// Expiration there must still prevent the provider request.
	expiring.Packet.Sources[0].FetchedAt = time.Now()
	expiringReviewer = independentEvidenceReviewer(catalog, ps, reg, nil, func(string) (bool, error) {
		expiring.Packet.Sources[0].FetchedAt = time.Now().Add(-store.SourceReuseTTL)
		return true, nil
	}, testReviewGuard)
	expiredErr = expiringReviewer(context.Background(), expiring, func(string) error { return nil }, func(_ einoengine.EvidenceReviewResult, err error) error { return err })
	if expiredErr == nil || calls.Load() != 0 {
		t.Fatal("evidence expired during admission reached provider")
	}
	budget := func(string, string) (int, error) {
		model.Tier = "cloud"
		catalog.Set("p", []providers.Model{model})
		return 10000, nil
	}
	reviewer := independentEvidenceReviewer(catalog, ps, reg, budget, nil, testReviewGuard)
	err = reviewer(context.Background(), req, func(string) error { return nil }, func(_ einoengine.EvidenceReviewResult, err error) error { return err })
	if err == nil || calls.Load() != 0 {
		t.Fatalf("changed locality dispatched: err=%v calls=%d", err, calls.Load())
	}
}

func TestIndependentReviewerUsesDistinctPermittedModelWithoutTools(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if body["model"] != "other" || body["tools"] != nil {
			t.Errorf("unexpected request: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "verdict"}}}, "usage": map[string]int{"prompt_tokens": 17, "completion_tokens": 5}})
	}))
	defer srv.Close()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: srv.URL}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	catalog.Set("p", []providers.Model{{ID: "root", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}, {ID: "other", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}})
	req := einoengine.EvidenceReviewRequest{SessionID: "s", Agent: "root", Provider: "p", Model: "root", ProviderFingerprint: providers.RoutingFingerprint(p), RequireLocal: true, Packet: einoengine.EvidenceReviewPacket{Sources: []store.SynthesisEvidence{testRecoveryEvidence("s", "root", "approved")}}}
	reviewer := independentEvidenceReviewer(catalog, ps, registry.New(), func(string, string) (int, error) { return 10000, nil }, nil, testReviewGuard)
	started, finished := false, false
	err = reviewer(context.Background(), req, func(model string) error { started = model == "p/other"; return nil }, func(result einoengine.EvidenceReviewResult, err error) error {
		if err != nil {
			return err
		}
		finished = result.Model == "p/other" && result.Text == "verdict" && result.TokensIn == 17 && result.TokensOut == 5
		return nil
	})
	if err != nil || !started || !finished || calls.Load() != 1 {
		t.Fatalf("err=%v started=%t finished=%t calls=%d", err, started, finished, calls.Load())
	}
}

func TestIndependentReviewerDiscardsResultWhenLocalityChangesInFlight(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "verdict"}}}})
	}))
	defer srv.Close()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: srv.URL}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	entry := providers.Model{ID: "other", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}
	catalog.Set("p", []providers.Model{entry})
	req := einoengine.EvidenceReviewRequest{SessionID: "s", Agent: "root", Provider: "p", Model: "root", ProviderFingerprint: providers.RoutingFingerprint(p), RequireLocal: true, Packet: einoengine.EvidenceReviewPacket{Sources: []store.SynthesisEvidence{testRecoveryEvidence("s", "root", "approved")}}}
	reviewer := independentEvidenceReviewer(catalog, ps, registry.New(), nil, nil, testReviewGuard)
	done := make(chan error, 1)
	committed := false
	go func() {
		done <- reviewer(context.Background(), req, func(string) error { return nil }, func(_ einoengine.EvidenceReviewResult, err error) error { committed = err == nil; return err })
	}() // ctx-ok: fixture releases the HTTP server
	<-entered
	changed := make(chan struct{})
	go func() { entry.Tier = "cloud"; catalog.Set("p", []providers.Model{entry}); close(changed) }()
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Fatal("catalog update blocked by assessment")
	}
	close(release)
	if err := <-done; err == nil || committed {
		t.Fatal("changed-locality assessment was committed")
	}
}

func TestIndependentReviewerUsesOnlyRequestedTimeout(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "verdict"}}}})
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: srv.URL}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	catalog.Set("p", []providers.Model{{ID: "other", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}})
	reviewer := independentEvidenceReviewer(catalog, ps, registry.New(), nil, nil, testReviewGuard)
	req := einoengine.EvidenceReviewRequest{SessionID: "s", Agent: "root", Provider: "p", Model: "root", ProviderFingerprint: providers.RoutingFingerprint(p), RequireLocal: true, Packet: einoengine.EvidenceReviewPacket{Sources: []store.SynthesisEvidence{testRecoveryEvidence("s", "root", "approved")}}}
	done := make(chan error, 1)
	go func() {
		done <- reviewer(t.Context(), req, func(string) error { return nil }, func(_ einoengine.EvidenceReviewResult, err error) error { return err })
	}() // ctx-ok: the test releases or cancels the request
	<-entered
	select {
	case err := <-done:
		t.Fatalf("review ended before release: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil || calls.Load() != 1 {
		t.Fatalf("review failed or retried: %v, calls=%d", err, calls.Load())
	}

	// A separately requested model deadline is still enforced and cancels the request.
	blocked := make(chan struct{})
	unblock := make(chan struct{})
	defer close(unblock)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(blocked)
		select {
		case <-r.Context().Done():
		case <-unblock:
		}
	})
	req.ModelTimeoutMS = 60
	err = reviewer(t.Context(), req, func(string) error { return nil }, func(_ einoengine.EvidenceReviewResult, err error) error { return err })
	select {
	case <-blocked:
	default:
		t.Fatal("timed request was not dispatched")
	}
	if err == nil {
		t.Fatal("explicit model deadline was ignored")
	}
}

func TestEvidenceReviewContextHasNoDefaultDeadline(t *testing.T) {
	ctx, cancel := evidenceReviewContext(t.Context(), 0)
	defer cancel()
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("review acquired an implicit deadline")
	}
	limited, stop := evidenceReviewContext(ctx, 1000)
	defer stop()
	if _, ok := limited.Deadline(); !ok {
		t.Fatal("requested deadline missing")
	}
	stop()
	if limited.Err() != context.Canceled {
		t.Fatal("review cancellation was not propagated")
	}
}

func testReviewGuard(_ context.Context, _ string, _ []store.SynthesisEvidence, _ store.ReviewInstructions, bind func() error) error {
	return bind()
}

// testRecoveryEvidence builds a reusable, host-bound fetch projection with a
// consistent receipt — the shape CheckRecoveryProvenance accepts. Mirrors
// the synthesis package's own fixture; the e2e test owns its copy because
// test helpers do not cross package boundaries.
func testRecoveryEvidence(id, agent, text string) store.SynthesisEvidence {
	now := time.Now().UTC()
	hash := sha256.Sum256([]byte(text))
	return store.SynthesisEvidence{ID: id, Tool: "karta_fetch_url", Text: text, FetchedAt: now, Reusable: true, NativeRef: &store.NativeFetchHistoryReference{MessageID: id, Agent: agent, ViewDigest: hex.EncodeToString(hash[:]), Bytes: int64(len(text)), FetchedAt: now.Format(time.RFC3339Nano), Reusable: true}}
}
