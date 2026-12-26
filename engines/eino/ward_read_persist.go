package eino

import (
	"context"
	"fmt"
	"slices"

	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/progress"
)

// saveWardReadApproved commits the exact post-hook view before it can reach a
// model, while the current ward is pinned and the dependency set is locked.
func (a *Adapter) saveWardReadApproved(ctx context.Context, in runInput, id, args, content string, result domain.Result) error {
	if in.historyPolicy == nil || result.WardReadIdentity == nil || (in.wardHost == nil && result.Err == nil && !result.Failed) {
		return fmt.Errorf("ward read identity unavailable")
	}
	root, attempt := in.execID, in.attemptID
	if in.isChild {
		root, attempt = in.sourceRootID, in.sourceAttemptID
	}
	if root == "" || attempt == nil || *attempt == "" {
		return fmt.Errorf("ward read attempt unavailable")
	}
	identity := *result.WardReadIdentity
	ref := store.WardReadHistoryReference{MessageID: id, SessionID: in.sessionID, RootID: root, ExecutionID: in.execID, Agent: in.agent(), SourceNamed: in.isChild || in.agentName != "", AttemptID: *attempt, Ward: identity, Failed: result.Err != nil || result.Failed}
	p := in.historyPolicy
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs)+len(p.wardReads) >= 128 {
		return fmt.Errorf("source dependency limit exceeded")
	}
	if ref.Failed {
		if err := p.addWardFailureOriginsLocked(in.historyActors); err != nil {
			return err
		}
	}
	guard := func(prepare, commit func() error) error {
		if ref.Failed {
			if err := prepare(); err != nil {
				return err
			}
			return commit()
		}
		return in.wardHost.WithSourceCommitSameEpoch(identity, prepare, commit)
	}
	saved, err := a.st.SaveWardReadHistory(ctx, ref, args, content, guard)
	if err != nil {
		return err
	}
	if p.wardReads == nil {
		p.wardReads = make(map[string]store.WardReadHistoryReference)
	}
	p.wardReads[saved.MessageID] = saved
	if ref.Failed {
		return nil
	}
	p.wardHost = in.wardHost
	if p.currentTools == nil {
		p.currentTools = make(map[string]struct{})
	}
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.currentTools["read"] = struct{}{}
	p.names["read"] = struct{}{}
	for _, actor := range in.historyActors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, p.names)
	}
	return nil
}

// saveWardReadDenial records only a fixed refusal, never the blocked output.
func (a *Adapter) saveWardReadDenial(ctx context.Context, in runInput, id, args string) error {
	identity := domain.UnhostedWardSourceIdentity()
	return a.saveWardReadApproved(ctx, in, id, args, store.WardReadDenied, domain.Result{Failed: true, WardReadIdentity: &identity})
}

func (a *Adapter) denyWardReadResult(ctx context.Context, events chan domain.TimelineEvent, in runInput, tracker *progress.Tracker, id, callID, args string, staged bool) string {
	if staged {
		tracker.Record("read", args, "blocked by hook")
		id = a.emitToolCall(ctx, events, in, schema.ToolCall{ID: callID, Function: schema.FunctionCall{Name: "read"}}, store.WardReadDenied, false, true)
	}
	if err := a.saveWardReadDenial(ctx, in, id, args); err != nil {
		return "error: could not persist the read refusal"
	}
	if !staged {
		a.publishFinal(ctx, events, in, id, callID, "read", store.WardReadDenied)
	}
	return store.WardReadDenied
}
