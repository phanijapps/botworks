package retrieval

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSourceIndexFreshnessScopeAndRevocation(t *testing.T) {
	now := time.Now()
	index := NewSourceIndex()
	index.now = func() time.Time { return now }
	index.approve("url", "approved evidence", now)
	if got, ok := index.lookup("url"); !ok || !strings.Contains(got, "SHA-256") || !strings.Contains(got, "approved evidence") {
		t.Fatalf("missing provenance: %q %t", got, ok)
	}
	if _, ok := NewSourceIndex().lookup("url"); ok {
		t.Fatal("source crossed session boundary")
	}
	now = now.Add(sourceIndexTTL)
	if _, ok := index.lookup("url"); ok {
		t.Fatal("stale source reused")
	}
	index.approve("url", "new evidence", now)
	index.Close()
	index.approve("url", "after deletion", now)
	if _, ok := index.lookup("url"); ok {
		t.Fatal("closed session cache reused")
	}
}

func TestRetrievalCacheRequiresApprovalAndHonorsNoStore(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/private" {
			w.Header().Set("Cache-Control", "no-store")
		}
		_, _ = w.Write([]byte("source"))
	}))
	defer srv.Close()
	r := NewRetrieval(time.Second, 10)
	r.SetSourceIndex(NewSourceIndex())
	args := retrievalArgs(srv.URL)
	first := r.Exec(t.Context(), args)
	if first.Err != nil || !first.SourceCacheable {
		t.Fatalf("initial: %+v", first)
	}
	second := r.Exec(t.Context(), args)
	if second.Err != nil || calls.Load() != 2 {
		t.Fatal("unapproved response cached")
	}
	r.Approve(args, second.Output, second.SourceFetchedAt)
	third := r.Exec(t.Context(), args)
	if third.Err != nil || !third.SourceCached || !third.SourceCacheable || !third.SourceFetchedAt.Equal(second.SourceFetchedAt) || calls.Load() != 2 {
		t.Fatalf("approved response not reused: %+v", third)
	}
	private := r.Exec(t.Context(), retrievalArgs(srv.URL+"/private"))
	if private.Err != nil || private.SourceCacheable {
		t.Fatalf("no-store response cacheable: %+v", private)
	}
}

func TestFailedSourceIsNeverCached(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()
	r := NewRetrieval(time.Second, 4)
	r.SetSourceIndex(NewSourceIndex())
	args := retrievalArgs(srv.URL)
	if first := r.Exec(t.Context(), args); first.Err == nil {
		t.Fatal("fixture failed to fail")
	}
	if next := r.Exec(t.Context(), args); next.Err != nil || !strings.Contains(next.Output, "recovered") || calls.Load() != 2 {
		t.Fatalf("failure reused: %+v, calls=%d", next, calls.Load())
	}
}
