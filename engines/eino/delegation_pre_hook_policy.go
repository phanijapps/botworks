package eino

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

// trackGenericChildResult retains a negative policy dependency, including
// source-bearing errors. It does not prove complete source provenance.
func trackGenericChildResult(in runInput, name, id, content, view string, provenanceRecorded bool) {
	if in.isChild && id != "" && view == content && !strings.HasPrefix(name, "mcp_") && !provenanceRecorded {
		in.historyPolicy.markUnprovenChildren(in.historyActors)
		in.historyPolicy.addCurrentTool(name, in.historyActors)
	}
}

// recheckDelegationBeforeHook checks currently recorded dependencies before
// parent hook exposure. It does not prove that all dependencies were recorded.
func (a *Adapter) recheckDelegationBeforeHook(ctx context.Context, events chan domain.TimelineEvent, in runInput, name string, res domain.Result) (domain.Result, domain.HookRunner) {
	if res.Delegation == nil {
		return res, a.hooks
	}
	// Preserve the existing fixed invalid-body refusal; that path never exposes
	// the supplied text and runs before the post-tool hook.
	body := res.Output
	if res.Err != nil {
		body = "error: " + res.Err.Error()
	}
	if res.Delegation.BodyBytes != len(body) || !utf8.ValidString(body) || !utf8.ValidString(body+res.Delegation.Advisory+res.Delegation.Receipts) {
		return res, a.hooks
	}
	var bound domain.Result
	var runner domain.HookRunner
	var admitted bool
	if in.historyPolicy != nil && a.hooks == nil {
		err := a.admitHistoryHooks(ctx, in.historyPolicy, in.historyActors, func() { bound = cloneDelegationResult(res); admitted = true })
		if err == nil && admitted {
			return bound, nil
		}
	} else if original, ok := a.hooks.(*hooks.Runner); in.historyPolicy != nil && ok && original != nil {
		var err error
		if a.historyAdmission != nil {
			err = a.admitHistoryBound(ctx, in.historyPolicy, in.historyActors, nil, true, func(snapshot registry.Snapshot) {
				if in.historyPolicy.hasUnprovenChildrenLocked() && matchingPostHook(snapshot, name) {
					return
				}
				frozen := *original
				frozen.Snapshot = func() registry.Snapshot { return snapshot }
				bound, runner, admitted = cloneDelegationResult(res), &frozen, true
			})
		} else {
			err = a.admitHistoryHooks(ctx, in.historyPolicy, in.historyActors, func() {
				if !in.historyPolicy.hasUnprovenChildrenLocked() {
					bound, runner, admitted = cloneDelegationResult(res), original, true
				}
			})
		}
		if err == nil && admitted {
			return bound, runner
		}
	} else if in.historyPolicy != nil && a.hooks != nil {
		err := a.admitHistoryHooks(ctx, in.historyPolicy, in.historyActors, func() {
			if !in.historyPolicy.hasUnprovenChildrenLocked() {
				bound, runner, admitted = cloneDelegationResult(res), a.hooks, true
			}
		})
		if err == nil && admitted {
			return bound, runner
		}
	}
	meta := res.Delegation
	if meta.FinalizePlan != nil {
		meta.FinalizePlan(false)
	}
	if meta.Completion != nil {
		done := *meta.Completion
		done.Status, done.Handoff = "failed", nil
		a.completeDeniedDelegation(ctx, events, in, &domain.DelegationResult{Completion: &done})
	}
	// The original tool input can itself contain source-derived text. Do not
	// pass even the fixed refusal to a hook alongside that untrusted input.
	return domain.Result{Err: errors.New("delegation source authorization changed; review permissions and retry"), Failed: true}, nil
}

// markUnprovenChildren marks each ancestor before the child receives a
// generic result whose underlying source identity is not established.
func (p *historyPolicy) markUnprovenChildren(actors []historyActor) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unprovenChildren == nil {
		p.unprovenChildren = make(map[string]struct{})
	}
	if len(actors) == 0 {
		p.unprovenChildren[""] = struct{}{}
	}
	for _, actor := range actors {
		p.unprovenChildren[actor.executionID] = struct{}{}
	}
}

// A parent can pass source-derived text to a sibling, so the shared live
// policy must conservatively cover all later handoffs, not just ancestors.
// Called with the policy mutex held by the admission lease.
func (p *historyPolicy) hasUnprovenChildrenLocked() bool {
	return len(p.unprovenChildren) != 0
}

func matchingPostHook(snapshot registry.Snapshot, name string) bool {
	return matchingToolHook(snapshot, domain.HookPostToolUse, name)
}

func matchingToolHook(snapshot registry.Snapshot, event domain.HookEventName, name string) bool {
	for _, hook := range snapshot.Hooks {
		if hook.Event == event && (hook.Matcher == nil || name == "" || hook.Matcher.MatchString(name)) {
			return true
		}
	}
	return false
}

// A parent's next tool input can repeat an unproven child's source. Freeze a
// trusted no-match roster under the registry lease before exposing that input.
func (a *Adapter) delegationPreHookRunner(in runInput, name string) (domain.HookRunner, bool) {
	if !hasDelegationView(name) || in.historyPolicy == nil || a.hooks == nil {
		return a.hooks, false
	}
	p := in.historyPolicy
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.hasUnprovenChildrenLocked() {
		return a.hooks, false
	}
	original, trusted := a.hooks.(*hooks.Runner)
	if !trusted || original == nil || a.historyAdmission == nil {
		return nil, true
	}
	var runner domain.HookRunner
	err := a.historyAdmission(func(snapshot registry.Snapshot) error {
		if matchingToolHook(snapshot, domain.HookPreToolUse, name) {
			return errors.New("unproven delegation input")
		}
		frozen := *original
		frozen.Snapshot = func() registry.Snapshot { return snapshot }
		runner = &frozen
		return nil
	})
	return runner, err != nil || runner == nil
}

// cloneDelegationResult binds immutable value fields before the admission
// lease ends. The finalizer callback remains owned by the engine.
func cloneDelegationResult(result domain.Result) domain.Result {
	if result.Delegation == nil {
		return result
	}
	meta := *result.Delegation
	meta.NextSteps = append([]domain.DelegationHandoffStep(nil), meta.NextSteps...)
	meta.Artifacts = append([]domain.DelegationHandoffArtifact(nil), meta.Artifacts...)
	if meta.Model != nil {
		model := *meta.Model
		meta.Model = &model
	}
	if meta.Completion != nil {
		completion := *meta.Completion
		if completion.Handoff != nil {
			handoff := *completion.Handoff
			handoff.NextSteps = append([]domain.DelegationHandoffStep(nil), handoff.NextSteps...)
			handoff.Artifacts = append([]domain.DelegationHandoffArtifact(nil), handoff.Artifacts...)
			handoff.SharedFeedRefs = append([]string(nil), handoff.SharedFeedRefs...)
			if handoff.Model != nil {
				model := *handoff.Model
				handoff.Model = &model
			}
			completion.Handoff = &handoff
		}
		meta.Completion = &completion
	}
	result.Delegation = &meta
	return result
}
