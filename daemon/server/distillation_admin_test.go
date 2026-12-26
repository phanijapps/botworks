package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zbot/daemon/server/apigen"
	"zbot/zh/domain"
)

// A4 — the health and re-queue routes over a fake admin.

type fakeAdmin struct {
	health     DistillationHealth
	result     DistillationRetryResult
	err        error
	gotS       []string
	gotAll     bool
	gotDismiss bool
}

func (f *fakeAdmin) DistillationStatus(ctx context.Context) (DistillationHealth, error) {
	return f.health, f.err
}
func (f *fakeAdmin) RetryDistillation(ctx context.Context, sessions []string, all, dismissGone bool) (DistillationRetryResult, error) {
	f.gotS, f.gotAll, f.gotDismiss = sessions, all, dismissGone
	return f.result, f.err
}

func TestDistillationStatusRoute(t *testing.T) {
	at := time.Date(2026, 12, 19, 20, 7, 38, 0, time.UTC)
	admin := &fakeAdmin{health: DistillationHealth{OK: 3, Dead: 1, Retry: 1, DeadSessions: []DeadDistillation{
		{SessionID: "s-dead", Attempts: 3, At: at, Reason: "parse: $: not json", ErrorCode: "conflict", SessionGone: true},
	}, LastPass: &DistillationPassSummary{At: at, Distilled: 1}}}
	s := &Server{distillation: admin}
	w := httptest.NewRecorder()
	s.GetDistillationStatus(w, httptest.NewRequest(http.MethodGet, "/api/memory/distillation/status", nil))
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("200 + no-store, got %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	var body apigen.DistillationStatus
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Ok != 3 || body.Dead != 1 || body.Retry != 1 || len(body.DeadSessions) != 1 {
		t.Fatalf("the tally and the dead letters: %+v", body)
	}
	d := body.DeadSessions[0]
	if d.SessionId != "s-dead" || d.Reason == nil || *d.Reason != "parse: $: not json" || d.ErrorCode == nil || !d.SessionGone {
		t.Fatalf("the dead letter carries why, its code and session_gone: %+v", d)
	}
	if body.LastPass == nil || body.LastPass.Distilled != 1 || !body.LastPass.At.Equal(at) {
		t.Fatalf("the last pass: %+v", body.LastPass)
	}
	// A marker written before reasons has no reason field on the wire.
	admin.health = DistillationHealth{DeadSessions: []DeadDistillation{{SessionID: "old", Attempts: 3, At: at}}}
	w = httptest.NewRecorder()
	s.GetDistillationStatus(w, httptest.NewRequest(http.MethodGet, "/api/memory/distillation/status", nil))
	if strings.Contains(w.Body.String(), "reason") || strings.Contains(w.Body.String(), "last_pass") {
		t.Fatalf("empty reason and absent last_pass are omitted: %s", w.Body.String())
	}
	// An alaya failure maps through writeAlayaError; no admin is a 503.
	admin.err = domain.NewAlayaError(domain.ErrUnavailable, "closed")
	w = httptest.NewRecorder()
	s.GetDistillationStatus(w, httptest.NewRequest(http.MethodGet, "/api/memory/distillation/status", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable → 503, got %d", w.Code)
	}
	s.distillation = nil
	w = httptest.NewRecorder()
	s.GetDistillationStatus(w, httptest.NewRequest(http.MethodGet, "/api/memory/distillation/status", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no admin → 503, got %d", w.Code)
	}
}

func TestRetryDistillationRoute(t *testing.T) {
	admin := &fakeAdmin{result: DistillationRetryResult{Requeued: 2, Kicked: true, Refused: []RetryRefusal{{SessionID: "ok", Code: "already_distilled"}}}}
	s := &Server{distillation: admin}
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.RetryDistillation(w, httptest.NewRequest(http.MethodPost, "/api/memory/distillation/retry", strings.NewReader(body)))
		return w
	}
	if w := post(`{"sessions": ["a", "b"]}`); w.Code != http.StatusOK {
		t.Fatalf("200, got %d: %s", w.Code, w.Body.String())
	} else {
		var got apigen.DistillationRetryResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Requeued != 2 || !got.Kicked || len(got.Refused) != 1 || got.Refused[0].Code != "already_distilled" {
			t.Fatalf("the result: %+v", got)
		}
	}
	if len(admin.gotS) != 2 || admin.gotS[1] != "b" || admin.gotAll {
		t.Fatalf("the named sessions reach the admin: %v %v", admin.gotS, admin.gotAll)
	}
	if w := post(`{"all": true}`); w.Code != http.StatusOK || !admin.gotAll || len(admin.gotS) != 0 {
		t.Fatalf("all reaches the admin: %d %v %v", w.Code, admin.gotAll, admin.gotS)
	}
	for _, bad := range []string{`{}`, `{"sessions": [], "all": false}`, `{"sessions": ["a"], "all": true}`, `{"dismiss_gone": true, "all": true}`, `{"dismiss_gone": true, "sessions": ["a"]}`, `not json`, `{"sessions": ["a"], "bogus": 1}`} {
		if w := post(bad); w.Code != http.StatusBadRequest {
			t.Fatalf("%s → 400, got %d", bad, w.Code)
		}
	}
	// dismiss_gone reaches the seam as itself and reports `dismissed`.
	admin.result = DistillationRetryResult{Dismissed: 3}
	if w := post(`{"dismiss_gone": true}`); w.Code != http.StatusOK {
		t.Fatalf("dismiss_gone: 200, got %d: %s", w.Code, w.Body.String())
	} else {
		var got apigen.DistillationRetryResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Dismissed != 3 || !admin.gotDismiss || admin.gotAll || len(admin.gotS) != 0 {
			t.Fatalf("dismiss_gone: %+v %v (seam: dismiss=%v all=%v sessions=%v)", got, err, admin.gotDismiss, admin.gotAll, admin.gotS)
		}
	}
	// Guarded like every mutation: the bearer when one is set.
	s.apiToken = "secret"
	if w := post(`{"all": true}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("a token-bound daemon refuses an unauthenticated retry: %d", w.Code)
	}
	s.apiToken = ""
	s.distillation = nil
	if w := post(`{"all": true}`); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no admin → 503, got %d", w.Code)
	}
	// The admin's own failure is an alaya error mapped, never a silent 200.
	s.distillation = &fakeAdmin{err: errors.New("boom")}
	if w := post(`{"all": true}`); w.Code == http.StatusOK {
		t.Fatalf("a failing admin is not a 200: %d", w.Code)
	}
}
