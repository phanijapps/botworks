package store

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"unicode/utf8"
)

const reviewInstructionMaxBytes = 256 * 1024
const reviewInstructionMaxRows = 128

// ReviewInstruction identifies an exact user message in chronological order.
type ReviewInstruction struct {
	ID      string `json:"id"`
	Seq     int64  `json:"seq"`
	Text    string `json:"text"`
	Current bool   `json:"current_goal,omitempty"`
}

// ReviewInstructions is a snapshot, not proof that pending steering was
// delivered or that the reviewer is authorized to use historical sources.
type ReviewInstructions struct {
	OriginalGoal string              `json:"original_goal"`
	Messages     []ReviewInstruction `json:"messages"`
	Steering     []ReviewSteering    `json:"steering,omitempty"`
}

// CaptureReviewInstructions reads the durable original and all root user
// messages and recorded steering in one snapshot. Callers must still account
// for in-memory steering and revalidate the snapshot at admission.
func (s *Store) CaptureReviewInstructions(ctx context.Context, sessionID, rootID, attemptID string) (ReviewInstructions, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReviewInstructions{}, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read-only cleanup
	snapshot, err := readReviewInstructions(ctx, tx, sessionID, rootID, attemptID)
	if err != nil {
		return ReviewInstructions{}, err
	}
	if err := tx.Commit(); err != nil {
		return ReviewInstructions{}, err
	}
	return snapshot, nil
}

func readReviewInstructions(ctx context.Context, db reviewQueryer, sessionID, rootID, attemptID string) (ReviewInstructions, error) {
	var out ReviewInstructions
	var original sql.NullString
	var goalID string
	var start int64
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(r.goal AS BLOB))<=? THEN r.goal END, CASE WHEN length(CAST(a.goal_message_id AS BLOB))<=512 THEN a.goal_message_id ELSE '' END, a.start_seq FROM goal_attempts a JOIN research_intents r ON r.session_id=a.session_id AND r.analysis_availability!='ambiguous' JOIN executions x ON x.id=a.execution_id AND x.session_id=a.session_id AND x.parent_id IS NULL AND x.delegation='root' WHERE a.id=? AND a.session_id=? AND a.execution_id=? AND a.status='running' AND a.end_seq IS NULL AND a.rowid=(SELECT MAX(rowid) FROM goal_attempts WHERE session_id=?)`, reviewInstructionMaxBytes, attemptID, sessionID, rootID, sessionID).Scan(&original, &goalID, &start)
	if err != nil || !original.Valid || original.String == "" || !utf8.ValidString(original.String) || goalID == "" || start <= 0 {
		return out, ErrIncompleteGoalEvidence
	}
	out.OriginalGoal = original.String
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(id AS BLOB))<=512 THEN id ELSE '' END, seq, CASE WHEN length(CAST(content AS BLOB))<=? THEN content END FROM messages WHERE session_id=? AND execution_id=? AND role='user' ORDER BY seq LIMIT ?`, reviewInstructionMaxBytes, sessionID, rootID, reviewInstructionMaxRows+1)
	if err != nil {
		return ReviewInstructions{}, fmt.Errorf("goal evidence: read instructions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	bytes := len(out.OriginalGoal)
	current := false
	for rows.Next() {
		var item ReviewInstruction
		var content sql.NullString
		if err := rows.Scan(&item.ID, &item.Seq, &content); err != nil {
			return ReviewInstructions{}, err
		}
		if len(out.Messages) >= reviewInstructionMaxRows || item.ID == "" || !content.Valid || !utf8.ValidString(content.String) || len(content.String) > reviewInstructionMaxBytes-bytes {
			return ReviewInstructions{}, ErrIncompleteGoalEvidence
		}
		item.Text = content.String
		item.Current = item.ID == goalID && item.Seq == start
		current = current || item.Current
		bytes += len(item.Text)
		out.Messages = append(out.Messages, item)
	}
	if err := rows.Err(); err != nil {
		return ReviewInstructions{}, err
	}
	if !current {
		return ReviewInstructions{}, ErrIncompleteGoalEvidence
	}
	if err := rows.Close(); err != nil {
		return ReviewInstructions{}, err
	}
	out.Steering, err = readReviewSteering(ctx, db, sessionID, rootID, out.Messages, reviewInstructionMaxBytes-bytes)
	if err != nil {
		return ReviewInstructions{}, err
	}
	return out, nil
}

func validateReviewInstructionSnapshot(ctx context.Context, db reviewQueryer, sessionID, rootID, attemptID string, expected ReviewInstructions) error {
	current, err := readReviewInstructions(ctx, db, sessionID, rootID, attemptID)
	if err != nil || !reflect.DeepEqual(current, expected) {
		return ErrIncompleteGoalEvidence
	}
	return nil
}
