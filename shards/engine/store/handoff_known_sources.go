package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// validateHandoffKnownSources is a necessary check, not a complete transitive
// authorization proof. It declines prior attempts with unproven tool activity,
// unknown tools and unresolved calls. Other handoffs are accepted only when the caller also
// requires each occurrence's checkpoint under this lease.
func validateHandoffKnownSources(ctx context.Context, db intentQueryer, sessionID string, handoff ExactDelegationReference, manifest HandoffEvidenceManifest, siblings []ExactDelegationReference) error {
	checkpoint := manifest.Intents
	if checkpoint == nil {
		return fmt.Errorf("handoff tool intent checkpoint is unavailable")
	}
	var start int64
	err := db.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=?`, checkpoint.AttemptID, sessionID, manifest.Sources.RootID).Scan(&start)
	if err != nil {
		return fmt.Errorf("handoff prior dependencies are not yet proven")
	}
	prior, err := handoffPriorIntents(ctx, db, sessionID, manifest.Sources.RootID, checkpoint.AttemptID, start)
	if err != nil {
		return fmt.Errorf("handoff prior dependencies are not yet proven: %w", err)
	}
	receipts, end, err := readToolIntents(ctx, db, sessionID, checkpoint.AttemptID, 32*1024*1024)
	if err != nil || end < checkpoint.ThroughSeq {
		return fmt.Errorf("handoff intent history is unavailable")
	}
	bounded := prior
	for _, receipt := range receipts {
		bounded = append(bounded, boundedHandoffIntent{ToolIntentReceipt: receipt, end: checkpoint.ThroughSeq})
	}
	type sourceIdentity struct{ execution, tool string }
	known := make(map[string]sourceIdentity)
	ambiguous := false
	add := func(id, execution, tool string) {
		if _, exists := known[id]; exists || id == "" || execution == "" || tool == "" {
			ambiguous = true
			return
		}
		known[id] = sourceIdentity{execution, tool}
	}
	for _, ref := range manifest.Sources.NativeRoots {
		add(ref.MessageID, ref.ExecutionID, "karta_fetch_url")
	}
	for _, item := range manifest.Sources.NativeChildren {
		add(item.Reference.MessageID, item.Reference.ExecutionID, "karta_fetch_url")
	}
	for _, ref := range manifest.Sources.MCPRoots {
		add(ref.MessageID, ref.ExecutionID, ref.ExternalName)
	}
	for _, item := range manifest.Sources.MCPChildren {
		add(item.Reference.MessageID, item.Reference.ExecutionID, item.Reference.ExternalName)
	}
	for _, ref := range manifest.Sources.Controls {
		add(ref.MessageID, ref.ExecutionID, controlClassTool(ref.Class))
	}
	for _, ref := range manifest.Sources.ControlRefusals {
		add(ref.MessageID, ref.ExecutionID, ref.Tool)
	}
	for _, item := range manifest.Sources.ChildControls {
		tool, _ := childControlClassTool(item.Reference.Class)
		add(item.Reference.MessageID, item.Reference.ExecutionID, tool)
	}
	for _, item := range manifest.Sources.WardReads {
		add(item.Reference.MessageID, item.Reference.ExecutionID, "read")
	}
	for _, ref := range manifest.Sources.Feeds {
		add(ref.MessageID, ref.ExecutionID, "karta_read_feed")
	}
	if ambiguous {
		return fmt.Errorf("%w: handoff source identities are invalid or ambiguous", ErrHandoffRoundChanged)
	}
	type resultKey struct{ execution, callID string }
	type toolResult struct {
		id, name string
		seq      int64
	}
	results := make(map[resultKey][]toolResult)
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(id AS BLOB))<=512 THEN id ELSE '' END,CASE WHEN length(CAST(execution_id AS BLOB))<=512 THEN execution_id ELSE '' END,CASE WHEN length(CAST(COALESCE(tool_call_id,'') AS BLOB))<=512 THEN COALESCE(tool_call_id,'') ELSE '' END,CASE WHEN length(CAST(COALESCE(tool_name,'') AS BLOB))<=256 THEN COALESCE(tool_name,'') ELSE '' END,seq FROM messages WHERE session_id=? AND role='tool' AND seq<=? LIMIT 1025`, sessionID, checkpoint.ThroughSeq)
	if err != nil {
		return err
	}
	resultCount := 0
	for rows.Next() {
		var id, execution, callID, name string
		var seq int64
		if err = rows.Scan(&id, &execution, &callID, &name, &seq); err != nil {
			_ = rows.Close()
			return err
		}
		resultCount++
		if resultCount > 1024 || id == "" || execution == "" || callID == "" || name == "" {
			_ = rows.Close()
			return fmt.Errorf("%w: handoff contains an invalid or excessive tool result", ErrHandoffRoundChanged)
		}
		key := resultKey{execution, callID}
		results[key] = append(results[key], toolResult{id: id, name: name, seq: seq})
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	seenResults := make(map[string]bool)
	type call struct {
		ID       string `json:"id"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	type occurrence struct {
		key            resultKey
		name           string
		seq, next, end int64
	}
	var occurrences []occurrence
	for _, receipt := range bounded {
		if receipt.Seq > checkpoint.ThroughSeq {
			continue
		}
		var calls []call
		if json.Unmarshal([]byte(receipt.Calls), &calls) != nil || len(calls) == 0 || len(calls) > 128 {
			return fmt.Errorf("%w: handoff tool intent is invalid", ErrHandoffRoundChanged)
		}
		batchCalls := make(map[resultKey]bool)
		for _, item := range calls {
			key := resultKey{receipt.ExecutionID, item.ID}
			if item.ID == "" || len(item.ID) > 512 || item.Function.Name == "" || len(item.Function.Name) > 256 || batchCalls[key] || len(occurrences) >= 1024 {
				return fmt.Errorf("%w: handoff tool call identity is invalid", ErrHandoffRoundChanged)
			}
			batchCalls[key] = true
			occurrences = append(occurrences, occurrence{key: key, name: item.Function.Name, seq: receipt.Seq, end: receipt.end})
		}
	}
	// A reused call ID is a different occurrence only after its previous
	// result. Bound each occurrence by the next intent with the same ID.
	next := make(map[resultKey]int64)
	for i := len(occurrences) - 1; i >= 0; i-- {
		occurrences[i].next = next[occurrences[i].key]
		next[occurrences[i].key] = occurrences[i].seq
	}
	for _, item := range occurrences {
		var matchedResult toolResult
		matches := 0
		for _, result := range results[item.key] {
			if result.seq > item.seq && result.seq <= item.end && (item.next == 0 || result.seq < item.next) {
				matchedResult, matches = result, matches+1
			}
		}
		if matches > 1 || (matches == 1 && (matchedResult.name != item.name || seenResults[matchedResult.id])) {
			return fmt.Errorf("%w: handoff tool result identity is ambiguous or mismatched", ErrHandoffRoundChanged)
		}
		if matches == 0 {
			return fmt.Errorf("handoff tool result is missing or ambiguous")
		}
		resultID, toolName := matchedResult.id, matchedResult.name
		seenResults[resultID] = true
		if resultID == handoff.MessageID && item.key.execution == handoff.ParentID && strings.HasPrefix(toolName, "delegate_") {
			continue
		}
		if strings.HasPrefix(toolName, "delegate_") {
			matched := false
			for _, sibling := range siblings {
				if sibling.MessageID == resultID && sibling.SessionID == sessionID && sibling.ParentID == item.key.execution && sibling.CallID == item.key.callID {
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		source, ok := known[resultID]
		if !ok && toolName == "karta_fetch_url" {
			// A host-recorded fixed refusal contains no fetched source. Its
			// occurrence and fixed view are rechecked in this same lease.
			refused, err := validNativeFetchRefusal(ctx, db, sessionID, manifest.Sources.RootID, resultID, matchedResult.seq)
			if err != nil {
				return err
			}
			if refused {
				continue
			}
		}
		if !ok && strings.HasPrefix(toolName, "mcp_") {
			refused, err := validMCPRefusal(ctx, db, sessionID, manifest.Sources.RootID, resultID, matchedResult.seq)
			if err != nil {
				return err
			}
			if refused {
				continue
			}
		}
		if !ok || source.execution != item.key.execution || source.tool != toolName || source.tool == "" {
			return fmt.Errorf("handoff contains a tool result without supported source provenance")
		}
	}
	if !seenResults[handoff.MessageID] {
		return fmt.Errorf("handoff result is outside the intent checkpoint")
	}
	if len(seenResults) != resultCount {
		return fmt.Errorf("handoff contains an unpaired tool result")
	}
	return ctx.Err()
}
