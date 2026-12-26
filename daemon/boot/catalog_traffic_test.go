package boot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zbot/daemon/chat"
	"zbot/daemon/server"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/eventbus"
)

// catalogTrip answers every request with a tiny catalog and counts.
const tinyCatalog = `{"zai-coding-plan": {"id": "zai-coding-plan", "models": {"m": {"id": "m", "limit": {"context": 32000, "output": 8000}}}}}`

type catalogTrip struct{ hits atomic.Int32 }

func (c *catalogTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	c.hits.Add(1)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Etag": {`"t"`}}, Body: io.NopCloser(strings.NewReader(tinyCatalog))}, nil
}

// The constitution's one exception, measured: through boot, the model
// listing, a provider refresh and a chat run the catalog's client is
// never used; the explicit endpoint uses it exactly once.
func TestNoSnapshotRequestThroughBootListProviderRefreshAndRun(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	// The catalog's ONLY client — installed before ANY store exists (the
	// mount builds one of its own), so a request made anywhere, by
	// anything, is counted.
	trip := &catalogTrip{}
	oldFactory := providers.NewCatalogClient
	providers.NewCatalogClient = func() *http.Client { return &http.Client{Transport: trip} }
	t.Cleanup(func() { providers.NewCatalogClient = oldFactory })
	mounted, _ := mountForTest(t, ctx, home, filepath.Join(home, "config", "mcps"))
	url := "https://catalog.invalid/api.json"
	paths := config.NewPaths(home)
	if err := mkdirAll(paths.ProvidersDir); err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(model.Close)
	ps, err := providers.NewStore(paths, config.Config{
		Providers:    []config.ProviderConfig{{Name: "fake", Type: "openai-compatible", BaseURL: model.URL + "/v1", Catalog: "zai-coding-plan"}},
		ModelCatalog: config.ModelCatalogConfig{URL: &url},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	catalog := providers.NewCatalog()
	wireCatalogFacts(catalog, ps)

	db, err := zbotstore.Open(filepath.Join(home, "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	bus := eventbus.New()
	fc := &capturingCompleter{}
	svc := chat.NewStoreBacked(db, ps, fc, listProv{}, bus, nil)
	svc.SetPromptComposer(func(context.Context, string) (chat.ComposedPrompt, error) {
		return chat.ComposedPrompt{System: "## Role\n\nYou are Karta.\n"}, nil
	})
	wireChatToolPlane(svc, nil, mounted.caps, db, bus, &engineKit{}, providers.NewCatalog())

	api := server.New(ps, providers.NewClient(), catalog, svc, nil, bus, db, nil, nil, nil, nil, "test")
	srv := httptest.NewServer(api.Routes())
	t.Cleanup(srv.Close)

	// 1. Boot, an idle moment, and the listing: nothing is fetched.
	time.Sleep(400 * time.Millisecond)
	res, err := http.Get(srv.URL + "/api/models")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("listing: %v %v", err, res.StatusCode)
	}
	var listing struct {
		Catalog struct {
			Source string `json:"source"`
			Origin string `json:"origin"`
		} `json:"catalog"`
	}
	if err := json.NewDecoder(res.Body).Decode(&listing); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if trip.hits.Load() != 0 {
		t.Fatalf("boot or the listing fetched the catalog (%d requests)", trip.hits.Load())
	}
	if listing.Catalog.Origin != "bundled" || listing.Catalog.Source != modelsdev.DefaultSource {
		t.Fatalf("before any refresh the pin answers: %+v", listing.Catalog)
	}

	// 2. A provider refresh (the fake model's own listing): still nothing.
	res, err = http.Post(srv.URL+"/api/providers/fake/models/refresh", "application/json", nil)
	if err != nil || res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("provider refresh: %v %d %s", err, res.StatusCode, body)
	}
	res.Body.Close()
	if trip.hits.Load() != 0 {
		t.Fatalf("a provider refresh fetched the catalog (%d requests)", trip.hits.Load())
	}

	// 3. A chat run: still nothing.
	fc.responses = []providers.ChatResponse{{Message: providers.ChatMessage{Role: "assistant", Content: "done"}}}
	if out := svc.SendIn(ctx, chat.DefaultSessionID, "hello", "fake", "m"); out.Err != nil {
		t.Fatalf("send: %v", out.Err)
	}
	if trip.hits.Load() != 0 {
		t.Fatalf("a chat run fetched the catalog (%d requests)", trip.hits.Load())
	}

	// 4. The explicit endpoint: exactly one request, and the listing says so.
	res, err = http.Post(srv.URL+"/api/models/catalog/refresh", "application/json", nil)
	if err != nil || res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("catalog refresh: %v %d %s", err, res.StatusCode, body)
	}
	var status struct {
		Origin  string `json:"origin"`
		Source  string `json:"source"`
		Vendors int    `json:"vendors"`
	}
	if err := json.NewDecoder(res.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if trip.hits.Load() != 1 {
		t.Fatalf("the endpoint must make exactly one request; made %d", trip.hits.Load())
	}
	if status.Origin != "refreshed" || status.Source != url || status.Vendors != 1 {
		t.Fatalf("status after the refresh: %+v", status)
	}
	res, err = http.Get(srv.URL + "/api/models")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(res.Body).Decode(&listing); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if listing.Catalog.Origin != "refreshed" || trip.hits.Load() != 1 {
		t.Fatalf("after the refresh: %+v, requests %d", listing.Catalog, trip.hits.Load())
	}
}
