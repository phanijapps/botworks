package modelsdev

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The provenance never carries the URL's query: an operator may put a
// token there, and the provenance is persisted, listed and refreshed.
func TestFetchProvenanceHasNoQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(sample(t)) }))
	t.Cleanup(srv.Close)
	f, err := Fetch(t.Context(), nil, srv.URL+"/api.json?token=SECRET-TOKEN", "", fetchNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Index.Meta().Source; got != srv.URL+"/api.json" {
		t.Fatalf("provenance source = %q; want scheme, host and path only", got)
	}
}

// A redirect is refused whatever client is injected — one that would
// follow redirects included: the refusal lives in Fetch, not in the
// injector's good intentions.
func TestFetchNeverFollowsRedirectsEvenWithAPermissiveClient(t *testing.T) {
	targetHits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetHits++ }))
	t.Cleanup(target.Close)
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/x", http.StatusFound)
	}))
	t.Cleanup(redir.Close)
	permissive := &http.Client{} // the default client follows redirects
	_, err := Fetch(t.Context(), permissive, redir.URL, "", fetchNow)
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("err = %v", err)
	}
	if targetHits != 0 {
		t.Fatalf("the redirect was followed (%d hits on the target)", targetHits)
	}
}

// No character of the body reaches an error string — a JSON syntax
// error would name one. The server's reason phrase does not either.
func TestErrorsCarryNoBodyAndNoReasonPhrase(t *testing.T) {
	_, err := Decode([]byte("SECRET-BODY-MARKER not json"))
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "malformed JSON") || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "character") {
		t.Fatalf("err = %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("SECRET-REASON"))
	}))
	t.Cleanup(srv.Close)
	_, err = Fetch(t.Context(), nil, srv.URL, "", fetchNow)
	if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v", err)
	}
}

// Effort levels from community data are bounded to what the listing's
// contract carries.
func TestSanitizeOptionsBoundsTheLevels(t *testing.T) {
	long := strings.Repeat("x", 33)
	in := []Option{{Type: "effort", Values: append([]string{"", "low", long}, "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q")}, {Type: "toggle"}}
	out := sanitizeOptions(in)
	if out[1].Type != "toggle" || len(out[1].Values) != 0 || len(out[0].Values) != 16 || out[0].Values[0] != "low" {
		t.Fatalf("sanitized = %+v", out)
	}
	for _, v := range out[0].Values {
		if v == "" || v == long {
			t.Fatalf("an empty or over-long level survived: %q", v)
		}
	}
	doc, err := Decode([]byte(`{"v": {"models": {"m": {"id": "m", "reasoning_options": [{"type": "effort", "values": ["", "low"]}]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Vendors["v"].Models["m"].EffortLevels(); len(got) != 1 || got[0] != "low" {
		t.Fatalf("decode kept %v", got)
	}
}

// A hand-edited cache with a null model is refused like any other bad
// document — not a panic at the first catalog read. The envelope is
// re-sealed with a matching digest so only the structural check can.
func TestLoadCacheRefusesANullEntry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(sample(t)) }))
	t.Cleanup(srv.Close)
	f, err := Fetch(t.Context(), nil, srv.URL, "", fetchNow)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if _, err := SaveCache(dataDir, f); err != nil {
		t.Fatal(err)
	}
	doc := f.Index.Document()
	doc.Vendors["zai"].Models["glm-5.3"] = nil
	canonical, err := Canonical(doc)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(canonical)
	meta := f.Index.Meta()
	meta.SHA256 = hex.EncodeToString(sum[:])
	raw, err := json.Marshal(cacheFile{Meta: meta, Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(CachePath(dataDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(dataDir); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a null model entry loaded: %v", err)
	}
}
