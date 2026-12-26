package eino

import (
	"context"
	"fmt"
	"slices"
	"zbot/zh/domain"

	"zbot/shard/engine/store"
)

// recordChildControlRefusal tracks the fixed denial without marking the
// refused capability as a source used by the child.
func (p *historyPolicy) recordChildControlRefusal(save func() (store.ControlHistoryReference, error), rootID string, actors []historyActor) error {
	if p == nil || rootID == "" || len(actors) == 0 || len(actors) > 15 {
		return fmt.Errorf("child control refusal history is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs) >= 128 {
		return fmt.Errorf("source dependency limit exceeded")
	}
	ref, err := save()
	if err != nil {
		return err
	}
	origins := make([]store.FeedOriginActor, 0, len(actors))
	for i := len(actors) - 1; i >= 0; i-- {
		actor := actors[i]
		origins = append(origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
	}
	if p.controlChildren == nil {
		p.controlChildren = make(map[string]store.ChildControlHistoryReference)
	}
	p.controlChildren[ref.MessageID] = store.ChildControlHistoryReference{Reference: ref, RootExecutionID: rootID, Origins: origins}
	p.verifyChildControls = true
	return nil
}

// recordChildControl serializes the approved write and live dependency update
// with model admission. The concrete implementation is stamped at dispatch.
func (p *historyPolicy) recordChildControl(save func() (store.ControlHistoryReference, error), rootID, name string, actors []historyActor) error {
	if p == nil || rootID == "" || len(actors) == 0 || len(actors) > 15 {
		return fmt.Errorf("child control history is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs) >= 128 {
		return fmt.Errorf("source dependency limit exceeded")
	}
	ref, err := save()
	if err != nil {
		return err
	}
	origins := make([]store.FeedOriginActor, 0, len(actors))
	for i := len(actors) - 1; i >= 0; i-- {
		actor := actors[i]
		origins = append(origins, store.FeedOriginActor{ExecutionID: actor.executionID, ParentID: actor.parentID, Agent: actor.name, Depth: actor.depth})
	}
	if p.controlChildren == nil {
		p.controlChildren = make(map[string]store.ChildControlHistoryReference)
	}
	p.controlChildren[ref.MessageID] = store.ChildControlHistoryReference{Reference: ref, RootExecutionID: rootID, Origins: origins}
	p.verifyChildControls = true
	if p.currentTools == nil {
		p.currentTools = make(map[string]struct{})
	}
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.currentTools[name] = struct{}{}
	p.names[name] = struct{}{}
	for _, actor := range actors {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, p.names)
	}
	return nil
}

func (a *Adapter) saveChildControlApproved(ctx context.Context, in runInput, id, name, args, content string, result domain.Result) error {
	if a.mcpAdmission == nil || in.sourceAttemptID == nil || *in.sourceAttemptID == "" || in.sourceRootID == "" {
		return fmt.Errorf("child control attempt is unavailable")
	}
	ref := store.ControlHistoryReference{MessageID: id, SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), SourceNamed: true, AttemptID: *in.sourceAttemptID, Class: result.ControlOrigin}
	return in.historyPolicy.recordChildControl(func() (store.ControlHistoryReference, error) {
		return a.st.SaveChildControlHistory(ctx, in.sourceRootID, ref, args, content)
	}, in.sourceRootID, name, in.historyActors)
}

// captureChildControls restores source ancestry and conservatively treats all
// same/later-attempt children as potential recipients, including siblings.
func (p *historyPolicy) captureChildControls(rows []store.Message, refs []store.ChildControlHistoryReference, coverage store.ChildControlCoverage, start int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, item := range refs {
		r := item.Reference
		if r.Seq >= start {
			continue
		}
		if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs) >= 128 {
			return fmt.Errorf("source dependency limit exceeded")
		}
		if p.controlChildren == nil {
			p.controlChildren = make(map[string]store.ChildControlHistoryReference)
		}
		p.controlChildren[r.MessageID] = item
		// A fixed refusal contains no tool result and needs no tool permission.
		if childControlRefusal(r.Class) {
			continue
		}
		name := builtinControlTool(r.Class)
		if name == "" {
			return fmt.Errorf("child control class unavailable")
		}
		if p.names == nil {
			p.names = make(map[string]struct{})
		}
		p.names[name] = struct{}{}
		names := actorToolNames(rows, r.Seq, name)
		for _, origin := range item.Origins {
			actor := historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}
			if !slices.Contains(p.originActors, actor) {
				p.originActors = append(p.originActors, actor)
			}
			p.addOriginNames(actor, names)
		}
	}
	for _, recipient := range coverage.Recipients {
		if recipient.AttemptStart >= start {
			continue
		}
		names := make(map[string]struct{})
		for _, item := range refs {
			r := item.Reference
			if r.Seq < start && (r.AttemptID == recipient.AttemptID || r.Seq < recipient.AttemptStart) {
				if name := builtinControlTool(r.Class); name != "" {
					names[name] = struct{}{}
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		if len(recipient.Origins) == 0 {
			return fmt.Errorf("child control recipient history is invalid")
		}
		leaf := recipient.Origins[0].ExecutionID
		if !slices.ContainsFunc(p.mcpRecipients, func(r store.ChildMCPRecipient) bool {
			return len(r.Origins) != 0 && r.Origins[0].ExecutionID == leaf && r.AttemptID == recipient.AttemptID
		}) {
			p.mcpRecipients = append(p.mcpRecipients, recipient)
		}
		for _, origin := range recipient.Origins {
			actor := historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}
			if !slices.Contains(p.originActors, actor) {
				p.originActors = append(p.originActors, actor)
			}
			p.addOriginNames(actor, names)
		}
	}
	if len(p.controlChildren) != 0 {
		p.verifyChildControls = true
	}
	if len(p.mcpRecipients) > 128 || len(p.originActors) > 128 {
		return fmt.Errorf("child control dependency history exceeds safety limits")
	}
	return nil
}

func childControlRefusal(class string) bool {
	return class == "refusal.echo.v1" || class == "refusal.clock.v1"
}
