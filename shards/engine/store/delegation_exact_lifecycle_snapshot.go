package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
)

func readExactDelegationLifecycle(ctx context.Context, db queryer, ref *ExactDelegationReference) error {
	var startPayload, completionPayload sql.NullString
	var actualStart, actualCompletion sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(l.start_id AS BLOB))<=512 THEN l.start_id ELSE '' END,l.start_rowid,CASE WHEN length(CAST(l.start_digest AS BLOB))=64 THEN l.start_digest ELSE '' END,CASE WHEN length(CAST(l.completion_id AS BLOB))<=512 THEN l.completion_id ELSE '' END,l.completion_rowid,CASE WHEN length(CAST(l.completion_digest AS BLOB))=64 THEN l.completion_digest ELSE '' END,s.rowid,CASE WHEN length(CAST(s.payload AS BLOB))<=? THEN s.payload END,c.rowid,CASE WHEN length(CAST(c.payload AS BLOB))<=? THEN c.payload END FROM delegation_exact_lifecycle_v1 l LEFT JOIN timeline_events s ON s.id=l.start_id AND s.session_id=? AND s.execution_id=? AND s.kind='delegation_started' LEFT JOIN timeline_events c ON c.id=l.completion_id AND c.session_id=? AND c.execution_id=? AND c.kind='delegation_completed' WHERE l.message_id=?`, delegationLifecycleMaxBytes, delegationLifecycleMaxBytes, ref.SessionID, ref.ChildID, ref.SessionID, ref.ChildID, ref.MessageID).Scan(&ref.StartID, &ref.StartRow, &ref.StartDigest, &ref.CompletionID, &ref.CompletionRow, &ref.CompletionDigest, &actualStart, &startPayload, &actualCompletion, &completionPayload)
	if err != nil || ref.StartID == "" || ref.CompletionID == "" || !actualStart.Valid || !actualCompletion.Valid || actualStart.Int64 != ref.StartRow || actualCompletion.Int64 != ref.CompletionRow || ref.CompletionRow <= ref.StartRow || !startPayload.Valid || !completionPayload.Valid {
		return errors.New("delegation: approved lifecycle unavailable or changed")
	}
	startHash, completionHash := sha256.Sum256([]byte(startPayload.String)), sha256.Sum256([]byte(completionPayload.String))
	if ref.StartDigest != hex.EncodeToString(startHash[:]) || ref.CompletionDigest != hex.EncodeToString(completionHash[:]) {
		return errors.New("delegation: approved lifecycle changed")
	}
	return nil
}
