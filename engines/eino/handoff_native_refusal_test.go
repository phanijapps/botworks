package eino

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestNativeFetchRefusalKeepsCompleteHandoff(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, phase := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			for _, owner := range []string{"root", "child"} {
				t.Run(loop+"/"+string(phase)+"/"+owner, func(t *testing.T) {
					var requests atomic.Int32
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						requests.Add(1)
						_, _ = w.Write([]byte("DENIED-NATIVE-SOURCE"))
					}))
					t.Cleanup(server.Close)
					name, args := "delegate_researcher", `{"task":"child-task"}`
					if loop == LoopLegacy {
						name, args = dispatchDelegateTool, `{"agent":"researcher","task":"child-task"}`
					}
					snap := agentSnap()
					researcher := snap.Agents["researcher"]
					researcher.Tools = []string{"karta_fetch_url"}
					snap.Agents["researcher"] = researcher
					snap.Hooks = map[string]registry.HookSpec{"deny-fetch": {Event: phase, Matcher: regexp.MustCompile(`^karta_fetch_url$`), Command: "exit 2", Path: t.TempDir() + "/hook.yaml"}}
					fetch := fakeGenStep{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}
					rootSteps := []fakeGenStep{{toolCall: name, args: args}, {content: "done"}}
					childSteps := []fakeGenStep{{content: strings.Repeat("evidence ", 1000) + "NATIVE-REFUSAL-TAIL"}}
					if owner == "root" {
						rootSteps = append([]fakeGenStep{fetch}, rootSteps...)
					} else {
						childSteps = append([]fakeGenStep{fetch}, childSteps...)
					}
					gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"root-task": rootSteps, "child-task": childSteps}}}
					a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
					a.SetHookRunner(&hooks.Runner{Snapshot: func() registry.Snapshot { return snap }})
					a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
					a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snap) })
					if err := a.SetLoop(loop); err != nil {
						t.Fatal(err)
					}
					events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "native-refusal-" + loop + owner, Goal: "root-task", Model: "prov/m1", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 1000, RetrievalAttemptsPerHost: 2}}))
					wantRequests := int32(1)
					if phase == domain.HookPreToolUse {
						wantRequests = 0
					}
					if requests.Load() != wantRequests {
						t.Fatalf("fetch requests=%d, want %d", requests.Load(), wantRequests)
					}
					gen.mu.Lock()
					defer gen.mu.Unlock()
					for _, call := range gen.calls {
						for _, msg := range call {
							if msg.Role == "tool" && msg.ToolName == name && strings.Contains(msg.Content, "NATIVE-REFUSAL-TAIL") {
								if strings.Contains(msg.Content, "DENIED-NATIVE-SOURCE") {
									t.Fatal("denied source reached parent")
								}
								return
							}
						}
					}
					var texts []string
					for _, event := range events {
						if event.Text != "" {
							texts = append(texts, event.Text)
						}
					}
					t.Fatalf("complete handoff unavailable: %v", texts)
				})
			}
		}
	}
}

func TestNativeFetchPreHookRefusalPersistenceFailureIsExplicit(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, failure := range []string{"receipt", "tool row"} {
			t.Run(loop+"/"+failure, func(t *testing.T) {
				var requests atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { requests.Add(1); _, _ = w.Write([]byte("unexpected")) }))
				t.Cleanup(server.Close)
				snap := agentSnap()
				snap.Hooks = map[string]registry.HookSpec{"deny-fetch": {Event: domain.HookPreToolUse, Matcher: regexp.MustCompile(`^karta_fetch_url$`), Command: "exit 2", Path: t.TempDir() + "/hook.yaml"}}
				gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
					"root-task": {{toolCall: "karta_fetch_url", args: `{"url":"` + server.URL + `"}`}, {content: "done"}},
				}}}
				a := newADKDelegating(t, gen, func() registry.Snapshot { return snap })
				a.SetHookRunner(&hooks.Runner{Snapshot: func() registry.Snapshot { return snap }})
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				trigger := `CREATE TRIGGER reject_native_refusal BEFORE INSERT ON native_fetch_refusals_v1 BEGIN SELECT RAISE(ABORT,'test'); END`
				if failure == "tool row" {
					trigger = `CREATE TRIGGER reject_native_row BEFORE INSERT ON messages WHEN NEW.role='tool' AND NEW.tool_name='karta_fetch_url' BEGIN SELECT RAISE(ABORT,'test'); END`
				}
				if _, err := a.st.DB().Exec(trigger); err != nil {
					t.Fatal(err)
				}
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "native-refusal-save-" + loop, Goal: "root-task", Model: "prov/m1"}))
				if requests.Load() != 0 {
					t.Fatal("pre-hook denial executed the fetch")
				}
				gen.mu.Lock()
				defer gen.mu.Unlock()
				modelSawError := false
				for _, call := range gen.calls {
					for _, msg := range call {
						if msg.Role == "tool" && msg.ToolName == "karta_fetch_url" && msg.Content == "error: could not persist the fetch refusal" {
							modelSawError = true
						}
						if msg.Role == "tool" && msg.ToolName == "karta_fetch_url" && msg.Content == "error: fetch not approved" {
							t.Fatal("unrecorded ordinary refusal reached the model")
						}
					}
				}
				diagnostic := false
				for _, event := range events {
					if strings.Contains(event.Text, "could not persist the fetch refusal") {
						diagnostic = true
					}
				}
				if !diagnostic || (!modelSawError && len(gen.calls) > 1) {
					t.Fatalf("diagnostic=%t model error=%t calls=%d", diagnostic, modelSawError, len(gen.calls))
				}
			})
		}
	}
}
