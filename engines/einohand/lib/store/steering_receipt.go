package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"zbot/zh/domain"
)

const steeringReceiptSQL = `
CREATE TABLE IF NOT EXISTS steering_receipt_counters_v1 (
 session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
 count INTEGER NOT NULL CHECK(count >= 0)
);
CREATE TABLE IF NOT EXISTS steering_receipts_v1 (
 submission_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 ordinal INTEGER NOT NULL,
 anchor_seq INTEGER NOT NULL,
 anchor_id TEXT NOT NULL DEFAULT '',
 attempt_id TEXT NOT NULL,
 event_rowid INTEGER NOT NULL,
 payload_digest TEXT NOT NULL,
 UNIQUE(session_id, ordinal)
);
CREATE INDEX IF NOT EXISTS idx_steering_receipts_session ON steering_receipts_v1(session_id, ordinal);
CREATE TABLE IF NOT EXISTS steering_outcome_receipts_v1 (
 submission_id TEXT PRIMARY KEY REFERENCES steering_receipts_v1(submission_id) ON DELETE CASCADE,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 event_id TEXT NOT NULL UNIQUE,
 event_rowid INTEGER NOT NULL,
 status TEXT NOT NULL,
 payload_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_steering_outcome_session ON steering_outcome_receipts_v1(session_id);`

func migrateSteeringReceiptAnchor(db *sql.DB) error {
	cols, err := tableColumns(db, "steering_receipts_v1")
	if err != nil {
		return err
	}
	if cols["anchor_id"] {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE steering_receipts_v1 ADD COLUMN anchor_id TEXT NOT NULL DEFAULT ''`)
	return err
}

// AppendQueuedSteering records acceptance and its independent receipt together.
// The receipt's sequence anchor is the last message already durable when the
// event is inserted. An empty attempt ID means the run was not yet anchored.
func (s *Store) AppendQueuedSteering(ctx context.Context, event Event, attemptID string) error {
	send := AttachmentSendFrom(ctx)
	var payload domain.TimelineEvent
	if event.ID == "" || len(event.ID) > 512 || event.SessionID == "" || event.ExecutionID == "" || !utf8.ValidString(event.Payload) || json.Unmarshal([]byte(event.Payload), &payload) != nil || payload.ID != event.ID || payload.SessionID != event.SessionID || payload.ExecutionID != event.ExecutionID || payload.Steering == nil || payload.Steering.SubmissionID != event.ID || payload.Steering.Status != "queued" || (payload.Steering.Text == "" && send.ID == "") || payload.Steering.HasAttachments != (send.ID != "") {
		return fmt.Errorf("store: invalid queued steering")
	}
	if event.CreatedAt == "" {
		event.CreatedAt = now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback on failure
	result, err := tx.ExecContext(ctx, `INSERT INTO timeline_events(id,session_id,execution_id,parent_id,kind,payload,created_at) SELECT ?,?,?,?,?,?,? FROM executions x WHERE x.id=? AND x.session_id=? AND x.parent_id IS NULL AND x.delegation='root' AND (?='' OR EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=? AND a.session_id=x.session_id AND a.execution_id=x.id AND a.status='running' AND a.end_seq IS NULL))`, event.ID, event.SessionID, event.ExecutionID, nullStr(event.ParentID), event.Kind, event.Payload, event.CreatedAt, event.ExecutionID, event.SessionID, attemptID, attemptID)
	if err != nil {
		return fmt.Errorf("store: record queued steering: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return fmt.Errorf("store: steering run identity unavailable")
	}
	rowID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO steering_receipt_counters_v1(session_id,count) VALUES(?,1) ON CONFLICT(session_id) DO UPDATE SET count=count+1`, event.SessionID); err != nil {
		return fmt.Errorf("store: count steering receipt: %w", err)
	}
	digest := sha256.Sum256([]byte(event.Payload))
	_, err = tx.ExecContext(ctx, `INSERT INTO steering_receipts_v1(submission_id,session_id,execution_id,ordinal,anchor_seq,anchor_id,attempt_id,event_rowid,payload_digest) SELECT ?,?,?,c.count,COALESCE((SELECT MAX(seq) FROM messages WHERE session_id=?),0),COALESCE((SELECT id FROM messages WHERE session_id=? ORDER BY seq DESC LIMIT 1),''),?,?,? FROM steering_receipt_counters_v1 c WHERE c.session_id=?`, event.ID, event.SessionID, event.ExecutionID, event.SessionID, event.SessionID, attemptID, rowID, hex.EncodeToString(digest[:]), event.SessionID)
	if err != nil {
		return fmt.Errorf("store: save steering receipt: %w", err)
	}
	if send.ID != "" {
		if _, err := claimAttachmentSubmission(ctx, tx, event.SessionID, send, event.ID, true); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit queued steering: %w", err)
	}
	return nil
}
