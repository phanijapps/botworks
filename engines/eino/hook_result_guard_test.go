package eino

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

func TestLongResultIsNotApprovedOnPartialHookReview(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			const secret = "BLOCKME"
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"inspect": {{toolCall: "search", args: `{}`}, {content: "done"}},
			}}}
			a := newADKDelegating(t, gen, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.hooks = blockingHook{needle: secret}
			a.toolProv = &liveProvider{ts: []domain.Tool{fnTool{name: "search", fn: func(string) string {
				return strings.Repeat("safe ", 1200) + secret
			}}}}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "hook-partial-" + loop, Goal: "inspect", Model: "prov/m1"}))
			if gen.callCount() != 2 {
				t.Fatalf("unexpected model calls %d: %+v", gen.callCount(), events)
			}
			for _, msg := range gen.calls[1] {
				if strings.Contains(msg.Content, secret) {
					t.Fatal("partially reviewed result reached the model")
				}
			}
			found := false
			for _, event := range events {
				found = found || strings.Contains(event.Text, "hook review limit")
				if strings.Contains(event.Text, secret) {
					t.Fatal("partially reviewed result reached the event stream")
				}
			}
			if !found {
				t.Fatal("missing visible review-limit decision")
			}
		})
	}
}

type noMatchHook struct{}

func (noMatchHook) Run(context.Context, domain.HookEvent) (domain.HookDecision, error) {
	return domain.HookDecision{Action: domain.HookAllow, Context: map[string]any{"hooks": []string{}}}, nil
}

func TestLongResultContinuesWhenNoHookMatched(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	a.hooks = &hooks.Runner{Snapshot: func() registry.Snapshot { return registry.Snapshot{} }}
	d := a.runResultHook(t.Context(), make(chan domain.TimelineEvent, 2), runInput{}, domain.HookEvent{Event: domain.HookPostToolUse}, 5000)
	if d.Action != domain.HookAllow {
		t.Fatalf("unmatched hook blocked a result: %+v", d)
	}
}

func TestCustomHookCannotClaimNoMatchProof(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	a.hooks = noMatchHook{}
	d := a.runResultHook(t.Context(), make(chan domain.TimelineEvent, 3), runInput{}, domain.HookEvent{Event: domain.HookPostToolUse}, 5000)
	if d.Action != domain.HookBlock {
		t.Fatalf("unverified no-match claim accepted: %+v", d)
	}
}

func TestPartialReviewDoesNotCommitStagedAction(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	a.hooks = noMatchHook{}
	const sid = "hook-partial-staged"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	committed := false
	view := a.executeTool(t.Context(), make(chan domain.TimelineEvent, 16), runInput{sessionID: sid, execID: root}, progress.New(), "stage", `{}`, "stage-call", func() domain.Result {
		return domain.Result{Output: strings.Repeat("candidate ", 600), AfterApproval: func() (string, error) {
			committed = true
			return "committed", nil
		}}
	})
	if committed || !strings.Contains(view, "not approved") {
		t.Fatalf("partially reviewed staged action committed=%t view=%q", committed, view)
	}
}

func TestMatchingRegistryHookCannotApproveOnlyPrefix(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, nil)
	a.hooks = &hooks.Runner{Snapshot: func() registry.Snapshot {
		return registry.Snapshot{Hooks: map[string]registry.HookSpec{
			"post": {Event: domain.HookPostToolUse, Command: "exit 0"},
		}}
	}}
	const sid = "hook-partial-registry"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan domain.TimelineEvent, 4)
	d := a.runResultHook(t.Context(), events, runInput{sessionID: sid, execID: root}, domain.HookEvent{Event: domain.HookPostToolUse, SessionID: sid, ToolName: "search", Payload: map[string]any{"output": strings.Repeat("x", 4096)}}, 5000)
	if d.Action != domain.HookBlock {
		t.Fatalf("matched hook approved unseen suffix: %+v", d)
	}
}

func TestNativeFetchPartialReviewRecordsOnlyRefusal(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(strings.Repeat("public ", 1000) + "BLOCKME"))
			}))
			t.Cleanup(server.Close)
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"fetch": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "done"}},
			}}}
			a := newADKDelegating(t, gen, nil)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			a.hooks = blockingHook{needle: "BLOCKME"}
			sid := "hook-native-" + loop
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "fetch", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
			if gen.callCount() != 2 {
				t.Fatalf("unexpected model calls %d: %+v", gen.callCount(), events)
			}
			for _, msg := range gen.calls[1] {
				if strings.Contains(msg.Content, "BLOCKME") {
					t.Fatal("partially reviewed source reached the model")
				}
			}
			var refusals, sources int
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM native_fetch_refusals_v1 WHERE session_id=?`, sid).Scan(&refusals); err != nil {
				t.Fatal(err)
			}
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM native_fetch_history_v1 WHERE session_id=?`, sid).Scan(&sources); err != nil {
				t.Fatal(err)
			}
			if refusals != 1 || sources != 0 {
				t.Fatalf("refusals=%d approved sources=%d", refusals, sources)
			}
		})
	}
}
