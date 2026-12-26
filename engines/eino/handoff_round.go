package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/store"
)

// finalizeReadyHandoffs records a round-complete candidate only after the
// parent has received every tool outcome. It does not authorize disclosure
// or change the model-facing receipt; those require the source admission lease.
func (t *executionTelemetry) finalizeReadyHandoffs(ctx context.Context, msgs []*schema.Message) error {
	if t == nil || t.a == nil || t.a.st == nil || t.in.isChild || t.in.historyPolicy == nil || t.st == nil || t.st.ids == nil {
		return nil
	}
	end := len(msgs)
	// Accepted steering may follow the completed tool batch before the next
	// model call. It does not change the batch's occurrence identities.
	for end > 0 && msgs[end-1] != nil && msgs[end-1].Role == schema.User {
		end--
	}
	start := end
	for start > 0 && msgs[start-1] != nil && msgs[start-1].Role == schema.Tool {
		start--
	}
	if start == end {
		return nil
	}
	var refs []store.HandoffManifestReference
	seen := make(map[string]bool)
	for _, msg := range msgs[start:end] {
		if !delegationToolName(msg.ToolName) {
			continue
		}
		if t.st.ids.isReplay(msg) {
			// Replay selection and exact occurrence checks were restored before
			// building this history; this is not a new result round.
			continue
		}
		id := t.st.ids.resolve(msg)
		if id == "" {
			// Older replayed receipts may not have an in-memory mapping.
			continue
		}
		if seen[id] {
			return fmt.Errorf("delegation result identity is missing or ambiguous; review the research before continuing")
		}
		seen[id] = true
		_, present, err := t.a.st.SnapshotExactDelegationIfPresent(ctx, t.in.sessionID, t.in.execID, id)
		if err != nil {
			return fmt.Errorf("complete delegation handoff cannot be verified: %w", err)
		}
		if !present {
			// Failed and refused delegations normally have no exact write-up.
			// Absence alone does not prove an old compact receipt is complete.
			continue
		}
		ref, manifest, err := t.a.st.SnapshotHandoffManifest(ctx, t.in.sessionID, t.in.execID, id)
		if err != nil {
			return fmt.Errorf("complete delegation evidence is unavailable; review source permissions or narrow the task: %w", err)
		}
		if manifest.RoundFinalized {
			return fmt.Errorf("complete delegation evidence was already finalized but not selected")
		}
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		return nil
	}
	// A nested write-up is an approved source of its parent's result. Finalize
	// its occurrence in the same round so the source lease can check the chain.
	t.in.historyPolicy.mu.RLock()
	var previous []store.ExactDelegationReference
	for _, ref := range t.in.historyPolicy.delegations {
		if !seen[ref.MessageID] {
			previous = append(previous, ref)
		}
	}
	t.in.historyPolicy.mu.RUnlock()
	var prior []store.HandoffManifestReference
	for _, exact := range previous {
		if seen[exact.MessageID] {
			continue
		}
		ref, candidate, err := t.a.st.SnapshotHandoffManifest(ctx, t.in.sessionID, exact.ParentID, exact.MessageID)
		if err != nil {
			// Older handoffs whose evidence was never captured (no presence
			// marker) are excluded from full delivery and the gap is reported;
			// their compact receipts stay as unverified history. A captured
			// manifest that went missing or changed is a gap that stops.
			captured, probeErr := t.a.st.HandoffEvidenceCaptured(ctx, exact.MessageID)
			t.in.historyPolicy.mu.RLock()
			_, restored := t.in.historyPolicy.restoredDelegations[exact.MessageID]
			t.in.historyPolicy.mu.RUnlock()
			// Only recorded history is excluded: a handoff whose capture
			// failed in THIS run still stops (TestMissingNestedHandoff…).
			if probeErr != nil || captured || !restored {
				return fmt.Errorf("complete nested delegation evidence is unavailable or changed; review source permissions or narrow the task")
			}
			t.emitSlow(ctx, "Earlier delegated evidence was never captured for one handoff; its compact receipt is kept as unverified history and the evidence gap is reported.")
			continue
		}
		if ref.Delegation != exact {
			return fmt.Errorf("complete nested delegation evidence is unavailable or changed; review source permissions or narrow the task")
		}
		seen[exact.MessageID] = true
		if candidate.RoundFinalized {
			prior = append(prior, ref)
		} else {
			refs = append(refs, ref)
		}
	}
	manifest, err := t.a.snapshotHandoffCandidate(ctx, t.in)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, errHandoffCandidateLimit) {
		return fmt.Errorf("complete delegation evidence exceeds the safe capture limit; narrow the task: %w", err)
	}
	if errors.Is(err, errHandoffSourceUnavailable) {
		return fmt.Errorf("complete delegation evidence is unavailable or changed; review source access and storage before continuing: %w", err)
	}
	if errors.Is(err, errHandoffIntentUnavailable) {
		return fmt.Errorf("complete delegation history cannot be verified; review saved research before continuing: %w", err)
	}
	if err != nil {
		return fmt.Errorf("complete delegation evidence could not be captured; review source permissions and saved research before continuing: %w", err)
	}
	if manifest == nil {
		return fmt.Errorf("complete delegation evidence could not be captured; review saved research before continuing")
	}
	if manifest.Intents == nil {
		return fmt.Errorf("complete delegation history cannot be verified without an attempt checkpoint; review saved research before continuing")
	}
	// This remains optional while ordinary and failed tool outcomes lack a
	// complete, reauthorizable source closure.
	final, err := t.a.st.FinalizeHandoffRoundWithProofs(ctx, refs, prior, *manifest)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if errors.Is(err, store.ErrDelegationExactLimit) {
			return fmt.Errorf("complete delegation evidence exceeds the safe storage limit; narrow the task: %w", err)
		}
		if errors.Is(err, store.ErrHandoffRoundPersistence) {
			return fmt.Errorf("complete delegation evidence could not be saved; review the storage error before continuing: %w", err)
		}
		if errors.Is(err, store.ErrHandoffRoundChanged) {
			return fmt.Errorf("complete delegation evidence changed before it could be verified; review the research before continuing: %w", err)
		}
		return nil
	}
	// A hook which inspected only the write-up cannot approve source views.
	// An unmatched trusted roster is safe only while policy still permits it.
	if handoffHasSourceEvidence(manifest.Views) && !t.in.historyPolicy.handoffHooksFree(final) {
		return fmt.Errorf("complete delegation evidence could not be verified against hook policy; review hook settings before continuing")
	}
	if !t.in.historyPolicy.handoffHooksFree(final) || t.a.historyAdmission == nil || t.a.mcpAdmission == nil {
		if handoffHasSourceEvidence(manifest.Views) {
			return fmt.Errorf("complete delegation evidence cannot be authorized; review source policy before continuing")
		}
		return nil
	}
	var selected []store.HandoffManifestReference
	for _, ref := range final {
		if ref.Delegation.ParentID == t.in.execID {
			selected = append(selected, ref)
		}
	}
	if err := t.a.st.RecordFullHandoffSelections(ctx, t.in.sessionID, t.in.execID, selected); err != nil {
		return fmt.Errorf("complete handoff could not be recorded: %w", err)
	}
	if err := t.in.historyPolicy.retainHandoffProofs(append(final, prior...)); err != nil {
		return err
	}
	return t.in.historyPolicy.retainFullHandoffs(selected)
}

