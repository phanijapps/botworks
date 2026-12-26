package server

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// The product's UI (09): served from the root after the contract, with
// the contract keeping precedence — an /api/* path the contract does not
// know stays the API's own 404 and never becomes the app shell.
// uiFS is a built SPA's dist root: index.html at its top.
func uiFS() fs.FS {
	return fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>Karta</title><script src=\"/assets/app-abc.js\"></script>")},
		"assets/app-abc.js":    {Data: []byte("console.log('karta')")},
		"icon-192.png":         {Data: []byte("\x89PNG")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Karta"}`)},
	}
}

// get probes a running daemon over the loopback (the request guard
// rejects a non-loopback Host, as it should).
func get(t *testing.T, h http.Handler, path string) *http.Response {
	t.Helper()
	daemon := httptest.NewServer(h)
	t.Cleanup(daemon.Close)
	res, err := http.Get(daemon.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestMountUIServesTheSPAAfterTheContract(t *testing.T) {
	t.Parallel()
	srv := &Server{version: "test"}
	srv.MountUI(uiFS())
	h := srv.Routes()

	if res := get(t, h, "/"); res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("GET /: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	} else if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("index.html must never be cached: %q", cc)
	}
	res := get(t, h, "/assets/app-abc.js")
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("hashed asset: %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	// A real file is served as itself (its own content type); only a
	// MISSING non-API path falls back to the shell.
	for real, want := range map[string]string{"/icon-192.png": "image/png", "/manifest.webmanifest": "application/manifest+json"} {
		if r := get(t, h, real); r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), want) {
			t.Fatalf("%s: want %s, got %d %q", real, want, r.StatusCode, r.Header.Get("Content-Type"))
		}
	}
	if res := get(t, h, "/sessions/anything"); res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("a client-side route must serve the app shell: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// A traversal attempt is cleaned to the root and served the shell —
	// never a file outside the SPA (the fallback cleans like the file
	// server; MountUI may take a disk-backed FS). Sent RAW: Go's client
	// would normalize the path before it left, which is not what a
	// hostile client does.
	for _, raw := range []string{"/../../../../etc/passwd", "/a/../../index.html", "/assets/../../secret"} {
		req := httptest.NewRequest(http.MethodGet, raw, nil)
		req.Host = "127.0.0.1" // the request guard's loopback rule
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		// Either the app shell (the fallback cleaned the path to the
		// root) or a 404 (the /assets/* route cleaned it and found
		// nothing) — never a 200 with a file's content type.
		shell := rec.Code == 200 && strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html")
		if !shell && rec.Code != 404 {
			t.Fatalf("raw %q: want the app shell or 404, got %d %q", raw, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	if res := get(t, h, "/api/nope"); res.StatusCode != 404 || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("an unknown API path must stay the API's 404, never the shell: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if res := get(t, h, "/healthz"); res.StatusCode != 200 || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("the contract's own routes keep precedence: /healthz %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if res := get(t, h, "/api/wards"); res.StatusCode != 404 || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("the unmounted ward route (no vault here) must stay a plain 404: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

func TestNoUIMeansHeadless(t *testing.T) {
	t.Parallel()
	srv := &Server{version: "test"}
	if res := get(t, srv.Routes(), "/"); res.StatusCode != 404 {
		t.Fatalf("without a UI the root is 404: %d", res.StatusCode)
	}
}

// naiveDiskFS is the kind of fs.FS a product might hand MountUI: it
// joins the name onto a root with NO validation — exactly what the
// fallback's clean must defend against (the stdlib FS types validate on
// their own, so a MapFS test could never see the difference).
type naiveDiskFS struct{ root string }

func (d naiveDiskFS) Open(name string) (fs.File, error) { return os.Open(filepath.Join(d.root, name)) }

// TestMountUITraversalAgainstANaiveFS: a raw ".." path must never serve a
// file outside the SPA root, even when the FS itself would allow it.
//
// Why this holds (and why it cannot be falsified by removing the
// fallback's clean alone): the fallback only PROBES existence with its
// own Open and serves through http.FileServerFS, which cleans the path —
// so the structural barrier is the file server; the fallback's clean and
// ValidPath check are a second line (a future change that served the
// probed file directly would need them). The test pins the property.
func TestMountUITraversalAgainstANaiveFS(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "index.html"), []byte("<!doctype html><title>K</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := &Server{version: "test"}
	srv.MountUI(naiveDiskFS{filepath.Join(root, "dist")})
	h := srv.Routes()
	for _, raw := range []string{"/../secret.txt", "/x/../../secret.txt", "/%2e%2e/secret.txt"} {
		req := httptest.NewRequest(http.MethodGet, raw, nil)
		req.Host = "127.0.0.1"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "OUTSIDE") {
			t.Fatalf("raw %q read a file outside the SPA root", raw)
		}
	}
}

// TestMountUIEdges (09, reviewer P2s): HEAD is answered like GET (the
// first smoke test anyone runs); /assets/ is never a directory listing
// and a miss under /assets/ is never pinned immutable; the OpenAI-
// compatible channel (/v1) stays the API's like /api; and the content
// type the wrapper sets is exactly the one Go's mime table misses.
func TestMountUIEdges(t *testing.T) {
	t.Parallel()
	srv := &Server{version: "test"}
	srv.MountUI(uiFS())
	daemon := httptest.NewServer(srv.Routes())
	t.Cleanup(daemon.Close)

	head, err := http.Head(daemon.URL + "/")
	if err != nil || head.StatusCode != 200 || !strings.HasPrefix(head.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("HEAD /: %d %s %v", head.StatusCode, head.Header.Get("Content-Type"), err)
	}
	_ = head.Body.Close()

	for _, p := range []string{"/assets/", "/assets/missing.js"} {
		res, err := http.Get(daemon.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 || strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: want a plain 404 with no immutable header, got %d %q", p, res.StatusCode, res.Header.Get("Cache-Control"))
		}
	}
	res, err := http.Get(daemon.URL + "/v1/nope")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 || strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("/v1/nope: want the API's 404, never the shell: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// withSPATypes, directly: the header is set BEFORE the next handler
	// writes — on a host whose mime table lacks the type, that is the
	// whole point.
	var seen string
	w := withSPATypes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = w.Header().Get("Content-Type")
	}))
	w.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	if seen != "application/manifest+json" {
		t.Fatalf("withSPATypes must set the manifest type before next: %q", seen)
	}
	seen = ""
	w.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if seen != "" {
		t.Fatalf("withSPATypes must not touch other types: %q", seen)
	}
}
