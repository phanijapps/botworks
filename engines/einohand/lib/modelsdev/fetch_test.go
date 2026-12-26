package modelsdev

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fetchNow = time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)

// The one request: a GET with the validator, decoded and bundle-ready
// on 200, not-modified on 304, typed failures for everything else.
func TestFetchOutcomes(t *testing.T) {
	sampleBytes := sample(t)
	var gotIfNoneMatch, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIfNoneMatch, gotAccept = r.Header.Get("If-None-Match"), r.Header.Get("Accept")
		switch r.URL.Path {
		case "/api.json":
			w.Header().Set("ETag", `"abc"`)
			_, _ = w.Write(sampleBytes)
		case "/notjson":
			_, _ = w.Write([]byte("SECRET-BODY-MARKER not json"))
		case "/novendors":
			_, _ = w.Write([]byte(`{"a": 1}`))
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 400)))
		case "/redirect":
			http.Redirect(w, r, "http://127.0.0.1:1/elsewhere", http.StatusFound)
		case "/broken":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/missing":
			http.NotFound(w, r)
		default:
			http.Error(w, "?", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	at := func(path string) string { return srv.URL + path }

	f, err := Fetch(t.Context(), nil, at("/api.json"), `"old"`, fetchNow)
	if err != nil {
		t.Fatal(err)
	}
	if f.Status != StatusFetched || f.ETag != `"abc"` || f.CheckedAt != fetchNow || gotIfNoneMatch != `"old"` || gotAccept != "application/json" {
		t.Fatalf("fetched = %+v (validators %q %q)", f, gotIfNoneMatch, gotAccept)
	}
	if v, m := f.Index.Len(); v != 6 || m != 9 || f.Index.Meta().Source != at("/api.json") || f.Index.Meta().FetchedAt != "2026-12-07T18:00:00Z" || f.Index.Meta().ETag != `"abc"` {
		t.Fatalf("index = %d, %d, %+v", v, m, f.Index.Meta())
	}
	if again, err := ReadBundle(f.Gz, f.Index.Meta()); err != nil {
		t.Fatalf("the fetched bundle does not read back: %v", err)
	} else if v, m := again.Len(); v != 6 || m != 9 {
		t.Fatalf("the fetched bundle reads back as %d, %d", v, m)
	}

	notModified := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"abc"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(sampleBytes)
	}))
	t.Cleanup(notModified.Close)
	if f, err := Fetch(t.Context(), nil, notModified.URL, `"abc"`, fetchNow); err != nil || f.Status != StatusNotModified || !f.CheckedAt.Equal(fetchNow) {
		t.Fatalf("not modified = %+v %v", f, err)
	}

	redirectHits := 0
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirectHits++ }))
	t.Cleanup(redirectTarget.Close)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL+"/x", http.StatusFound)
	}))
	t.Cleanup(redir.Close)

	for _, tc := range []struct {
		path string
		want error
		note string
	}{
		{at("/notjson"), ErrRefused, "not a vendor map"},
		{at("/novendors"), ErrRefused, ""},
		{at("/redirect"), ErrRefused, "redirect"},
		{redir.URL + "/x", ErrRefused, "redirect"},
		{"http://catalog.example/api.json", ErrRefused, "https"},
		{"ftp://x/y", ErrRefused, ""},
		{at("/broken"), ErrUnreachable, "500"},
		{at("/missing"), ErrUnreachable, "404"},
		{"http://127.0.0.1:1/api.json", ErrUnreachable, ""},
	} {
		_, err := Fetch(t.Context(), nil, tc.path, "", fetchNow)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v; want %v", tc.path, err, tc.want)
		}
		if tc.note != "" && !strings.Contains(err.Error(), tc.note) {
			t.Errorf("%s: err %q lacks %q", tc.path, err, tc.note)
		}
	}
	if redirectHits != 0 {
		t.Fatalf("a redirect was followed (%d hits on the target)", redirectHits)
	}

	// The body never reaches an error string; neither does a URL's query.
	_, err = Fetch(t.Context(), nil, at("/notjson"), "", fetchNow)
	if strings.Contains(err.Error(), "SECRET-BODY-MARKER") {
		t.Fatalf("the body leaked into the error: %v", err)
	}
	_, err = Fetch(t.Context(), nil, "http://127.0.0.1:1/api.json?token=SECRET-TOKEN", "", fetchNow)
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("the query leaked into the error: %v", err)
	}
	if DescribeURL("https://u:p@h.example/x?token=SECRET-TOKEN#f") != "https://h.example/x" {
		t.Fatal("DescribeURL leaks or mangles")
	}
}

