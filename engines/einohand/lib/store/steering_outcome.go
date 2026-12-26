package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"zbot/zh/domain"
)

// AppendSteeringOutcome binds a terminal observation to the accepted
// submission and commits its event and independent receipt atomically.
func (s *Store) AppendSteeringOutcome(ctx context.Context, event Event) error {
	var payload domain.TimelineEvent
	if event.ID == "" || len(event.ID) > 512 || event.SessionID == "" || event.ExecutionID == "" || !utf8.ValidString(event.Payload) || json.Unmarshal([]byte(event.Payload), &payload) != nil || payload.ID != event.ID || payload.SessionID != event.SessionID || payload.ExecutionID != event.ExecutionID || payload.Steering == nil || payload.Steering.SubmissionID == "" || len(payload.Steering.SubmissionID) > 512 || payload.Steering.Text != "" || (payload.Steering.Status != "dispatched" && payload.Steering.Status != "confirmed" && payload.Steering.Status != "undelivered" && payload.Steering.Status != "unknown" && payload.Steering.Status != "withdrawn") {
		return fmt.Errorf("store: invalid steering outcome")
	}
	if event.CreatedAt == "" {
		event.CreatedAt = now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback on failure
	result, err := tx.ExecContext(ctx, `INSERT INTO timeline_events(id,session_id,execution_id,parent_id,kind,payload,created_at) SELECT ?,?,?,?,?,?,? FROM steering_receipts_v1 r WHERE r.submission_id=? AND r.session_id=? AND r.execution_id=?`, event.ID, event.SessionID, event.ExecutionID, nullStr(event.ParentID), event.Kind, event.Payload, event.CreatedAt, payload.Steering.SubmissionID, event.SessionID, event.ExecutionID)
	if err != nil {
		return fmt.Errorf("store: record steering outcome: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return fmt.Errorf("store: steering submission unavailable")
	}
	rowID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(event.Payload))
	// A submission now has a lifecycle (dispatched, then confirmed or
	// unknown), so the receipt tracks the LATEST outcome: the terminal
	// observation keeps an independent, digest-anchored record, while the
	// in-flight record is proven by its transcript row and text. Once a
	// terminal outcome exists the in-flight record is informational — its
	// removal no longer fails the review closed, because the terminal event
	// itself stays anchored.
	_, err = tx.ExecContext(ctx, `INSERT INTO steering_outcome_receipts_v1(submission_id,session_id,execution_id,event_id,event_rowid,status,payload_digest) VALUES(?,?,?,?,?,?,?) ON CONFLICT(submission_id) DO UPDATE SET event_id=excluded.event_id, event_rowid=excluded.event_rowid, status=excluded.status, payload_digest=excluded.payload_digest`, payload.Steering.SubmissionID, event.SessionID, event.ExecutionID, event.ID, rowID, payload.Steering.Status, hex.EncodeToString(digest[:]))
	if err != nil {
		return fmt.Errorf("store: save steering outcome receipt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit steering outcome: %w", err)
	}
	return nil
}
