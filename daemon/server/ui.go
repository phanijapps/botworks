package server

import (
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
)

// The product's web UI (09): an embedded SPA served from the daemon's
// root. Nothing in the donor served a UI — the SPA ran on vite's dev
// server — so this is the daemon's one non-contract surface, and it is
// deliberately subordinate to the contract: mounted AFTER every API
// route, and its fallback never answers an /api/* path.

// MountUI sets the product's web UI: the SPA's build root — the directory
// holding index.html (vite's dist/). Nil = no UI: the daemon serves only
// the contract (07's headless shape).
func (s *Server) MountUI(dist fs.FS) { s.ui = dist }

// mountUI registers the SPA on the router: hashed assets cached
// forever — on a HIT only, never a directory listing or a 404 — index.html
// and the service worker never cached, and every other path the API does
// not own falling back to index.html (client-side routing). An /api/* or
// /v1/* path the contract does not know stays the API's own 404 — clients
// and the conformance suite read those statuses. GET and HEAD both:
// `curl -I /` is the first smoke test anyone runs.
func (s *Server) mountUI(r chi.Router) {
	sub := s.ui
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		log.Printf("zbotd: UI not mounted: %v (the embedded root must hold index.html)", err)
		return
	}
	static := withSPATypes(http.FileServerFS(sub))
	getAndHead(r, "/assets/*", immutableOnHit(sub, static))
	getAndHead(r, "/sw.js", neverCached(static).ServeHTTP)
	getAndHead(r, "/index.html", neverCached(static).ServeHTTP)
	getAndHead(r, "/", neverCached(static).ServeHTTP)
	getAndHead(r, "/*", spaFallback(sub))
}

// getAndHead registers a UI handler for GET and HEAD — chi matches the
// method in its routing tree before any middleware could rewrite it, so
// a HEAD request must have its own node.
func getAndHead(r chi.Router, pattern string, h http.HandlerFunc) {
	r.Get(pattern, h)
	r.Head(pattern, h)
}

// immutableOnHit sets the year-long immutable cache only when the
// request resolves to a real FILE under /assets — a directory listing
// (GET /assets/) or a miss gets a plain 404 with no cache header, so a
// transient miss is never pinned for a year.
func immutableOnHit(sub fs.FS, next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if fi, err := fs.Stat(sub, name); err != nil || fi.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		next.ServeHTTP(w, r)
	}
}

func neverCached(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// spaTypes are the content types Go's mime table misses on a stock
// install — the web manifest decides installability, so it must be right.
var spaTypes = map[string]string{
	".webmanifest": "application/manifest+json",
}

// withSPATypes sets the content type for the extensions Go gets wrong
// (or does not know) before the file server writes its own.
func withSPATypes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for ext, ct := range spaTypes {
			if strings.HasSuffix(r.URL.Path, ext) {
				w.Header().Set("Content-Type", ct)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// spaFallback serves a real file when one exists (favicon, manifest,
// icons) and index.html otherwise — except under /api/ and /v1/ (the
// OpenAI-compatible channel is contract-mounted too), where the API's own
// 404 stands. HEAD is answered like GET by the file server.
func spaFallback(sub fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/api" || strings.HasPrefix(p, "/v1/") || p == "/v1" {
			http.NotFound(w, r)
			return
		}
		// Clean the path the way the file server would (fs.ValidPath
		// rejects ".." and "//") — MountUI takes any fs.FS, and a
		// disk-backed one must not be traversable through the fallback;
		// embed.FS would refuse on its own, a disk FS would not. Serving
		// goes through http.FileServerFS, which cleans again — the
		// structural barrier; this is the second line.
		path := strings.TrimPrefix(path.Clean("/"+p), "/")
		if path == "." {
			path = ""
		}
		w.Header().Set("Cache-Control", "no-cache")
		if path != "" && path != "index.html" && fs.ValidPath(path) {
			if f, err := sub.Open(path); err == nil {
				_ = f.Close()
				withSPATypes(http.FileServerFS(sub)).ServeHTTP(w, r)
				return
			}
		}
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		if _, err := w.Write(data); err != nil {
			return // the client went away mid-shell; nothing to report
		}
	}
}