// The size cap is a refusal, not a truncation.
func TestFetchRefusesOversizedDocuments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(strings.Repeat("x", 400))) }))
	t.Cleanup(srv.Close)
	old := MaxDocumentBytes
	MaxDocumentBytes = 100
	t.Cleanup(func() { MaxDocumentBytes = old })
	_, err := Fetch(t.Context(), nil, srv.URL, "", fetchNow)
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("err = %v", err)
	}
}

// ValidateURL: https anywhere, http on loopback only.
func TestValidateURL(t *testing.T) {
	for _, ok := range []string{"https://models.dev/api.json", "http://localhost:9/x", "http://127.0.0.1:9/x", "http://[::1]/x"} {
		if err := ValidateURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://catalog.example/x", "http://10.0.0.5/x", "ftp://x", "/rel", "", "http://"} {
		if err := ValidateURL(bad); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
}

// The cache: absent is no cache; saved reads back with its provenance
// and 0600; a tampered document is refused by its own digest; the
// newest of two snapshots wins, and a tie keeps the first (the pin).
func TestCacheRoundTripAndNewest(t *testing.T) {
	dataDir := t.TempDir()
	if ix, err := LoadCache(dataDir); ix != nil || err != nil {
		t.Fatalf("absent cache = %v, %v", ix, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(sample(t)) }))
	t.Cleanup(srv.Close)
	f, err := Fetch(t.Context(), nil, srv.URL, "", fetchNow)
	if err != nil {
		t.Fatal(err)
	}
	path, err := SaveCache(dataDir, f)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dataDir, "cache", CacheFileName) {
		t.Fatalf("path = %s", path)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cache mode = %v (%v)", info.Mode().Perm(), err)
	}
	cached, err := LoadCache(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if v, m := cached.Len(); v != 6 || m != 9 || cached.Meta().SHA256 != f.Index.Meta().SHA256 || cached.Meta().Source != srv.URL {
		t.Fatalf("cached = %d, %d, %+v", v, m, cached.Meta())
	}
	if _, err := SaveCache(dataDir, Fetched{Status: StatusNotModified}); err == nil {
		t.Fatal("nothing fetched must not be saved")
	}
	// Tampering with the document fails the digest.
	raw, _ := os.ReadFile(path)
	tampered := strings.Replace(string(raw), `"GLM-5.3"`, `"GLM-5.4"`, 1)
	if tampered == string(raw) {
		t.Fatal("the tamper did not take")
	}
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(dataDir); !errors.Is(err, ErrDigest) {
		t.Fatalf("tampered cache err = %v", err)
	}
	if err := os.WriteFile(path, []byte("not a snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(dataDir); !errors.Is(err, ErrInvalid) {
		t.Fatalf("garbage cache err = %v", err)
	}
	// Newest.
	bundled, _ := Bundled()
	older := NewIndex(cached.Document(), Meta{FetchedAt: "2020-01-01T00:00:00Z", Vendors: 1, Models: 1})
	if Newest(bundled, older) != bundled || Newest(older, bundled) != bundled {
		t.Fatal("the newer snapshot wins either way round")
	}
	if Newest(bundled, nil) != bundled || Newest(nil, bundled) != bundled || Newest(nil, nil) != nil {
		t.Fatal("nil handling")
	}
	sameTime := NewIndex(cached.Document(), bundled.Meta())
	if Newest(bundled, sameTime) != bundled {
		t.Fatal("a tie keeps the first — the pin is never displaced by a cache fetched at the same instant")
	}
}
