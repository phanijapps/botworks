package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"unicode/utf8"
)

// ErrDelegationExactLimit means the complete approved handoff cannot be kept
// within the bounded reconstruction budget without dropping material.
var ErrDelegationExactLimit = errors.New("delegation: complete result exceeds the safe context limit; use a larger context or a narrower task")

const delegationExactMaxBytes = 32 * 1024 * 1024

// SaveExactDelegationHandoff stores the approved complete result separately
// from the compact timeline receipt. This is not source authorization: callers
// must recheck the full transitive source and recipient policy before reuse.
func (s *Store) SaveExactDelegationHandoff(id, sessionID, parentID, childID, compact, exact string, readable bool, completion Event) error {
	return s.saveExactDelegationHandoff(id, sessionID, parentID, childID, compact, exact, readable, completion, nil)
}

// SaveExactDelegationWithEvidence persists a candidate evidence manifest in
// the same transaction as the approved handoff. The manifest does not prove
// source completeness or authorize disclosure; admission must establish both.
func (s *Store) SaveExactDelegationWithEvidence(id, sessionID, parentID, childID, compact, exact string, readable bool, completion Event, manifest HandoffEvidenceManifest) error {
	return s.saveExactDelegationHandoff(id, sessionID, parentID, childID, compact, exact, readable, completion, &manifest)
}

func (s *Store) saveExactDelegationHandoff(id, sessionID, parentID, childID, compact, exact string, readable bool, completion Event, manifest *HandoffEvidenceManifest) error {
	if len(exact) > delegationExactMaxBytes {
		return ErrDelegationExactLimit
	}
	if id == "" || sessionID == "" || parentID == "" || childID == "" || !utf8.ValidString(exact) || completion.SessionID != sessionID || completion.ExecutionID != childID || completion.Kind != "delegation_completed" {
		return errors.New("delegation: invalid complete result identity or text")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin exact delegation: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup after commit or failure
	if err := saveDelegationView(tx, id, compact, readable); err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(exact))
	result, err := tx.Exec(`INSERT INTO delegation_exact_views_v1(message_id,session_id,parent_execution_id,child_execution_id,view,digest) SELECT m.id,m.session_id,m.execution_id,e.id,?,? FROM messages m JOIN executions e ON e.id=? AND e.session_id=m.session_id AND e.parent_id=m.execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND substr(COALESCE(m.tool_name,''),1,9)='delegate_' AND m.content=? AND COALESCE(m.tool_call_id,'')!='' AND CASE WHEN json_valid(?) THEN json_extract(?,'$.delegation.call_id')=m.tool_call_id AND json_extract(?,'$.delegation.execution_id')=e.id ELSE 0 END AND EXISTS(SELECT 1 FROM timeline_events started WHERE started.session_id=m.session_id AND started.execution_id=e.id AND started.kind='delegation_started' AND CASE WHEN json_valid(started.payload) THEN json_extract(started.payload,'$.delegation.call_id')=m.tool_call_id AND json_extract(started.payload,'$.delegation.execution_id')=e.id ELSE 0 END)`, exact, hex.EncodeToString(digest[:]), childID, id, sessionID, parentID, exact, completion.Payload, completion.Payload, completion.Payload)
	if err != nil {
		return fmt.Errorf("store: save exact delegation: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return errors.New("delegation: complete result does not match its recorded child and tool occurrence")
	}
	if err := appendEvent(tx, completion); err != nil {
		return err
	}
	if err := saveExactDelegationLifecycle(tx, id, sessionID, childID, completion); err != nil {
		return err
	}
	compactDigest := sha256.Sum256([]byte(compact))
	if _, err := tx.Exec(`INSERT INTO delegation_exact_compact_guard_v1(message_id,digest) VALUES(?,?)`, id, hex.EncodeToString(compactDigest[:])); err != nil {
		return fmt.Errorf("store: save compact handoff identity: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO delegation_exact_presence_v1(message_id,session_id,parent_execution_id,child_execution_id,call_id) SELECT m.id,m.session_id,m.execution_id,?,m.tool_call_id FROM messages m WHERE m.id=? AND m.session_id=? AND m.execution_id=?`, childID, id, sessionID, parentID); err != nil {
		return fmt.Errorf("store: save exact handoff marker: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO delegation_tool_identity_v1(message_id,tool_name) SELECT id,tool_name FROM messages WHERE id=? AND session_id=? AND execution_id=?`, id, sessionID, parentID); err != nil {
		return fmt.Errorf("store: save delegation tool identity: %w", err)
	}
	if manifest != nil {
		if err := saveHandoffEvidenceManifest(tx, id, sessionID, *manifest); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit exact delegation: %w", err)
	}
	return nil
}
