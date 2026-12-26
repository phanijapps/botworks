package eino

import (
	"fmt"
	"slices"

	"zbot/shard/engine/store"
)

func (p *historyPolicy) requireWardReadCoverage() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.verifyWardReads = true
	p.mu.Unlock()
}

// Called with p.mu held.
func (p *historyPolicy) hasWardReadSourcesLocked() bool {
	for _, ref := range p.wardReads {
		if !ref.Failed {
			return true
		}
	}
	return false
}

// Failed reads contain only a fixed refusal; their execution chain is still
// needed for receipt validation but is not a source permission dependency.
func (p *historyPolicy) addWardFailureOriginsLocked(actors []historyActor) error {
	for _, actor := range actors {
		if !slices.Contains(p.wardFailureOrigins, actor) && !slices.Contains(p.originActors, actor) {
			if len(p.wardFailureOrigins)+len(p.originActors) >= 128 {
				return fmt.Errorf("ward refusal ancestry exceeds safety limits")
			}
			p.wardFailureOrigins = append(p.wardFailureOrigins, actor)
		}
	}
	return nil
}

// Fixed failures contain no approved file content and do not require the read
// tool to remain granted. Receipt identity is still checked under the lease.
func policyRowsWithoutWardReadFailures(rows []store.Message, occurrences []store.WardReadOccurrence, start int64) []store.Message {
	failed := make(map[string]int64)
	for _, item := range occurrences {
		if item.Reference.Failed && item.Reference.Seq < start {
			failed[item.Reference.MessageID] = item.Reference.Seq
		}
	}
	if len(failed) == 0 {
		return rows
	}
	filtered := make([]store.Message, 0, len(rows))
	for _, row := range rows {
		if row.Role != "tool" || row.Seq <= 0 || failed[row.ID] != row.Seq {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

// captureWardReads restores receipt identities and conservative possible
// recipients. Complete occurrence coverage is a separate requirement.
func (p *historyPolicy) captureWardReads(rows []store.Message, snapshot store.ExactRootHistory, start int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var sources []store.WardReadHistoryReference
	addOrigin := func(actor historyActor, seq int64) {
		if !slices.Contains(p.originActors, actor) {
			p.originActors = append(p.originActors, actor)
		}
		p.addOriginNames(actor, actorToolNames(rows, seq, "read"))
	}
	for _, item := range snapshot.WardReads {
		ref := item.Reference
		if ref.Seq >= start {
			continue
		}
		if p.wardReads == nil {
			p.wardReads = make(map[string]store.WardReadHistoryReference)
		}
		p.wardReads[ref.MessageID] = ref
		if ref.Failed {
			actors := make([]historyActor, 0, len(item.Origins))
			for _, origin := range item.Origins {
				actors = append(actors, historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth})
			}
			if err := p.addWardFailureOriginsLocked(actors); err != nil {
				return err
			}
			continue
		}
		sources = append(sources, ref)
		if ref.ExecutionID == ref.RootID && ref.SourceNamed {
			addOrigin(historyActor{name: ref.Agent, executionID: ref.ExecutionID}, ref.Seq)
		}
		for _, origin := range item.Origins {
			addOrigin(historyActor{name: origin.Agent, executionID: origin.ExecutionID, parentID: origin.ParentID, depth: origin.Depth}, ref.Seq)
		}
	}
	if len(sources) == 0 {
		return nil
	}
	p.verifyMCPCoverage = true
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.names["read"] = struct{}{}
	for _, recipient := range snapshot.ChildNativeCoverage.Recipients {
		if recipient.AttemptStart >= start {
			continue
		}
		relevant := false
		for _, source := range sources {
			if source.AttemptID == recipient.AttemptID || source.Seq < recipient.AttemptStart {
				relevant = true
				break
			}
		}
		if !relevant {
			continue
		}
		if len(recipient.Origins) == 0 {
			return fmt.Errorf("ward read recipient history is invalid")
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
			p.addOriginNames(actor, map[string]struct{}{"read": {}})
		}
	}
	if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs)+len(p.wardReads) > 128 || len(p.mcpRecipients) > 128 || len(p.originActors) > 128 {
		return fmt.Errorf("source dependency history exceeds safety limits")
	}
	return nil
}