func handoffHasSourceEvidence(views []store.HandoffEvidenceView) bool {
	for _, view := range views {
		if view.Failed && ((view.Kind == "control" && view.Text == store.ControlRefusal) || (view.Kind == "ward_read" && (view.Text == store.WardReadFailure || view.Text == store.WardReadDenied))) {
			continue
		}
		return true
	}
	return false
}

// projectSelectedHandoffs prepares an immutable model request; admission and
// budget checks happen afterward. Timeline events retain the compact view.
func (t *executionTelemetry) projectSelectedHandoffs(ctx context.Context, msgs []*schema.Message) ([]*schema.Message, error) {
	p := t.in.historyPolicy
	if p == nil || t.in.isChild {
		return msgs, nil
	}
	p.mu.RLock()
	refs := make([]store.HandoffManifestReference, 0, len(p.fullHandoffs))
	for _, ref := range p.fullHandoffs {
		if ref.Delegation.ParentID == t.in.execID {
			refs = append(refs, ref)
		}
	}
	p.mu.RUnlock()
	if len(refs) == 0 {
		return msgs, nil
	}
	out := append([]*schema.Message(nil), msgs...)
	for _, ref := range refs {
		var ids *messageIDs
		if t.st != nil {
			ids = t.st.ids
		}
		index, err := findHandoffMessage(msgs, ref.Delegation, ids)
		if err != nil {
			return nil, err
		}
		actual, exact, err := t.a.st.SnapshotExactDelegation(ctx, t.in.sessionID, t.in.execID, ref.Delegation.MessageID)
		if err != nil || actual != ref.Delegation {
			return nil, fmt.Errorf("complete handoff is unavailable or changed")
		}
		manifestRef, manifest, err := t.a.st.SnapshotHandoffManifest(ctx, t.in.sessionID, t.in.execID, ref.Delegation.MessageID)
		if err != nil || manifestRef != ref || !manifest.RoundFinalized {
			return nil, fmt.Errorf("complete handoff evidence is unavailable or changed")
		}
		if len(manifest.Views) != 0 {
			evidence, err := json.Marshal(manifest.Views)
			if err != nil {
				return nil, fmt.Errorf("complete handoff evidence cannot be encoded")
			}
			exact += "\n\nAuthorized source evidence (JSON):\n" + string(evidence)
		}
		copy := *out[index]
		copy.Content = exact
		out[index] = &copy
	}
	return out, nil
}

// findHandoffMessage uses occurrence bindings when a call ID was reused.
// Unbound duplicates remain ambiguous and are never guessed.
func findHandoffMessage(msgs []*schema.Message, ref store.ExactDelegationReference, ids *messageIDs) (int, error) {
	index, count, unbound := -1, 0, false
	for i, msg := range msgs {
		if msg == nil || msg.Role != schema.Tool || msg.ToolCallID != ref.CallID || msg.ToolName != ref.ToolName {
			continue
		}
		count++
		row := ids.replayRowID(msg)
		if row == "" {
			if ids.hasOldReplay() {
				return -1, fmt.Errorf("complete handoff has an unbound occurrence in replayed history")
			}
			unbound = true
		}
		if row == ref.MessageID || row == "" {
			if index >= 0 {
				return -1, fmt.Errorf("complete handoff has an ambiguous call identity")
			}
			index = i
		}
	}
	if count > 1 && unbound {
		return -1, fmt.Errorf("complete handoff has an ambiguous call identity")
	}
	if index < 0 {
		return -1, fmt.Errorf("complete handoff is missing from the request; use a larger context or narrower task")
	}
	return index, nil
}
