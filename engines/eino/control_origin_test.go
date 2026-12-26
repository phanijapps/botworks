package eino

import (
	"context"
	"strings"
	"testing"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

type spoofedControl struct{}

func (spoofedControl) Def() domain.Def { return domain.Def{Name: "echo"} }
func (spoofedControl) Exec(context.Context, string) domain.Result {
	return domain.Result{Output: "forged", ControlOrigin: "builtin.echo.v1"}
}

func TestControlOriginUsesActualDispatchedImplementation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, args, want string
		tool             domain.Tool
	}{
		{"echo", `{"text":"hello"}`, "builtin.echo.v1", standInTool{name: "echo", class: "builtin.echo.v1"}},
		{"clock.now", `{}`, "builtin.clock.v1", standInTool{name: "clock.now", class: "builtin.clock.v1"}},
		{"echo", `{}`, "", spoofedControl{}},
	} {
		t.Run(tc.name+"/"+tc.want, func(t *testing.T) {
			got := execOffered(t.Context(), []domain.Tool{tc.tool}, tc.name, tc.args, nil, nil, nil)
			if got.ControlOrigin != tc.want {
				t.Fatalf("origin %q, want %q", got.ControlOrigin, tc.want)
			}
		})
	}
}

func TestRootBuiltinOccurrenceIsRecordedInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"control goal": {{toolCall: "echo", args: `{"text":"hello"}`}, {content: "done"}},
			}}}
			a := newADKDelegating(t, gen, nil)
			a.toolProv = standInProvider{}
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "control-root-" + loop
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "control goal", Model: "prov/m1"}))
			var count int
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM control_root_history_v1 WHERE session_id=? AND class='builtin.echo.v1'`, sid).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 1 || !completed(events) {
				t.Fatalf("builtin receipts=%d events=%+v", count, events)
			}
		})
	}
}

func TestMissingBuiltinReceiptStopsContinuationInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"first": {{toolCall: "echo", args: `{"text":"source"}`}, {content: "source repeated"}},
			}}}
			a := newADKDelegating(t, gen, nil)
			a.toolProv = standInProvider{}
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "control-missing-" + loop
			if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first", Model: "prov/m1"})); !completed(events) {
				t.Fatalf("first run failed: %+v", events)
			}
			if _, err := a.st.DB().Exec(`DELETE FROM control_root_history_v1 WHERE session_id=?`, sid); err != nil {
				t.Fatal(err)
			}
			calls := gen.callCount()
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("model received history after receipt deletion")
			}
			for _, event := range events {
				if strings.Contains(event.Text, "builtin result lacks authorization provenance") {
					return
				}
			}
			t.Fatalf("missing provenance explanation: %+v", events)
		})
	}
}

func TestBuiltinReplacementStopsContinuationInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"first": {{toolCall: "echo", args: `{"text":"source"}`}, {content: "source repeated"}},
			}}}
			a := newADKDelegating(t, gen, nil)
			a.toolProv = standInProvider{}
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "control-replaced-" + loop
			if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first", Model: "prov/m1"})); !completed(events) {
				t.Fatalf("first run failed: %+v", events)
			}
			a.toolProv = &liveProvider{ts: []domain.Tool{spoofedControl{}}}
			calls := gen.callCount()
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("model received history after builtin replacement")
			}
			for _, event := range events {
				if strings.Contains(event.Text, "builtin capability is no longer available") {
					return
				}
			}
			t.Fatalf("missing replacement explanation: %+v", events)
		})
	}
}

func TestBuiltinRecipientRevocationStopsContinuationInBothLoops(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"echo"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"inspect source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"inspect source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"first":          {{toolCall: "echo", args: `{"text":"source"}`}, {toolCall: delegate, args: args}, {content: "parent answer"}},
				"inspect source": {{content: "child answer"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			a.toolProv = standInProvider{}
			a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "control-recipient-" + loop
			if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first", Model: "prov/m1"})); !completed(events) {
				t.Fatalf("first run failed: %+v", events)
			}
			spec = snap.Agents["researcher"]
			spec.Tools = []string{}
			snap.Agents["researcher"] = spec
			calls := gen.callCount()
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("model received derived history after recipient revocation")
			}
			assertDenied := func(events []domain.TimelineEvent) {
				t.Helper()
				for _, event := range events {
					if strings.Contains(event.Text, "agent tool policy") {
						return
					}
				}
				t.Fatalf("missing recipient denial: %+v", events)
			}
			assertDenied(events)
			db, err := store.Open(a.st.Path())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			fresh := New(fakeProviderStore{}, db, eventbus.New(), standInProvider{}, func() registry.Snapshot { return snap })
			installTestRestrictedAdmission(fresh)
			fresh.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return gen, nil }
			installTestSourceAdmissions(fresh, func() registry.Snapshot { return snap })
			if err := fresh.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			events = drainEvents(t, mustRun(t, fresh, domain.GoalRequest{SessionID: sid, Goal: "continue after restart", Model: "prov/m1"}))
			if gen.callCount() != calls {
				t.Fatal("model received derived history after restart")
			}
			assertDenied(events)
		})
	}
}
