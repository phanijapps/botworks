package eino

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"zbot/shard/engine/wardtest"

	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func configureNativeWard(t *testing.T, a *Adapter, vault *wardtest.Provider, sid string) {
	t.Helper()
	if _, err := a.st.EnsureSession(sid, "research"); err != nil {
		t.Fatal(err)
	}
	a.SetWardProvider(vault)
	a.SetWardBinder(func(sessionID, ward string) {
		if err := a.st.SetSessionWard(sessionID, ward); err != nil {
			t.Errorf("bind ward: %v", err)
		}
	})
	if err := a.EnsureWard(t.Context(), sid, "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.DropWard(sid) })
	a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
}

func TestNativeSourceWardSwitchAfterPrepareCannotBind(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, &routingGenerator{}, agentSnap)
	vault := newWardVault(t)
	const sid = "ward-switch-after-prepare"
	configureNativeWard(t, a, vault, sid)
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := a.st.Append(store.Message{ID: "goal", SessionID: sid, ExecutionID: root, Role: "user", Content: "research"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := a.st.BeginGoalAttempt(sid, root, goal.ID, "test", "test", goal.Seq, "fingerprint", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "intent", SessionID: sid, ExecutionID: root, Role: "assistant", ToolCalls: `[{"id":"call","function":{"name":"karta_fetch_url","arguments":"{}"}}]`}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.st.Append(store.Message{ID: "fetch", SessionID: sid, ExecutionID: root, Agent: "root", Role: "tool", ToolName: "karta_fetch_url", ToolCallID: "call"}); err != nil {
		t.Fatal(err)
	}
	host := a.wardHost(sid)
	identity, err := host.SourceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	guard := func(prepare func() error) error {
		if err := host.WithSourceIdentity(identity, true, prepare); err != nil {
			return err
		}
		host.Leave() // after guarded prepare, before SQLite commit
		return nil
	}
	ref, err := a.st.SaveRootNativeFetchReference(t.Context(), "fetch", sid, root, "root", attempt, `{}`, "source", false, time.Now(), true, identity, guard)
	if err != nil {
		t.Fatal(err)
	}
	p := &historyPolicy{root: domain.Actor{SessionID: sid, ExecutionID: root, Agent: "root", Orchestrator: true}, attemptID: attempt, nativeRoots: map[string]store.NativeFetchHistoryReference{ref.MessageID: ref}, names: map[string]struct{}{"karta_fetch_url": {}}, wardHost: host}
	bound := false
	if err = a.admitHistoryHooks(context.Background(), p, nil, func() { bound = true }); err == nil || bound {
		t.Fatalf("source bound after ward switch: %v", err)
	}
}

func TestNativeSourceWardPolicyRecheckedOnContinuation(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, change := range []string{"ward", "policy", "restart"} {
			t.Run(loop+"-"+change, func(t *testing.T) {
				t.Parallel()
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ward source")) }))
				t.Cleanup(server.Close)
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"research goal": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "first done"}, {content: "same ward done"}},
				}}}
				a := newADKDelegating(t, gen, agentSnap)
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				vault := newWardVault(t)
				sid := "ward-native-" + loop + "-" + change
				configureNativeWard(t, a, vault, sid)
				budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}
				first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1", Budget: budget}))
				second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
				if !completed(first) || !completed(second) {
					t.Fatalf("same ward failed: first=%+v second=%+v", first, second)
				}
				before := gen.callCount()
				switch change {
				case "ward":
					if err := a.st.SetSessionWard(sid, ""); err != nil {
						t.Fatal(err)
					}
					a.DropWard(sid)
				case "policy":
					if err := os.WriteFile(filepath.Join(vault.Root(), "stock-analysis", "AGENTS.md"), []byte("changed policy"), 0o644); err != nil {
						t.Fatal(err)
					}
				case "restart":
					other := newADKDelegating(t, gen, agentSnap)
					other.st = a.st
					if err := other.SetLoop(loop); err != nil {
						t.Fatal(err)
					}
					configureNativeWard(t, other, vault, sid)
					a = other
				}
				third := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue again", Model: "prov/m1", Budget: budget}))
				if change == "ward" {
					// The sources belong to a ward the session is no longer in:
					// nothing is disclosed and the refusal names the ward.
					if gen.callCount() != before {
						t.Fatalf("source crossed ward change: calls=%d events=%+v", gen.callCount(), third)
					}
					found := false
					for _, event := range third {
						found = found || strings.Contains(event.Text, "native source") || strings.Contains(event.Text, "ward source")
					}
					if !found {
						t.Fatalf("missing ward-policy explanation: %+v", third)
					}
					return
				}
				// A policy edit or a daemon restart is not a ward change: the
				// follow-up proceeds, reauthorized under the current policy, and
				// never fetches the source again.
				if !completed(third) || gen.callCount() != before+1 {
					t.Fatalf("follow-up refused after %s: calls=%d events=%+v", change, gen.callCount(), third)
				}
			})
		}
	}
}

