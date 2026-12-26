package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zbot/zh/domain"
)

func retrievalArgs(url string) string {
	body, _ := json.Marshal(map[string]string{"url": url})
	return string(body)
}

func TestRetrievalRetriesAndHostBudget(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("source evidence"))
	}))
	defer srv.Close()
	r := NewRetrieval(time.Second, 2)
	if got := r.Exec(t.Context(), retrievalArgs(srv.URL)); got.Err != nil || !strings.Contains(got.Output, "source evidence") {
		t.Fatalf("bounded retry: %+v", got)
	}
	if got := r.Exec(t.Context(), retrievalArgs(srv.URL+"/another")); got.Err == nil || !strings.Contains(got.Err.Error(), "attempt limit reached") {
		t.Fatalf("host budget: %+v", got)
	}
	if calls.Load() != 2 {
		t.Fatalf("attempts=%d", calls.Load())
	}
}

func TestRetrievalSharesOnlyInflightReads(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		_, _ = w.Write([]byte("evidence"))
	}))
	defer srv.Close()
	r := NewRetrieval(time.Second, 4)
	result := make(chan domain.Result, 2)
	go func() { result <- r.Exec(t.Context(), retrievalArgs(srv.URL+"#one")) }()
	<-entered
	go func() { result <- r.Exec(t.Context(), retrievalArgs(srv.URL+"#two")) }()
	// Hold the owner while the second caller joins the identical URL.
	time.Sleep(30 * time.Millisecond)
	close(release)
	for range 2 {
		if got := <-result; got.Err != nil || !strings.Contains(got.Output, "evidence") {
			t.Fatalf("shared read: %+v", got)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one in-flight HTTP read, got %d", calls.Load())
	}
	if got := r.Exec(t.Context(), retrievalArgs(srv.URL)); got.Err != nil {
		t.Fatal(got.Err)
	}
	if calls.Load() != 2 {
		t.Fatal("completed reads must not be cached before hook approval")
	}
}

func TestSharedReadSurvivesOneChildCancellation(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		_, _ = w.Write([]byte("evidence"))
	}))
	defer server.Close()
	r := NewRetrieval(time.Second, 4)
	r.SetGoalContext(t.Context())
	firstCtx, cancel := context.WithCancel(t.Context())
	first, second := make(chan domain.Result, 1), make(chan domain.Result, 1)
	go func() { first <- r.Exec(firstCtx, retrievalArgs(server.URL)) }()
	<-entered
	go func() { second <- r.Exec(t.Context(), retrievalArgs(server.URL)) }()
	deadline := time.Now().Add(time.Second)
	for {
		r.mu.Lock()
		call := r.inflight[server.URL]
		joined := call != nil && call.waiters == 2
		r.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second waiter did not join")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if got := <-first; !errors.Is(got.Err, context.Canceled) {
		t.Fatalf("cancelled child: %+v", got)
	}
	close(release)
	if got := <-second; got.Err != nil || !strings.Contains(got.Output, "evidence") {
		t.Fatalf("sibling lost read: %+v", got)
	}
}

func TestRetrievalTimeoutAndNonRetryableResponse(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		message string
	}{
		{"slow", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, "deadline"},
		{"rate limited", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "later", http.StatusTooManyRequests) }, "HTTP 429"},
		{"partial content", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("apparently sufficient"))
		}, "partial source"},
		{"content range", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-9/100")
			_, _ = w.Write([]byte("fragment"))
		}, "partial source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); tc.handler(w, r) }))
			defer srv.Close()
			r := NewRetrieval(30*time.Millisecond, 3)
			got := r.Exec(t.Context(), retrievalArgs(srv.URL))
			if got.Err == nil || !strings.Contains(got.Err.Error(), tc.message) || calls.Load() != 1 {
				t.Fatalf("result=%+v calls=%d", got, calls.Load())
			}
		})
	}
}

func TestRetrievalConcurrentAttemptLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	r := NewRetrieval(time.Second, 2)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() { _ = r.Exec(context.Background(), retrievalArgs(fmt.Sprintf("%s/source-%d", srv.URL, i))) })
	} // ctx-ok: test fixture lifetime is owned by WaitGroup
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatalf("host received %d calls, want 2", calls.Load())
	}
}

func TestRetrievalRejectsInvalidAndOversizedSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxRetrievedBytes+1)))
	}))
	defer srv.Close()
	r := NewRetrieval(time.Second, 4)
	for _, addr := range []string{"file:///etc/passwd", "https://user:pass@example.com", srv.URL} {
		if got := r.Exec(t.Context(), retrievalArgs(addr)); got.Err == nil {
			t.Fatalf("accepted %q", addr)
		}
	}
}
