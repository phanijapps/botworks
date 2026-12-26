package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
)

// ExactDelegationReference identifies a saved complete write-up and its
// compact approved receipt. It does not authorize any underlying source.
type ExactDelegationReference struct {
	MessageID, SessionID, ParentID, ChildID, CallID, ToolName string
	Bytes                                                     int64
	Digest, CompactDigest                                     string
	StartID, CompletionID                                     string
	StartRow, CompletionRow                                   int64
	StartDigest, CompletionDigest                             string
}

// SnapshotExactDelegation reads a complete approved write-up and its identity.
// Callers must separately authorize its source closure and recipients and
// recheck this identity under the model admission lease before dispatch.
func (s *Store) SnapshotExactDelegation(ctx context.Context, sessionID, parentID, messageID string) (ExactDelegationReference, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ExactDelegationReference{}, "", err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	ref, body, err := readExactDelegation(ctx, tx, sessionID, parentID, messageID)
	if err != nil {
		return ExactDelegationReference{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return ExactDelegationReference{}, "", err
	}
	return ref, body, nil
}

// SnapshotExactDelegationIfPresent distinguishes old compact-only receipts
// from present exact receipts. A marker survives deletion of the projection,
// so an incomplete marked receipt is an error. Absence of all records still
// does not prove that a receipt is genuinely legacy or authorize its sources.
func (s *Store) SnapshotExactDelegationIfPresent(ctx context.Context, sessionID, parentID, messageID string) (ExactDelegationReference, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ExactDelegationReference{}, false, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	var present bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delegation_exact_views_v1 WHERE message_id=? UNION ALL SELECT 1 FROM delegation_exact_lifecycle_v1 WHERE message_id=? UNION ALL SELECT 1 FROM delegation_exact_presence_v1 WHERE message_id=? UNION ALL SELECT 1 FROM delegation_evidence_presence_v1 WHERE message_id=? UNION ALL SELECT 1 FROM delegation_round_manifest_v1 WHERE message_id=? UNION ALL SELECT 1 FROM delegation_tool_identity_v1 WHERE message_id=?)`, messageID, messageID, messageID, messageID, messageID, messageID).Scan(&present)
	if err != nil || !present {
		return ExactDelegationReference{}, false, err
	}
	ref, _, err := readExactDelegation(ctx, tx, sessionID, parentID, messageID)
	if err != nil {
		return ExactDelegationReference{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return ExactDelegationReference{}, false, err
	}
	return ref, true, nil
}

func readExactDelegation(ctx context.Context, db queryer, sessionID, parentID, messageID string) (ExactDelegationReference, string, error) {
	var ref ExactDelegationReference
	var full, compact sql.NullString
	var valid bool
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(x.child_execution_id AS BLOB))<=512 THEN x.child_execution_id ELSE '' END,CASE WHEN length(CAST(COALESCE(m.tool_call_id,'') AS BLOB))<=512 THEN COALESCE(m.tool_call_id,'') ELSE '' END,length(CAST(x.view AS BLOB)),CASE WHEN length(CAST(x.digest AS BLOB))=64 THEN x.digest ELSE '' END,CASE WHEN length(CAST(x.view AS BLOB))<=? THEN x.view END,CASE WHEN length(CAST(v.view AS BLOB))<=16384 THEN v.view END,CASE WHEN e.id IS NOT NULL AND m.content=x.view AND EXISTS(SELECT 1 FROM timeline_events started WHERE started.session_id=x.session_id AND started.execution_id=e.id AND started.kind='delegation_started' AND CASE WHEN json_valid(started.payload) THEN json_extract(started.payload,'$.delegation.call_id')=m.tool_call_id AND json_extract(started.payload,'$.delegation.execution_id')=e.id ELSE 0 END) AND EXISTS(SELECT 1 FROM timeline_events completed WHERE completed.session_id=x.session_id AND completed.execution_id=e.id AND completed.kind='delegation_completed' AND CASE WHEN json_valid(completed.payload) THEN json_extract(completed.payload,'$.delegation.call_id')=m.tool_call_id AND json_extract(completed.payload,'$.delegation.execution_id')=e.id ELSE 0 END) THEN 1 ELSE 0 END FROM delegation_exact_views_v1 x JOIN delegation_result_views v ON v.message_id=x.message_id JOIN messages m ON m.id=x.message_id AND m.session_id=x.session_id AND m.execution_id=x.parent_execution_id AND m.role='tool' AND substr(COALESCE(m.tool_name,''),1,9)='delegate_' LEFT JOIN executions e ON e.id=x.child_execution_id AND e.session_id=x.session_id AND e.parent_id=x.parent_execution_id WHERE x.message_id=? AND x.session_id=? AND x.parent_execution_id=?`, delegationExactMaxBytes, messageID, sessionID, parentID).Scan(&ref.ChildID, &ref.CallID, &ref.Bytes, &ref.Digest, &full, &compact, &valid)
	if err != nil || !valid || !full.Valid || !compact.Valid || ref.ChildID == "" || ref.CallID == "" || ref.Bytes < 0 || ref.Bytes > delegationExactMaxBytes || !utf8.ValidString(full.String) || !utf8.ValidString(compact.String) {
		return ExactDelegationReference{}, "", errors.New("delegation: exact approved result unavailable or changed")
	}
	actual := sha256.Sum256([]byte(full.String))
	if ref.Digest != hex.EncodeToString(actual[:]) {
		return ExactDelegationReference{}, "", errors.New("delegation: exact approved result changed")
	}
	compactHash := sha256.Sum256([]byte(compact.String))
	ref.MessageID, ref.SessionID, ref.ParentID = messageID, sessionID, parentID
	if err := db.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(COALESCE(tool_name,'') AS BLOB))<=256 THEN COALESCE(tool_name,'') ELSE '' END FROM messages WHERE id=? AND session_id=? AND execution_id=?`, messageID, sessionID, parentID).Scan(&ref.ToolName); err != nil || !strings.HasPrefix(ref.ToolName, "delegate_") {
		return ExactDelegationReference{}, "", errors.New("delegation: original tool identity unavailable")
	}
	var savedTool string
	if err := db.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(tool_name AS BLOB))<=256 THEN tool_name ELSE '' END FROM delegation_tool_identity_v1 WHERE message_id=?`, messageID).Scan(&savedTool); err != nil || savedTool != ref.ToolName {
		return ExactDelegationReference{}, "", errors.New("delegation: original tool identity changed")
	}
	var marked bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delegation_exact_presence_v1 WHERE message_id=? AND session_id=? AND parent_execution_id=? AND child_execution_id=? AND call_id=?)`, ref.MessageID, ref.SessionID, ref.ParentID, ref.ChildID, ref.CallID).Scan(&marked); err != nil || !marked {
		return ExactDelegationReference{}, "", errors.New("delegation: exact handoff marker unavailable or changed")
	}
	ref.CompactDigest = hex.EncodeToString(compactHash[:])
	var approvedCompactDigest string
	if err := db.QueryRowContext(ctx, `SELECT digest FROM delegation_exact_compact_guard_v1 WHERE message_id=? AND length(CAST(digest AS BLOB))=64`, messageID).Scan(&approvedCompactDigest); err != nil || approvedCompactDigest != ref.CompactDigest {
		return ExactDelegationReference{}, "", errors.New("delegation: approved compact handoff unavailable or changed")
	}
	if err := readExactDelegationLifecycle(ctx, db, &ref); err != nil {
		return ExactDelegationReference{}, "", err
	}
	return ref, full.String, nil
}

func validateExactDelegation(ctx context.Context, db queryer, expected ExactDelegationReference) error {
	actual, _, err := readExactDelegation(ctx, db, expected.SessionID, expected.ParentID, expected.MessageID)
	if err != nil || actual != expected {
		return errors.New("delegation: exact approved result changed before admission")
	}
	return nil
}