func TestNativeFetchDoesNotCommitAcrossWardSwitch(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			entered, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				close(entered)
				<-release
				_, _ = w.Write([]byte("source after ward switch"))
			}))
			t.Cleanup(func() { unblock(); server.Close() })
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"research goal": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "done"}},
			}}}
			a := newADKDelegating(t, gen, agentSnap)
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			vault := newWardVault(t)
			sid := "ward-switch-fetch-" + loop
			configureNativeWard(t, a, vault, sid)
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 5000, RetrievalAttemptsPerHost: 2}
			ch := mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1", Budget: budget})
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("fetch did not start")
			}
			if err := a.st.SetSessionWard(sid, ""); err != nil {
				t.Fatal(err)
			}
			a.DropWard(sid)
			unblock()
			events := drainEvents(t, ch)
			var count int
			if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM native_fetch_history_v1 WHERE session_id=?`, sid).Scan(&count); err != nil || count != 0 {
				t.Fatalf("source committed after ward switch: count=%d err=%v events=%+v", count, err, events)
			}
			gen.mu.Lock()
			defer gen.mu.Unlock()
			for _, call := range gen.calls {
				for _, msg := range call {
					if strings.Contains(msg.Content, "source after ward switch") {
						t.Fatal("source reached a model after the ward changed")
					}
				}
			}
		})
	}
}

func TestDelegatedNativeSourceCannotCrossWard(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("child ward source")) }))
			t.Cleanup(server.Close)
			snap := agentSnap()
			spec := snap.Agents["researcher"]
			spec.Tools, spec.RequireToolUse = []string{"karta_fetch_url"}, false
			snap.Agents["researcher"] = spec
			delegate, args := "delegate_researcher", `{"task":"child source"}`
			if loop == LoopLegacy {
				delegate, args = "delegate_agent", `{"agent":"researcher","task":"child source"}`
			}
			gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
				"research goal": {{toolCall: delegate, args: args}, {content: "first done"}, {content: "same ward done"}},
				"child source":  {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "child done"}},
			}}}
			a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			vault := newWardVault(t)
			sid := "ward-child-native-" + loop
			configureNativeWard(t, a, vault, sid)
			budget := domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}
			first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1", Budget: budget}))
			second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", Budget: budget}))
			if !completed(first) || !completed(second) {
				t.Fatalf("same ward failed: first=%+v second=%+v", first, second)
			}
			before := gen.callCount()
			if err := a.st.SetSessionWard(sid, ""); err != nil {
				t.Fatal(err)
			}
			a.DropWard(sid)
			third := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue unhosted", Model: "prov/m1", Budget: budget}))
			if gen.callCount() != before {
				t.Fatalf("child source crossed ward boundary: calls=%d events=%+v", gen.callCount(), third)
			}
		})
	}
}
