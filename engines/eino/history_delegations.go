package eino

import (
	"context"
	"fmt"
	"slices"

	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func (p *historyPolicy) addOriginNames(actor historyActor, names map[string]struct{}) {
	if p.originNames == nil {
		p.originNames = make(map[historyActor]map[string]struct{})
	}
	if p.originNames[actor] == nil {
		p.originNames[actor] = make(map[string]struct{})
	}
	for name := range names {
		p.originNames[actor][name] = struct{}{}
	}
}

func containsDelegationResult(messages []*schema.Message) bool {
	for _, message := range messages {
		if message != nil && message.Role == schema.Tool && delegationToolName(message.ToolName) {
			return true
		}
	}
	return false
}

func (a *Adapter) approveDelegationAfterHook(ctx context.Context, events chan domain.TimelineEvent, in runInput, meta *domain.DelegationResult, handoff domain.DelegationHandoff, id, encoded, content string, decision domain.HookDecision) string {
	view := a.approveDelegation(ctx, events, in, meta, handoff, id, encoded, content)
	if view == encoded {
		a.rememberUnmatchedHandoffHook(in.historyPolicy, id, decision)
	}
	return view
}

func (a *Adapter) rememberUnmatchedHandoffHook(p *historyPolicy, id string, decision domain.HookDecision) {
	if p == nil || id == "" {
		return
	}
	free := a.hooks == nil
	if _, trusted := a.hooks.(*hooks.Runner); trusted {
		ran, ok := decision.Context["hooks"].([]string)
		free = ok && len(ran) == 0
	}
	if !free {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hookFreeHandoffs == nil {
		p.hookFreeHandoffs = make(map[string]bool)
	}
	p.hookFreeHandoffs[id] = true
}

func (p *historyPolicy) handoffHooksFree(refs []store.HandoffManifestReference) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, ref := range refs {
		if !p.hookFreeHandoffs[ref.Delegation.MessageID] {
			return false
		}
	}
	return true
}

// Conservatively reject a newly configured delegation hook: source evidence
// was not part of the earlier result hook's inspected payload.
func delegationPostHookConfigured(snapshot registry.Snapshot, refs []store.HandoffManifestReference) bool {
	for _, hook := range snapshot.Hooks {
		if hook.Event != domain.HookPostToolUse {
			continue
		}
		if hook.Matcher == nil {
			return true
		}
		for _, ref := range refs {
			if ref.Delegation.ToolName == "" || hook.Matcher.MatchString(ref.Delegation.ToolName) {
				return true
			}
		}
	}
	return false
}

// SetHistoryAdmission installs the host's short registry read lease.
func (a *Adapter) SetHistoryAdmission(admit func(func(registry.Snapshot) error) error) {
	a.historyAdmission = admit
}

// mergeFullHandoffsLocked requires p.mu and retains all previously selected
// exact views because later assistant text can repeat their contents.
func (p *historyPolicy) mergeFullHandoffsLocked(refs []store.HandoffManifestReference) ([]store.HandoffManifestReference, error) {
	if len(p.fullHandoffs) == 0 {
		return refs, nil
	}
	all := make(map[string]store.HandoffManifestReference, len(refs)+len(p.fullHandoffs))
	for _, ref := range refs {
		all[ref.Delegation.MessageID] = ref
	}
	for id, ref := range p.fullHandoffs {
		if old, ok := all[id]; ok && old != ref {
			return nil, fmt.Errorf("delegation handoff identity changed")
		}
		all[id] = ref
	}
	out := make([]store.HandoffManifestReference, 0, len(all))
	for _, ref := range all {
		out = append(out, ref)
	}
	return out, nil
}

func (p *historyPolicy) mergeHandoffProofsLocked(refs []store.HandoffManifestReference) ([]store.HandoffManifestReference, error) {
	if len(p.handoffProofs) == 0 {
		return refs, nil
	}
	all := make(map[string]store.HandoffManifestReference, len(refs)+len(p.handoffProofs))
	for _, ref := range refs {
		all[ref.Delegation.MessageID] = ref
	}
	for id, ref := range p.handoffProofs {
		if old, ok := all[id]; ok && old != ref {
			return nil, fmt.Errorf("delegation proof identity changed")
		}
		all[id] = ref
	}
	out := make([]store.HandoffManifestReference, 0, len(all))
	for _, ref := range all {
		out = append(out, ref)
	}
	return out, nil
}

func (p *historyPolicy) retainHandoffProofs(refs []store.HandoffManifestReference) error {
	if p == nil {
		return fmt.Errorf("delegation source policy is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.handoffProofs == nil {
		p.handoffProofs = make(map[string]store.HandoffManifestReference)
	}
	for _, ref := range refs {
		id := ref.Delegation.MessageID
		if old, ok := p.handoffProofs[id]; ok && old != ref {
			return fmt.Errorf("delegation proof identity changed")
		}
	}
	for _, ref := range refs {
		p.handoffProofs[ref.Delegation.MessageID] = ref
	}
	return nil
}

// restoreSelectedProofs recovers nested occurrence identities, never private
// child transcripts. The model admission lease rechecks their source closure.
func (a *Adapter) restoreSelectedProofs(ctx context.Context, in runInput, selected []store.HandoffManifestReference) error {
	proofs := append([]store.HandoffManifestReference(nil), selected...)
	for _, selectedRef := range selected {
		actual, manifest, err := a.st.SnapshotHandoffManifest(ctx, in.sessionID, in.execID, selectedRef.Delegation.MessageID)
		if err != nil || actual != selectedRef || !manifest.RoundFinalized {
			return fmt.Errorf("selected handoff proof is unavailable")
		}
		dependencies := append(append([]store.ExactDelegationReference(nil), manifest.Sources.Proofs...), manifest.Sources.Delegations...)
		for _, nested := range dependencies {
			ref, childManifest, err := a.st.SnapshotHandoffManifest(ctx, in.sessionID, nested.ParentID, nested.MessageID)
			if err != nil || ref.Delegation != nested || !childManifest.RoundFinalized {
				return fmt.Errorf("nested handoff proof is unavailable")
			}
			var chain []historyActor
			parent := nested.ParentID
			for parent != manifest.Sources.RootID {
				index := slices.IndexFunc(manifest.Sources.Origins, func(origin store.FeedOriginActor) bool { return origin.ExecutionID == parent })
				if index < 0 || len(chain) >= 15 {
					return fmt.Errorf("nested handoff parent chain is unavailable")
				}
				origin := manifest.Sources.Origins[index]
				chain = append(chain, historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth})
				parent = origin.ParentID
			}
			slices.Reverse(chain)
			in.historyPolicy.addDelegation(nested, chain)
			proofs = append(proofs, ref)
		}
	}
	return in.historyPolicy.retainHandoffProofs(proofs)
}

func (p *historyPolicy) retainFullHandoffs(refs []store.HandoffManifestReference) error {
	if p == nil {
		return fmt.Errorf("delegation source policy is unavailable")
	}
	if len(refs) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fullHandoffs == nil {
		p.fullHandoffs = make(map[string]store.HandoffManifestReference)
	}
	for _, ref := range refs {
		if old, exists := p.fullHandoffs[ref.Delegation.MessageID]; exists && old != ref {
			return fmt.Errorf("delegation handoff identity changed")
		}
	}
	for _, ref := range refs {
		p.fullHandoffs[ref.Delegation.MessageID] = ref
	}
	return nil
}

func (p *historyPolicy) hasFullHandoffs() bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.fullHandoffs) != 0
}

