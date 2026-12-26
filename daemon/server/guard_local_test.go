package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The operator routes refuse, without a token, what did NOT come from the
// operator at the machine — not everything on an exposed bind. The desktop's
// own webview is a loopback peer presenting a loopback Host: it keeps its
// mutations. A remote peer is refused (token_required); so is a loopback peer
// with a foreign Host (DNS rebinding); and once a token IS set, the bearer is
// required of the local operator too.
func TestRemoteMutationGuard(t *testing.T) {
	admin := &fakeAdmin{result: DistillationRetryResult{}}
	s := &Server{distillation: admin}
	SetExposedBind(true)
	t.Cleanup(func() { SetExposedBind(false) })
	post := func(remote, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/memory/distillation/retry", strings.NewReader(`{"dismiss_gone": true}`))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		s.RetryDistillation(w, r)
		return w
	}
	if w := post("127.0.0.1:51000", "127.0.0.1:8787"); w.Code != http.StatusOK {
		t.Fatalf("the operator at the machine (loopback peer, loopback Host) mutates without a token on an exposed bind: %d %s", w.Code, w.Body.String())
	}
	if !admin.gotDismiss {
		t.Fatal("the request reached the seam")
	}
	for _, c := range [][2]string{{"192.168.1.20:51000", "192.168.1.9:8787"}, {"203.0.113.7:51000", "127.0.0.1:8787"}, {"127.0.0.1:51000", "evil.example:8787"}, {"127.0.0.1:51000", ""}} {
		if w := post(c[0], c[1]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "token_required") {
			t.Fatalf("peer %s host %q → 403 token_required, got %d %s", c[0], c[1], w.Code, w.Body.String())
		}
	}
	// With a token set, the bearer is required of the local operator too.
	s.apiToken = "secret"
	if w := post("127.0.0.1:51000", "127.0.0.1:8787"); w.Code != http.StatusUnauthorized {
		t.Fatalf("a token-bound daemon refuses an unauthenticated local mutation: %d", w.Code)
	}
	// A loopback bind trusts every caller, as before.
	SetExposedBind(false)
	s.apiToken = ""
	if w := post("203.0.113.7:51000", "203.0.113.7:8787"); w.Code != http.StatusOK {
		t.Fatalf("a loopback bind's guard is unchanged: %d %s", w.Code, w.Body.String())
	}
}
