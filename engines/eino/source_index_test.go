package eino

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/zh/domain"
)

func TestSessionSourceReuseRechecksHooksAndDropsDeniedResults(t *testing.T) {
	for _, denyFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "deny reuse", true: "deny initial"}[denyFirst], func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); _, _ = w.Write([]byte("BLOCKME")) }))
			defer server.Close()
			g := &routingGenerator{scripts: map[string][]fakeGenStep{
				"first source": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "first done"},
					{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "second done"}},
			}}
			a := newADKDelegating(t, g, nil)
			if denyFirst {
				a.SetHookRunner(blockingHook{})
			}
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 4}
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "source-session", Goal: "first source", Model: "prov/m1", Budget: budget}))
			if denyFirst {
				a.SetHookRunner(nil)
			} else {
				a.SetHookRunner(blockingHook{})
			}
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "source-session", Goal: "second source", Model: "prov/m1", Budget: budget}))
			want := int32(1)
			blockedEvents := second
			if denyFirst {
				want = 2
				blockedEvents = first
			}
			if calls.Load() != want {
				t.Fatalf("requests=%d, want %d", calls.Load(), want)
			}
			for _, event := range blockedEvents {
				if event.Hook != nil {
					wire, _ := json.Marshal(event.Hook)
					if strings.Contains(string(wire), "BLOCKME") {
						t.Fatal("denied source leaked into hook event")
					}
				}
			}
			a.DropSourceIndex("source-session")
			fresh := a.newSessionRetrieval(t.Context(), "source-session", budget)
			if got := fresh.Exec(t.Context(), `{"url":"`+server.URL+`"}`); got.Err != nil || calls.Load() != want+1 {
				t.Fatalf("deleted cache reused: %+v, calls=%d", got, calls.Load())
			}
		})
	}
}