func (a *Adapter) admitHistoryHooks(ctx context.Context, p *historyPolicy, actors []historyActor, bind func()) error {
	return a.admitHistoryWithHandoffs(ctx, p, actors, nil, bind)
}

func (a *Adapter) admitHistoryWithHandoffs(ctx context.Context, p *historyPolicy, actors []historyActor, refs []store.HandoffManifestReference, bind func()) error {
	return a.admitHistoryBound(ctx, p, actors, refs, false, func(registry.Snapshot) { bind() })
}

// addDelegation retains an exact occurrence identity across model calls.
// It does not authorize the sources underlying the write-up.
func (p *historyPolicy) addDelegation(ref store.ExactDelegationReference, actors []historyActor) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.delegations == nil {
		p.delegations = make(map[string]store.ExactDelegationReference)
	}
	p.delegations[ref.MessageID] = ref
	for _, actor := range actors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, map[string]struct{}{dispatchDelegateTool: {}})
	}
}

func (a *Adapter) trackDelegation(ctx context.Context, parent runInput, id string) error {
	if parent.historyPolicy == nil {
		return nil
	}
	ref, _, err := a.st.SnapshotExactDelegation(ctx, parent.sessionID, parent.execID, id)
	if err != nil {
		return err
	}
	parent.historyPolicy.addDelegation(ref, parent.historyActors)
	return nil
}

// restoreDelegation tracks an exact root receipt recovered during replay.
// Compact-only legacy receipts are left to the existing provenance rules;
// they are never treated as exact handoffs.
func (a *Adapter) restoreDelegation(ctx context.Context, in runInput, id string) error {
	if in.historyPolicy == nil {
		return nil
	}
	in.historyPolicy.mu.RLock()
	_, tracked := in.historyPolicy.delegations[id]
	in.historyPolicy.mu.RUnlock()
	if tracked {
		return nil
	}
	ref, found, err := a.st.SnapshotExactDelegationIfPresent(ctx, in.sessionID, in.execID, id)
	if err != nil {
		return err
	}
	if found {
		in.historyPolicy.addDelegation(ref, nil)
		in.historyPolicy.mu.Lock()
		if in.historyPolicy.restoredDelegations == nil {
			in.historyPolicy.restoredDelegations = make(map[string]struct{})
		}
		in.historyPolicy.restoredDelegations[id] = struct{}{}
		in.historyPolicy.mu.Unlock()
	}
	return nil
}
