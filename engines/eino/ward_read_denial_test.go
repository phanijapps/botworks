package eino

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

type stagedDeniedRead struct{ calls *atomic.Int32 }

func (stagedDeniedRead) Def() domain.Def {
	return domain.Def{Name: "read", ParamsJSON: `{"type":"object"}`}
}
func (s stagedDeniedRead) Exec(context.Context, string) domain.Result {
	return domain.Result{AfterApproval: func() (string, error) { s.calls.Add(1); return "private", nil }}
}

func TestPostHookDeniedStagedReadNeverRunsAction(t *testing.T) {
	t.Parallel()
	const sid = "denied-staged-read"
	gen := &scriptedGen{routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{
		"research goal": {{toolCall: "read", args: `{}`}, {content: "first answer"}, {content: "continued"}},
	}}}
	dir := t.TempDir()
	snapshot := func() registry.Snapshot {
		return registry.Snapshot{Hooks: map[string]registry.HookSpec{"deny-read": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^read$`), Command: "exit 2", Path: filepath.Join(dir, "hook.yaml")}}}
	}
	a := newADKDelegating(t, gen, snapshot)
	var calls atomic.Int32
	a.toolProv = &liveProvider{ts: []domain.Tool{stagedDeniedRead{calls: &calls}}}
	a.SetHookRunner(&hooks.Runner{Snapshot: snapshot})
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1"}))
	if calls.Load() != 0 {
		t.Fatal("blocked staged action ran")
	}
	before := gen.callCount()
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", ResearchContinuation: true}))
	if gen.callCount() <= before || calls.Load() != 0 {
		t.Fatal("fixed staged denial did not permit continuation")
	}
}

func TestHookDeniedWardReadDoesNotBlockContinuation(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, event := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			for _, child := range []bool{false, true} {
				t.Run(loop+"/"+string(event)+map[bool]string{false: "/root", true: "/child"}[child], func(t *testing.T) {
					t.Parallel()
					sid := "denied-read-" + loop + "-" + string(event) + map[bool]string{false: "-root", true: "-child"}[child]
					scripts := map[string][]fakeGenStep{"research goal": {{toolCall: "read", args: `{"path":"stock-analysis.md"}`}, {content: "first answer"}, {content: "continued"}}}
					if child {
						tool, args := "delegate_researcher", `{"task":"child read"}`
						if loop == LoopLegacy {
							tool, args = dispatchDelegateTool, `{"agent":"researcher","task":"child read"}`
						}
						scripts["research goal"] = []fakeGenStep{{toolCall: tool, args: args}, {content: "first answer"}, {content: "continued"}}
						scripts["child read"] = []fakeGenStep{{toolCall: "read", args: `{"path":"stock-analysis.md"}`}, {content: "child answer"}}
					}
					gen := &scriptedGen{routingGenerator: routingGenerator{scripts: scripts}}
					dir := t.TempDir()
					snapshot := func() registry.Snapshot {
						return registry.Snapshot{
							Agents: map[string]registry.AgentSpec{"researcher": {Name: "researcher", Description: "Research", SystemPrompt: "Research", Tools: []string{"read"}}},
							Hooks:  map[string]registry.HookSpec{"deny-read": {Event: event, Matcher: regexp.MustCompile(`^read$`), Command: "exit 2", Path: filepath.Join(dir, "hook.yaml")}},
						}
					}
					a := newADKDelegating(t, gen, snapshot)
					if err := a.SetLoop(loop); err != nil {
						t.Fatal(err)
					}
					a.SetHookRunner(&hooks.Runner{Snapshot: snapshot})
					configureNativeWard(t, a, newWardVault(t), sid)
					drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "research goal", Model: "prov/m1"}))
					root := "exec-root-" + sid
					state, err := a.st.ExactRootSnapshotWithNative(t.Context(), sid, root, 100, 1024*1024)
					if err != nil || len(state.WardReads) != 1 || !state.WardReads[0].Reference.Failed {
						t.Fatalf("denial receipt: %+v %v", state.WardReads, err)
					}
					found := false
					for _, call := range gen.calls {
						for _, msg := range call {
							if strings.Contains(msg.Content, "the canonical page") {
								t.Fatal("blocked file content reached a model")
							}
							found = found || strings.Contains(msg.Content, store.WardReadDenied)
						}
					}
					if !found {
						t.Fatal("fixed denial did not reach model")
					}
					before := gen.callCount()
					drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "continue", Model: "prov/m1", ResearchContinuation: true}))
					if gen.callCount() <= before {
						t.Fatal("fixed denial blocked continuation")
					}
				})
			}
		}
	}
}
