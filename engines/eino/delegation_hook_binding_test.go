package eino

import (
	"context"
	"regexp"
	"testing"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

func TestDelegationHookUsesAdmittedRegistrySnapshot(t *testing.T) {
	t.Parallel()
	snapshot := registry.Snapshot{Hooks: map[string]registry.HookSpec{"review": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^delegate_worker$`), Command: "exit 2"}}}
	a := &Adapter{hooks: &hooks.Runner{Snapshot: func() registry.Snapshot { return snapshot }}}
	a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot) })
	meta := &domain.DelegationResult{BodyBytes: len("answer"), Summary: "original"}
	res, runner := a.recheckDelegationBeforeHook(t.Context(), make(chan domain.TimelineEvent, 2), runInput{historyPolicy: &historyPolicy{}}, "delegate_worker", domain.Result{Output: "answer", Delegation: meta})
	if res.Err != nil || runner == nil {
		t.Fatalf("admission failed: %v", res.Err)
	}
	meta.Summary = "changed after admission"
	snapshot = registry.Snapshot{Hooks: map[string]registry.HookSpec{"review": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(`^delegate_worker$`), Command: "exit 0"}}}
	decision, err := runner.Run(context.Background(), domain.HookEvent{Event: domain.HookPostToolUse, ToolName: "delegate_worker"}) // ctx-ok: bounded test hook
	if err != nil || decision.Action != domain.HookBlock || res.Delegation.Summary != "original" {
		t.Fatalf("hook or payload was not bound: decision=%+v summary=%q err=%v", decision, res.Delegation.Summary, err)
	}
}

func TestUnprovenGenericChildIsWithheldFromMatchingHook(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		matcher    string
		wantDenied bool
	}{
		{name: "matching hook", matcher: `^delegate_worker$`, wantDenied: true},
		{name: "unrelated hook", matcher: `^other$`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &historyPolicy{}
			p.markUnprovenChildren([]historyActor{{executionID: "parent"}, {executionID: "child"}})
			snapshot := registry.Snapshot{Hooks: map[string]registry.HookSpec{"review": {Event: domain.HookPostToolUse, Matcher: regexp.MustCompile(tc.matcher), Command: "exit 0"}}}
			a := &Adapter{hooks: &hooks.Runner{Snapshot: func() registry.Snapshot { return snapshot }}}
			a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot) })
			result := domain.Result{Output: "sensitive generic source", Delegation: &domain.DelegationResult{BodyBytes: len("sensitive generic source")}}
			got, _ := a.recheckDelegationBeforeHook(t.Context(), make(chan domain.TimelineEvent, 2), runInput{historyPolicy: p}, "delegate_worker", result)
			if tc.wantDenied {
				if got.Err == nil || got.Output != "" || got.Delegation != nil {
					t.Fatalf("unproven result was exposed: %+v", got)
				}
			} else if got.Err != nil || got.Output != result.Output {
				t.Fatalf("unrelated hook blocked result: %+v", got)
			}
		})
	}
}

func TestUnprovenGenericChildMarksItsAncestors(t *testing.T) {
	t.Parallel()
	p := &historyPolicy{}
	p.markUnprovenChildren([]historyActor{{executionID: "parent"}, {executionID: "child"}})
	for _, id := range []string{"parent", "child"} {
		if _, ok := p.unprovenChildren[id]; !ok {
			t.Fatalf("missing unproven dependency for %s", id)
		}
	}
	if !p.hasUnprovenChildrenLocked() {
		t.Fatal("sibling handoffs must share the conservative guard")
	}
}
