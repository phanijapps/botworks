package eino

import (
	"fmt"
	"slices"

	"zbot/shard/engine/store"
)

// recordControlSource registers an approved builtin occurrence before its
// result can reach another model call. Other sources it may echo retain their
// own independent authorization requirements.
func (p *historyPolicy) recordControlSource(save func() (store.ControlHistoryReference, error), name string) error {
	if p == nil {
		return fmt.Errorf("control history is unavailable")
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
	if p.controlRoots == nil {
		p.controlRoots = make(map[string]store.ControlHistoryReference)
	}
	p.controlRoots[ref.MessageID] = ref
	p.verifyMCPCoverage = true
	p.verifyChildControls = true
	if p.currentTools == nil {
		p.currentTools = make(map[string]struct{})
	}
	if p.names == nil {
		p.names = make(map[string]struct{})
	}
	p.currentTools[name] = struct{}{}
	p.names[name] = struct{}{}
	return nil
}

// captureControls restores only host-issued receipts. Other tool results and
// derived text still require their own complete provenance.
func (p *historyPolicy) captureControls(refs []store.ControlHistoryReference, coverage store.ChildMCPCoverage, start int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ref := range refs {
		if ref.Seq >= start {
			continue
		}
		if len(p.controlRoots)+len(p.controlChildren)+len(p.nativeRoots)+len(p.nativeChildren)+len(p.mcpRefs)+len(p.childMCPRefs) >= 128 {
			return fmt.Errorf("source dependency limit exceeded")
		}
		if p.controlRoots == nil {
			p.controlRoots = make(map[string]store.ControlHistoryReference)
		}
		p.controlRoots[ref.MessageID] = ref
		if ref.SourceNamed {
			actor := historyActor{name: ref.Agent, executionID: ref.ExecutionID}
			found := false
			for _, existing := range p.originActors {
				found = found || existing == actor
			}
			if !found {
				p.originActors = append(p.originActors, actor)
			}
			p.addOriginNames(actor, p.names)
		}
	}
	for _, recipient := range coverage.Recipients {
		if recipient.AttemptStart >= start {
			continue
		}
		names := make(map[string]struct{})
		for _, ref := range refs {
			if ref.Seq < start && (ref.AttemptID == recipient.AttemptID || ref.Seq < recipient.AttemptStart) {
				if name := builtinControlTool(ref.Class); name != "" {
					names[name] = struct{}{}
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		if len(recipient.Origins) == 0 {
			return fmt.Errorf("control recipient history is invalid")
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
	if len(p.controlRoots) != 0 {
		p.verifyMCPCoverage = true
		p.verifyChildControls = true
	}
	if len(p.mcpRecipients) > 128 || len(p.originActors) > 128 {
		return fmt.Errorf("control recipient history exceeds safety limits")
	}
	return nil
}

// rejectUnknownControls never treats a builtin-looking legacy result as proof
// that the host builtin produced it. Later assistant text may repeat it.
func rejectUnknownControls(rows []store.Message, refs []store.ControlHistoryReference, refusals []store.ControlRefusalReference, start int64) error {
	known := make(map[string]int64, len(refs)+len(refusals))
	for _, ref := range refs {
		known[ref.MessageID] = ref.Seq
	}
	for _, ref := range refusals {
		known[ref.MessageID] = ref.Seq
	}
	for _, row := range rows {
		if row.Seq < start && row.Role == "tool" && (row.ToolName == "echo" || row.ToolName == "clock.now") && (row.Seq <= 0 || known[row.ID] != row.Seq) {
			return fmt.Errorf("earlier builtin result lacks authorization provenance; review the saved work and start a new session")
		}
	}
	return nil
}

// addCurrentControlRefusal tracks only a committed fixed denial.
func (p *historyPolicy) addCurrentControlRefusal(ref store.ControlRefusalReference) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.controlRefusals == nil {
		p.controlRefusals = make(map[string]store.ControlRefusalReference)
	}
	p.controlRefusals[ref.MessageID] = ref
}

// onlyFixedRefusalsLocked permits a fixed refusal to be rechecked without a
// registry when no other historical source or actor needs tool policy.
func (p *historyPolicy) onlyFixedRefusalsLocked(handoffs int) bool {
	return len(p.controlRefusals) != 0 && handoffs == 0 && len(p.names) == 0 && len(p.currentTools) == 0 && len(p.unprovenChildren) == 0 && len(p.feeds) == 0 && len(p.delegations) == 0 && len(p.mcpOrigins) == 0 && len(p.mcpRefs) == 0 && len(p.childMCPRefs) == 0 && len(p.nativeRoots) == 0 && len(p.nativeChildren) == 0 && len(p.wardReads) == 0 && !p.verifyWardReads && len(p.wardFailureOrigins) == 0 && len(p.controlRoots) == 0 && len(p.controlChildren) == 0 && !p.verifyChildControls && len(p.mcpRecipients) == 0 && !p.verifyMCPCoverage
}

// captureControlRefusals restores earlier fixed host-proven denials.
func (p *historyPolicy) captureControlRefusals(refs []store.ControlRefusalReference, start int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ref := range refs {
		if ref.Seq >= start {
			continue
		}
		if p.controlRefusals == nil {
			p.controlRefusals = make(map[string]store.ControlRefusalReference)
		}
		p.controlRefusals[ref.MessageID] = ref
	}
}

// policyRowsWithoutControlRefusals keeps fixed denials from masquerading as
// source access. The actual transcript remains unchanged for model replay.
func policyRowsWithoutControlRefusals(rows []store.Message, refs []store.ControlRefusalReference, start int64) []store.Message {
	if len(refs) == 0 {
		return rows
	}
	denied := make(map[string]int64, len(refs))
	for _, ref := range refs {
		if ref.Seq < start {
			denied[ref.MessageID] = ref.Seq
		}
	}
	filtered := make([]store.Message, 0, len(rows))
	for _, row := range rows {
		if row.Role == "tool" && denied[row.ID] == row.Seq && row.Seq > 0 {
			continue
		}
		filtered = append(filtered, row)
	}
	return filtered
}
