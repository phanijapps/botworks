package eino

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

type denyBuiltinBeforeCall struct{}

func (denyBuiltinBeforeCall) Run(_ context.Context, event domain.HookEvent) (domain.HookDecision, error) {
	if event.Event == domain.HookPreToolUse && event.ToolName == "echo" {
		return domain.HookDecision{Action: domain.HookBlock, Reason: "denied by test"}, nil
	}
	return domain.HookDecision{Action: domain.HookAllow}, nil
}

func TestDeniedBuiltinCanContinueWithoutReplayingIt(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, stage := range []string{"before", "after"} {
			t.Run(loop+"/"+stage, func(t *testing.T) {
				t.Parallel()
				gen := &stepGen{next: func(call int, _ []*schema.Message) *schema.Message {
					if call == 0 {
						return toolCallMsg("echo", `{"text":"BLOCKME"}`)
					}
					return &schema.Message{Content: "done"}
				}}
				a := newBudgetAdapter(t, func(string) chatGenerator { return gen }, nil)
				a.toolProv = standInProvider{}
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				if stage == "before" {
					a.hooks = denyBuiltinBeforeCall{}
				} else {
					a.hooks = blockingHook{needle: "BLOCKME"}
				}
				sid := "control-refusal-" + loop + stage
				first := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first", Model: "prov/m1"}))
				if !completed(first) {
					t.Fatalf("first run failed: %+v", first)
				}
				a.hooks = nil
				second := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
				if !completed(second) {
					t.Fatalf("continuation failed after a fixed refusal: %+v", second)
				}
				gen.mu.Lock()
				calls := len(gen.calls)
				gen.mu.Unlock()
				if calls != 3 {
					t.Fatalf("model calls %d, want 3 with no repeated tool", calls)
				}
				var count int
				if err := a.st.DB().QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id=? AND role='tool' AND tool_name='echo'`, sid).Scan(&count); err != nil || count != 1 {
					t.Fatalf("refused tool was replayed: %d %v", count, err)
				}
				db, err := store.Open(a.st.Path())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Close() })
				fresh := New(fakeProviderStore{}, db, eventbus.New(), standInProvider{}, nil)
				installTestRestrictedAdmission(fresh)
				fresh.newModel = func(context.Context, providers.Provider, string, string) (chatGenerator, error) { return gen, nil }
				if err := fresh.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				third := drainEvents(t, mustRun(t, fresh, domain.GoalRequest{SessionID: sid, Goal: "continue after restart", Model: "prov/m1"}))
				if !completed(third) {
					t.Fatalf("continuation failed after reopen: %+v", third)
				}
				if err := db.DB().QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id=? AND role='tool' AND tool_name='echo'`, sid).Scan(&count); err != nil || count != 1 {
					t.Fatalf("refused tool replayed after reopen: %d %v", count, err)
				}
			})
		}
	}
}

func TestAlteredBuiltinRefusalStopsContinuation(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"receipt", "projection", "intent"} {
		for _, loop := range []string{LoopADK, LoopLegacy} {
			t.Run(loop+"/"+mutation, func(t *testing.T) {
				t.Parallel()
				gen := &stepGen{next: func(call int, _ []*schema.Message) *schema.Message {
					if call == 0 {
						return toolCallMsg("echo", `{"text":"BLOCKME"}`)
					}
					return &schema.Message{Content: "done"}
				}}
				a := newBudgetAdapter(t, func(string) chatGenerator { return gen }, nil)
				a.toolProv = standInProvider{}
				a.hooks = blockingHook{needle: "BLOCKME"}
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				sid := "control-refusal-altered-" + loop + mutation
				if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first", Model: "prov/m1"})); !completed(events) {
					t.Fatalf("first run failed: %+v", events)
				}
				query := `DELETE FROM control_root_refusals_v1 WHERE session_id=?`
				switch mutation {
				case "projection":
					query = `UPDATE delegation_result_views SET view='changed' WHERE message_id IN (SELECT message_id FROM control_root_refusals_v1 WHERE session_id=?)`
				case "intent":
					query = `UPDATE messages SET tool_calls=replace(tool_calls,'BLOCKME','CHANGED') WHERE session_id=? AND role='assistant' AND tool_calls IS NOT NULL`
				}
				if _, err := a.st.DB().Exec(query, sid); err != nil {
					t.Fatal(err)
				}
				a.hooks = nil
				gen.mu.Lock()
				before := len(gen.calls)
				gen.mu.Unlock()
				events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
				gen.mu.Lock()
				after := len(gen.calls)
				gen.mu.Unlock()
				if after != before {
					t.Fatal("model received history after refusal proof changed")
				}
				for _, event := range events {
					if strings.Contains(event.Text, "control refusal") || strings.Contains(event.Text, "builtin result lacks authorization provenance") {
						return
					}
				}
				t.Fatalf("missing refusal provenance explanation: %+v", events)
			})
		}
	}
}

func TestDeniedBuiltinContinuesWithSameHookInstalled(t *testing.T) {
	t.Parallel()
	for _, loop := range []string{LoopADK, LoopLegacy} {
		t.Run(loop, func(t *testing.T) {
			t.Parallel()
			gen := &stepGen{next: func(call int, _ []*schema.Message) *schema.Message {
				if call == 0 {
					return toolCallMsg("echo", `{"text":"denied"}`)
				}
				return &schema.Message{Content: "done"}
			}}
			manifests := map[string]registry.HookSpec{"deny": {Event: domain.HookPreToolUse, Matcher: regexp.MustCompile(`^echo$`), Command: "exit 2"}}
			a := hookedAdapter(t, gen, func() registry.Snapshot { return registry.Snapshot{Hooks: manifests} }, manifests)
			a.toolProv = standInProvider{}
			if err := a.SetLoop(loop); err != nil {
				t.Fatal(err)
			}
			sid := "control-refusal-still-hooked-" + loop
			if events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "first", Model: "prov/m1"})); !completed(events) {
				t.Fatalf("first run failed: %+v", events)
			}
			events := drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1"}))
			if !completed(events) {
				t.Fatalf("fixed refusal blocked with unchanged hook: %+v", events)
			}
		})
	}
}
