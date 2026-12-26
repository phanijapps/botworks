package server

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func postShutdown(url string, contentType, token string) *http.Response {
	return postShutdownAs(url, "", contentType, token)
}

// postShutdownAs sends the shutdown with a given Host header — how a test
// stages "not the operator at the machine" over real loopback HTTP.
func postShutdownAs(url, host, contentType, token string) *http.Response {
	req, _ := http.NewRequest(http.MethodPost, url+"/api/admin/shutdown", nil)
	if host != "" {
		req.Host = host
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	return res
}

// daemon-parity-2 D-N3: 202 then the stop fires; the bearer when a token is
// set; a foreign Origin or a non-JSON content type refused by the guard
// BEFORE the handler; an exposed bind refuses without a token.
func TestShutdownEndpoint(t *testing.T) {
	s := &Server{}
	var fired atomic.Int32
	s.SetShutdown(func() { fired.Add(1) })
	// The guard + the handler on a scratch mux (the daemon harness builds
	// its own Server; these layers are what the change adds).
	mux := http.NewServeMux()
	mux.HandleFunc("/api/admin/shutdown", func(w http.ResponseWriter, r *http.Request) { s.ShutdownDaemon(w, r) })
	guarded := guardMutations(mux)
	scratch := httptest.NewServer(guarded)
	t.Cleanup(scratch.Close)

	// 1. loopback posture, no token: 202, the stop fires once.
	if res := postShutdown(scratch.URL, "application/json", ""); res == nil || res.StatusCode != http.StatusAccepted {
		t.Fatalf("no-token stop: %v", res)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && fired.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if fired.Load() != 1 {
		t.Fatalf("the stop fired %d times, want 1", fired.Load())
	}
	// 2. a non-JSON content type is refused by the guard before the handler.
	fired.Store(0)
	if res := postShutdown(scratch.URL, "text/plain", ""); res == nil || res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain stop: %v", res)
	}
	// 3. a foreign Origin is refused by the guard.
	req, _ := http.NewRequest(http.MethodPost, scratch.URL+"/api/admin/shutdown", nil)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign-origin stop: %v %v", res, err)
	}
	time.Sleep(80 * time.Millisecond)
	if fired.Load() != 0 {
		t.Fatalf("a refused request fired the stop")
	}
	// 4. with a token set: no/wrong bearer → 401; right bearer → 202.
	s.SetV1Token("secret")
	if res := postShutdown(scratch.URL, "application/json", ""); res == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing bearer with a token set: %v", res)
	}
	if res := postShutdown(scratch.URL, "application/json", "wrong"); res == nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong bearer: %v", res)
	}
	if res := postShutdown(scratch.URL, "application/json", "secret"); res == nil || res.StatusCode != http.StatusAccepted {
		t.Fatalf("right bearer: %v", res)
	}
	// 5. an exposed bind refuses, without a token, what is NOT the operator at the machine: a
	// loopback peer with a foreign Host is the remote case this test can stage over real HTTP.
	SetExposedBind(true)
	t.Cleanup(func() { SetExposedBind(false) })
	s.SetV1Token("")
	if res := postShutdownAs(scratch.URL, "192.168.1.9:8787", "application/json", ""); res == nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("exposed bind, not the operator at the machine, without a token: %v", res)
	}
	// The operator at the machine — loopback peer, loopback Host, the desktop's own webview —
	// is the authority a loopback bind gives every caller: accepted, as before the bind.
	if res := postShutdown(scratch.URL, "application/json", ""); res == nil || res.StatusCode != http.StatusAccepted {
		t.Fatalf("the operator at the machine stops the daemon without a token, as on a loopback bind: %v", res)
	}
}
