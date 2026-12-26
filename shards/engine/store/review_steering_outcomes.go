package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
)

type reviewSteeringOutcome struct {
	eventID string
	status  string
}

func readReviewSteeringOutcomes(ctx context.Context, db reviewQueryer, sessionID, rootID string, submissions map[string]reviewSteeringReceipt) (map[string][]reviewSteeringOutcome, error) {
	// One submission may carry several receipts in sequence (dispatched, then
	// confirmed or unknown); keep them in timeline order.
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(o.submission_id AS BLOB))<=512 THEN o.submission_id ELSE '' END, CASE WHEN length(CAST(o.execution_id AS BLOB))<=512 THEN o.execution_id ELSE '' END, CASE WHEN length(CAST(o.event_id AS BLOB))<=512 THEN o.event_id ELSE '' END, o.event_rowid, CASE WHEN length(CAST(o.status AS BLOB))<=32 THEN o.status ELSE '' END, CASE WHEN length(CAST(o.payload_digest AS BLOB))=64 THEN o.payload_digest ELSE '' END, e.rowid, CASE WHEN length(CAST(e.payload AS BLOB))<=? THEN e.payload END FROM steering_outcome_receipts_v1 o LEFT JOIN timeline_events e ON e.id=o.event_id AND e.session_id=o.session_id AND e.execution_id=o.execution_id WHERE o.session_id=? ORDER BY o.event_rowid LIMIT ?`, reviewInstructionMaxBytes, sessionID, reviewInstructionMaxRows*2+1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string][]reviewSteeringOutcome)
	for rows.Next() {
		var id, execution, eventID, status, digest string
		var row int64
		var actualRow sql.NullInt64
		var payload sql.NullString
		if err := rows.Scan(&id, &execution, &eventID, &row, &status, &digest, &actualRow, &payload); err != nil {
			return nil, err
		}
		submission, ok := submissions[id]
		if len(out) >= reviewInstructionMaxRows || !ok || execution != rootID || eventID == "" || row <= submission.row || !actualRow.Valid || actualRow.Int64 != row || !payload.Valid || (status != "dispatched" && status != "confirmed" && status != "undelivered" && status != "unknown") {
			return nil, ErrIncompleteGoalEvidence
		}
		hash := sha256.Sum256([]byte(payload.String))
		if digest != hex.EncodeToString(hash[:]) {
			return nil, ErrIncompleteGoalEvidence
		}
		out[id] = append(out[id], reviewSteeringOutcome{eventID: eventID, status: status})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
