package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
)

func catalogDoc(context int) []byte {
	return []byte(`{"zai-coding-plan": {"id": "zai-coding-plan", "api": "https://api.z.ai/api/coding/paas/v4", "models": {"glm-5.3": {"id": "glm-5.3", "tool_call": true, "reasoning": true, "reasoning_options": [{"type": "effort", "values": ["low", "max"]}], "limit": {"context": ` + strconv.Itoa(context) + `, "output": 22222}}}}}`)
}

type served struct {
	body, etag string
}

// The headline promise: a refreshed snapshot re-resolves what is already
// catalogued, with no provider traffic; a not-modified keeps it; a
// failure keeps it; the cache survives a restart.
func TestRefreshedSnapshotReResolvesCataloguedModelsWithoutProviderTraffic(t *testing.T) {
	if _, err := modelsdev.Bundled(); err != nil {
		t.Skipf("no bundled snapshot: %v", err)
	}
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The provider: a local server whose every hit is counted. It is bound
	// to a catalog vendor by DECLARATION, so its address can be local.
	var providerHits atomic.Int32
	provSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerHits.Add(1)
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"glm-5.3"}]}`))
	}))
	t.Cleanup(provSrv.Close)

	// The catalog: a local server serving whichever document is current,
	// with an ETag per document, answering 304 to the validator it gave.
	var current atomic.Value
	current.Store(served{string(catalogDoc(111111)), `"v1"`})
	catSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := current.Load().(served)
		w.Header().Set("ETag", c.etag)
		if r.Header.Get("If-None-Match") == c.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write([]byte(c.body))
	}))
	t.Cleanup(catSrv.Close)
	url := catSrv.URL
	cfg := config.Config{
		Providers:    []config.ProviderConfig{{Name: "zai", Type: "openai-compatible", BaseURL: provSrv.URL, Catalog: "zai-coding-plan"}},
		ModelCatalog: config.ModelCatalogConfig{URL: &url},
	}
	store, err := NewStore(paths, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := NewCatalog()
	catalog.SetEnrich(store.Enrich())
	catalog.LoadEntry("zai", []Model{{ID: "glm-5.3"}}, time.Now())

	// The pin answers first — bound by the declaration.
	if m := catalog.ModelOrID("zai", "glm-5.3"); m.CatalogScope != modelsdev.ScopeBound || m.CatalogContext != 1000000 {
		t.Fatalf("before the refresh: %+v", m)
	}
	if st := store.CatalogStatus(); st.Origin != OriginBundled || st.Source != modelsdev.DefaultSource || st.Vendors == 0 {
		t.Fatalf("status before: %+v", st)
	}
	// One provider discovery, as the daemon's refresh does — the counter
	// must not move again.
	provider, _ := store.Lookup("zai")
	models, err := NewClient().ListModels(context.Background(), provider, "")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Set("zai", models)
	if providerHits.Load() != 1 {
		t.Fatalf("provider hits after discovery = %d", providerHits.Load())
	}

	changes := 0
	store.SetOnSnapshotChange(func() { changes++ })
	// A fetched snapshot becomes active and re-resolves the catalogued model.
	st, err := store.RefreshCatalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Origin != OriginRefreshed || st.Source != url || st.Vendors != 1 || st.Models != 1 || st.ETag != `"v1"` || st.LastCheckedAt == "" {
		t.Fatalf("status after the first refresh: %+v", st)
	}
	if m := catalog.ModelOrID("zai", "glm-5.3"); m.CatalogContext != 111111 || m.CatalogOutput != 22222 || len(m.CatalogEffortLevels) != 2 || m.ContextWindow != 0 {
		t.Fatalf("after the first refresh: %+v", m)
	}
	// The persisted row did not change — only the derived facts did.
	if raw, _, _ := catalog.Get("zai"); raw[0].CatalogContext != 0 {
		t.Fatalf("a derived fact leaked into the stored entry: %+v", raw[0])
	}

	// A new document: fetched again, re-resolved again, still no provider traffic.
	current.Store(served{string(catalogDoc(222222)), `"v2"`})
	if st, err = store.RefreshCatalog(context.Background()); err != nil || st.ETag != `"v2"` {
		t.Fatalf("second refresh: %+v %v", st, err)
	}
	if m := catalog.ModelOrID("zai", "glm-5.3"); m.CatalogContext != 222222 {
		t.Fatalf("after the second refresh: %+v", m)
	}
	if changes != 2 {
		t.Fatalf("the snapshot-change hook fired %d times; want one per activation", changes)
	}
	// Not modified: everything stays, the check advances (the in-memory
	// check is precise; the reported form is to the second).
	before := *store.checked.Load()
	time.Sleep(10 * time.Millisecond)
	st2, err := store.RefreshCatalog(context.Background())
	if err != nil || st2.ETag != `"v2"` || st2.Origin != OriginRefreshed {
		t.Fatalf("not modified: %+v %v", st2, err)
	}
	if after := *store.checked.Load(); !after.After(before) || st2.LastCheckedAt == "" {
		t.Fatalf("the last check did not advance: %v → %v", before, after)
	}
	if st2.Note == "" || !strings.Contains(st2.Note, "not modified") {
		t.Fatalf("a not-modified refresh must say so: %+v", st2)
	}
	if store.CatalogError() != nil {
		t.Fatalf("a healthy snapshot has no catalog error: %v", store.CatalogError())
	}
	if m := catalog.ModelOrID("zai", "glm-5.3"); m.CatalogContext != 222222 {
		t.Fatalf("after not-modified: %+v", m)
	}
	// The cache survives a restart: a new store over the same home reads it.
	again, err := NewStore(paths, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	if st := again.CatalogStatus(); st.Origin != OriginRefreshed || st.ETag != `"v2"` || st.LastCheckedAt == "" {
		t.Fatalf("a restarted daemon lost the cache or its last check: %+v", st)
	}
	if m := again.Enrich()("zai", Model{ID: "glm-5.3"}); m.CatalogContext != 222222 {
		t.Fatalf("a restarted daemon did not re-resolve from the cache: %+v", m)
	}

	// A failure keeps the active snapshot.
	catSrv.Close()
	if st, err = store.RefreshCatalog(context.Background()); !errors.Is(err, modelsdev.ErrUnreachable) || st.Origin != OriginRefreshed || st.ETag != `"v2"` {
		t.Fatalf("a failed refresh changed something: %+v %v", st, err)
	}
	if m := catalog.ModelOrID("zai", "glm-5.3"); m.CatalogContext != 222222 {
		t.Fatalf("after a failed refresh: %+v", m)
	}
	if providerHits.Load() != 1 {
		t.Fatalf("a refresh dialed the provider %d times", providerHits.Load()-1)
	}
}

// `url: ""` removes the operation; the pin still answers. An absent
// section means the public catalog — requested only on an explicit
// refresh, typed when it fails, the pin kept.
func TestRefreshCatalogDisabledAndUnconfigured(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	empty := ""
	store, err := NewStore(paths, config.Config{ModelCatalog: config.ModelCatalogConfig{URL: &empty}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if _, err := store.RefreshCatalog(context.Background()); !errors.Is(err, ErrCatalogDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	if st := store.CatalogStatus(); st.Origin != OriginBundled {
		t.Fatalf("the pin must still answer: %+v", st)
	}
	defPaths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(defPaths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	defaults, err := NewStore(defPaths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(defaults.Close)
	defaults.SetCatalogClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})})
	st, err := defaults.RefreshCatalog(context.Background())
	if !errors.Is(err, modelsdev.ErrUnreachable) || st.Origin != OriginBundled || st.Source != modelsdev.DefaultSource {
		t.Fatalf("default URL, offline: %+v %v", st, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
