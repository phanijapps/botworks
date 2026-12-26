package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	apigen "zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
)

// tripFunc is a counting transport for the catalog's client.
type tripFunc func(*http.Request) (*http.Response, error)

func (f tripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonTrip(status int, etag, body string, hits *atomic.Int32) tripFunc {
	return func(*http.Request) (*http.Response, error) {
		hits.Add(1)
		h := http.Header{}
		if etag != "" {
			h.Set("ETag", etag)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

const tinyCatalog = `{"zai-coding-plan": {"id": "zai-coding-plan", "models": {"m": {"id": "m", "limit": {"context": 32000, "output": 8000}}}}}`

// catalogServer builds the HTTP surface over a store whose catalog client
// is the given transport.
func catalogServer(t *testing.T, cfg config.Config, trip http.RoundTripper) (*httptest.Server, *providers.Store) {
	t.Helper()
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, cfg, newFakeSecrets())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	if trip != nil {
		store.SetCatalogClient(&http.Client{Transport: trip})
	}
	s := New(store, providers.NewClient(), providers.NewCatalog(), nil, nil, nil, nil, nil, nil, nil, nil, "test")
	srv := httptest.NewServer(s.Routes())
	t.Cleanup(srv.Close)
	return srv, store
}

// listingStatus reads the snapshot status the listing reports.
func listingStatus(t *testing.T, base string) apigen.ModelCatalogStatus {
	t.Helper()
	res := doJSON(t, http.MethodGet, base+"/api/models", "")
	var listing apigen.ModelCatalog
	if err := json.NewDecoder(res.Body).Decode(&listing); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if listing.Catalog == nil {
		t.Fatal("the listing carries no snapshot status")
	}
	return *listing.Catalog
}

var lastRefreshBody string

func refresh(t *testing.T, base string) (int, apigen.ModelCatalogStatus, string) {
	t.Helper()
	res := doJSON(t, http.MethodPost, base+"/api/models/catalog/refresh", "")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	lastRefreshBody = string(body)
	var status apigen.ModelCatalogStatus
	_ = json.Unmarshal(body, &status)
	var e struct{ Code string }
	_ = json.Unmarshal(body, &e)
	return res.StatusCode, status, e.Code
}

// Every outcome of the one explicit request, through the contract:
// disabled is 404 with nothing fetched; a good document is fetched once
// and reported; not-modified keeps it and advances the check; a bad
// document, a redirect, a non-https URL or an unreachable catalog is a
// typed 502 that changes nothing.
func TestCatalogRefreshIsExplicitAndOfflineSafe(t *testing.T) {
	const public = "https://catalog.invalid/api.json"

	t.Run("disabled: the operation does not exist and nothing is fetched", func(t *testing.T) {
		var hits atomic.Int32
		empty := ""
		srv, _ := catalogServer(t, config.Config{ModelCatalog: config.ModelCatalogConfig{URL: &empty}}, jsonTrip(200, "", tinyCatalog, &hits))
		code, _, errCode := refresh(t, srv.URL)
		if code != http.StatusNotFound || errCode != "not_found" || hits.Load() != 0 {
			t.Fatalf("code %d %q, hits %d", code, errCode, hits.Load())
		}
		if st := listingStatus(t, srv.URL); st.RefreshEnabled {
			t.Fatal("with no URL the listing must say the refresh does not exist")
		}
	})

	t.Run("unconfigured means the public catalog: offline is typed and the pin stays", func(t *testing.T) {
		var hits atomic.Int32
		srv, _ := catalogServer(t, config.Config{}, tripFunc(func(r *http.Request) (*http.Response, error) {
			hits.Add(1)
			if r.URL.String() != modelsdev.DefaultSource {
				t.Errorf("requested %s, want the public catalog", r.URL)
			}
			return nil, errors.New("offline")
		}))
		code, _, errCode := refresh(t, srv.URL)
		if code != http.StatusBadGateway || errCode != "catalog_unreachable" || hits.Load() != 1 {
			t.Fatalf("code %d %q, hits %d", code, errCode, hits.Load())
		}
		if st := listingStatus(t, srv.URL); st.Origin != apigen.ModelCatalogStatusOriginBundled || st.Source != modelsdev.DefaultSource || st.Vendors == 0 {
			t.Fatalf("the pin must be reported unchanged: %+v", st)
		}
	})

	t.Run("a good document: fetched once, active with provenance; not modified keeps it", func(t *testing.T) {
		var hits atomic.Int32
		url := public
		var validator atomic.Value
		srv, _ := catalogServer(t, config.Config{ModelCatalog: config.ModelCatalogConfig{URL: &url}}, tripFunc(func(r *http.Request) (*http.Response, error) {
			hits.Add(1)
			validator.Store(r.Header.Get("If-None-Match"))
			if r.Header.Get("If-None-Match") == `"t"` {
				return &http.Response{StatusCode: http.StatusNotModified, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Etag": {`"t"`}}, Body: io.NopCloser(strings.NewReader(tinyCatalog))}, nil
		}))
		code, status, _ := refresh(t, srv.URL)
		if code != http.StatusOK || status.Origin != apigen.ModelCatalogStatusOriginRefreshed || status.Source != url || status.Vendors != 1 || status.Models != 1 || status.Etag == nil || *status.Etag != `"t"` || status.LastCheckedAt == nil || hits.Load() != 1 {
			t.Fatalf("after the fetch: code %d, %+v, hits %d", code, status, hits.Load())
		}
		if validator.Load() != "" {
			t.Fatalf("the first request must carry no validator; sent %q", validator.Load())
		}
		if !status.RefreshEnabled {
			t.Fatal("a configured URL means the refresh exists")
		}
		code, status, _ = refresh(t, srv.URL)
		if code != http.StatusOK || status.Origin != apigen.ModelCatalogStatusOriginRefreshed || status.Etag == nil || hits.Load() != 2 || status.LastCheckedAt == nil {
			t.Fatalf("after not-modified: code %d, %+v, hits %d", code, status, hits.Load())
		}
		if validator.Load() != `"t"` {
			t.Fatalf("the second request must carry the stored validator; sent %q", validator.Load())
		}
	})

	t.Run("bad documents keep the old snapshot", func(t *testing.T) {
		for _, tc := range []struct {
			name, body string
			code       int
			url        string
		}{
			{"not json", "SECRET not json", http.StatusOK, public},
			{"no vendor map", `{"a": 1}`, http.StatusOK, public},
			{"a model without an id", `{"v": {"models": {"": {}}}}`, http.StatusOK, public},
			{"a redirect", "", http.StatusFound, public},
			{"a server error", "", http.StatusInternalServerError, public},
		} {
			var hits atomic.Int32
			url := tc.url
			srv, _ := catalogServer(t, config.Config{ModelCatalog: config.ModelCatalogConfig{URL: &url}}, jsonTrip(tc.code, "", tc.body, &hits))
			code, _, errCode := refresh(t, srv.URL)
			want := "catalog_invalid"
			if tc.code == http.StatusInternalServerError {
				want = "catalog_unreachable"
			}
			if code != http.StatusBadGateway || errCode != want {
				t.Errorf("%s: code %d %q", tc.name, code, errCode)
			}
			if st := listingStatus(t, srv.URL); st.Origin != apigen.ModelCatalogStatusOriginBundled {
				t.Errorf("%s: the active snapshot changed: %+v", tc.name, st)
			}
			if strings.Contains(lastRefreshBody, "SECRET") {
				t.Errorf("%s: the body leaked into the response: %s", tc.name, lastRefreshBody)
			}
		}
		// Too large: the cap is the catalog package's; lowered for the test.
		var hits atomic.Int32
		url := public
		old := modelsdev.MaxDocumentBytes
		modelsdev.MaxDocumentBytes = 64
		t.Cleanup(func() { modelsdev.MaxDocumentBytes = old })
		srv, _ := catalogServer(t, config.Config{ModelCatalog: config.ModelCatalogConfig{URL: &url}}, jsonTrip(200, "", strings.Repeat("x", 200), &hits))
		if code, _, errCode := refresh(t, srv.URL); code != http.StatusBadGateway || errCode != "catalog_invalid" {
			t.Fatalf("oversized: code %d %q", code, errCode)
		}
	})

	t.Run("a non-https catalog URL is refused before any request", func(t *testing.T) {
		var hits atomic.Int32
		url := "http://catalog.example/api.json"
		srv, _ := catalogServer(t, config.Config{ModelCatalog: config.ModelCatalogConfig{URL: &url}}, jsonTrip(200, "", tinyCatalog, &hits))
		code, _, errCode := refresh(t, srv.URL)
		if code != http.StatusBadGateway || errCode != "catalog_invalid" || hits.Load() != 0 {
			t.Fatalf("code %d %q, hits %d", code, errCode, hits.Load())
		}
	})
}

// The listing and the per-provider list carry the snapshot's facts with
// their source and scope, and the snapshot's status.
func TestListModelsCarriesCatalogFacts(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"glm-5.3"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(provider.Close)
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{
		{Name: "zai", Type: "openai-compatible", BaseURL: provider.URL + "/v1", Catalog: "zai-coding-plan"},
		{Name: "ollama", Type: "openai-compatible", BaseURL: "http://localhost:11434/v1"},
	}}, newFakeSecrets())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	catalog := providers.NewCatalog()
	catalog.SetEnrich(store.Enrich())
	catalog.Set("zai", []providers.Model{{ID: "glm-5.3"}, {ID: "mystery"}})
	catalog.Set("ollama", []providers.Model{{ID: "glm-5.3:cloud", ContextWindow: 1048576}})
	s := New(store, providers.NewClient(), catalog, nil, nil, nil, nil, nil, nil, nil, nil, "test")
	srv := httptest.NewServer(s.Routes())
	t.Cleanup(srv.Close)

	res := doJSON(t, http.MethodGet, srv.URL+"/api/models", "")
	var listing apigen.ModelCatalog
	if err := json.NewDecoder(res.Body).Decode(&listing); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if listing.Catalog == nil || listing.Catalog.Origin != apigen.ModelCatalogStatusOriginBundled || listing.Catalog.Source != modelsdev.DefaultSource || listing.Catalog.Vendors != 328 || listing.Catalog.Models != 9915 {
		t.Fatalf("catalog status = %+v", listing.Catalog)
	}
	if len(listing.Models) != 3 {
		t.Fatalf("entries = %+v", listing.Models)
	}
	byID := map[string]apigen.ModelEntry{}
	for _, e := range listing.Models {
		byID[string(e.Provider)+"/"+e.Id] = e
	}
	zai := byID["zai/glm-5.3"]
	if zai.WindowSource == nil || *zai.WindowSource != apigen.WindowSource("catalog") || zai.EffectiveWindow == nil || *zai.EffectiveWindow != 1000000 || zai.InputBudget == nil || *zai.InputBudget != 936000 {
		t.Fatalf("zai/glm-5.3 window = %+v", zai)
	}
	if zai.OutputLimit == nil || *zai.OutputLimit != 131072 || zai.Tools == nil || *zai.Tools != apigen.Supported || zai.Reasoning == nil || !*zai.Reasoning || zai.AcceptedEfforts == nil || len(*zai.AcceptedEfforts) != 3 || zai.MetadataScope == nil || *zai.MetadataScope != apigen.Bound || zai.ContextWindow != nil {
		t.Fatalf("zai/glm-5.3 facts = %+v", zai)
	}
	mystery := byID["zai/mystery"]
	if mystery.MetadataScope != nil || mystery.Tools != nil || mystery.OutputLimit != nil || *mystery.WindowSource != apigen.WindowSource("fallback") || *mystery.EffectiveWindow != 128000 {
		t.Fatalf("zai/mystery = %+v", mystery)
	}
	ol := byID["ollama/glm-5.3:cloud"]
	if *ol.WindowSource != apigen.WindowSource("ollama") || ol.ContextWindow == nil || *ol.ContextWindow != 1048576 || ol.MetadataScope == nil || *ol.MetadataScope != apigen.Cross || ol.Tools != nil || ol.Reasoning != nil || ol.OutputLimit == nil || *ol.OutputLimit != 16384 {
		t.Fatalf("ollama/glm-5.3:cloud = %+v", ol)
	}

	// The per-provider list labels its models the same way.
	res = doJSON(t, http.MethodPost, srv.URL+"/api/providers/zai/models/refresh", "")
	var list apigen.ModelList
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("provider refresh: %d %v", res.StatusCode, err)
	}
	res.Body.Close()
	if len(list.Models) != 1 || list.Models[0].EffectiveWindow == nil || *list.Models[0].EffectiveWindow != 1000000 || *list.Models[0].WindowSource != apigen.WindowSource("catalog") || *list.Models[0].MetadataScope != apigen.Bound || *list.Models[0].OutputLimit != 131072 {
		t.Fatalf("per-provider list = %+v", list.Models)
	}

	// `catalog:` is visible on the provider, and an edit keeps it.
	res = doJSON(t, http.MethodGet, srv.URL+"/api/providers", "")
	var providersList apigen.ProviderList
	if err := json.NewDecoder(res.Body).Decode(&providersList); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	for _, p := range providersList.Providers {
		if p.Name == "zai" && (p.Catalog == nil || *p.Catalog != "zai-coding-plan") {
			t.Fatalf("zai = %+v", p)
		}
		if p.Name == "ollama" && p.Catalog != nil {
			t.Fatalf("ollama = %+v", p)
		}
	}
}
