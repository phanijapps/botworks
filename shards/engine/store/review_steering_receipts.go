package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
)

type reviewSteeringReceipt struct {
	ordinal, anchor, row int64
	attempt              string
	proven               bool
}

// readReviewSteeringReceipts verifies independent queued-event tombstones and
// counter continuity. Legacy events can lack receipts and remain unproven.
func readReviewSteeringReceipts(ctx context.Context, db reviewQueryer, sessionID, rootID string) (map[string]reviewSteeringReceipt, error) {
	var count int64
	err := db.QueryRowContext(ctx, `SELECT count FROM steering_receipt_counters_v1 WHERE session_id=?`, sessionID).Scan(&count)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if count < 0 || count > reviewInstructionMaxRows {
		return nil, ErrIncompleteGoalEvidence
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(r.submission_id AS BLOB))<=512 THEN r.submission_id ELSE '' END, CASE WHEN length(CAST(r.execution_id AS BLOB))<=512 THEN r.execution_id ELSE '' END, r.ordinal, r.anchor_seq, CASE WHEN length(CAST(r.attempt_id AS BLOB))<=512 THEN r.attempt_id ELSE '' END, r.event_rowid, CASE WHEN length(CAST(r.payload_digest AS BLOB))=64 THEN r.payload_digest ELSE '' END, e.rowid, CASE WHEN length(CAST(e.payload AS BLOB))<=? THEN e.payload END, CASE WHEN r.attempt_id='' OR r.anchor_id='' THEN 0 WHEN EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=r.attempt_id AND a.session_id=r.session_id AND a.execution_id=r.execution_id AND a.start_seq<=r.anchor_seq) AND EXISTS(SELECT 1 FROM messages m WHERE m.session_id=r.session_id AND m.seq=r.anchor_seq AND m.id=r.anchor_id) THEN 1 ELSE -1 END FROM steering_receipts_v1 r LEFT JOIN timeline_events e ON e.id=r.submission_id AND e.session_id=r.session_id AND e.execution_id=r.execution_id WHERE r.session_id=? ORDER BY r.ordinal LIMIT ?`, reviewInstructionMaxBytes, sessionID, reviewInstructionMaxRows+1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]reviewSteeringReceipt)
	var previousAnchor, previousRow int64
	for rows.Next() {
		var id, execution, attempt, digest string
		var ordinal, anchor, eventRow, proof int64
		var actualRow sql.NullInt64
		var payload sql.NullString
		if err := rows.Scan(&id, &execution, &ordinal, &anchor, &attempt, &eventRow, &digest, &actualRow, &payload, &proof); err != nil {
			return nil, err
		}
		if len(out) >= reviewInstructionMaxRows || id == "" || execution != rootID || ordinal != int64(len(out)+1) || anchor < previousAnchor || eventRow <= previousRow || !actualRow.Valid || eventRow != actualRow.Int64 || !payload.Valid || proof < 0 || (proof == 1 && attempt == "") {
			return nil, ErrIncompleteGoalEvidence
		}
		hash := sha256.Sum256([]byte(payload.String))
		if digest != hex.EncodeToString(hash[:]) {
			return nil, ErrIncompleteGoalEvidence
		}
		out[id] = reviewSteeringReceipt{ordinal: ordinal, anchor: anchor, row: eventRow, attempt: attempt, proven: proof == 1}
		previousAnchor, previousRow = anchor, eventRow
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if int64(len(out)) != count {
		return nil, ErrIncompleteGoalEvidence
	}
	return out, nil
}
