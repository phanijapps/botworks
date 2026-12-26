package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"
)

type reviewQueryer interface {
	queryer
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// validateReviewInstructions refuses an early verdict until the reviewer can
// consume the complete original, follow-up and steering context.
func validateReviewInstructions(ctx context.Context, db queryer, sessionID, rootID, attemptID string) error {
	var total, current int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(CASE WHEN m.id=a.goal_message_id AND m.seq=a.start_seq AND r.goal=m.content THEN 1 ELSE 0 END),0) FROM goal_attempts a JOIN research_intents r ON r.session_id=a.session_id AND r.analysis_availability!='ambiguous' JOIN messages m ON m.session_id=a.session_id AND m.execution_id=a.execution_id AND m.role='user' WHERE a.id=? AND a.session_id=? AND a.execution_id=? AND a.status='running'`, attemptID, sessionID, rootID).Scan(&total, &current)
	if err != nil || total != 1 || current != 1 {
		return ErrIncompleteGoalEvidence
	}
	return nil
}

// validateReviewSources checks the active attempt, exact host fetch receipts,
// freshness, and exhaustive root tool-result coverage inside one lease.
func validateReviewSources(ctx context.Context, db reviewQueryer, sessionID, rootID, attemptID string, evidence []SynthesisEvidence) error {
	if sessionID == "" || rootID == "" || attemptID == "" || len(evidence) == 0 || len(evidence) > 32 {
		return ErrIncompleteGoalEvidence
	}
	if err := validateReviewInstructions(ctx, db, sessionID, rootID, attemptID); err != nil {
		return err
	}
	var start int64
	err := db.QueryRowContext(ctx, `SELECT start_seq FROM goal_attempts WHERE id=? AND session_id=? AND execution_id=? AND status='running' AND end_seq IS NULL AND rowid=(SELECT MAX(rowid) FROM goal_attempts WHERE session_id=?)`, attemptID, sessionID, rootID, sessionID).Scan(&start)
	if err != nil {
		return ErrIncompleteGoalEvidence
	}
	known := make(map[string]int64, len(evidence))
	for _, item := range evidence {
		r := item.NativeRef
		if r == nil || r.SessionID != sessionID || r.ExecutionID != rootID || r.AttemptID != attemptID || r.MessageID != item.ID || r.Seq <= start || item.Tool != "karta_fetch_url" || known[item.ID] != 0 || r.Bytes != int64(len(item.Text)) || r.Reusable != item.Reusable || r.FetchedAt != item.FetchedAt.UTC().Format(time.RFC3339Nano) {
			return ErrIncompleteGoalEvidence
		}
		digest := sha256.Sum256([]byte(item.Text))
		if hex.EncodeToString(digest[:]) != r.ViewDigest {
			return ErrIncompleteGoalEvidence
		}
		if err := validateNativeFetchReference(ctx, db, *r); err != nil {
			return err
		}
		known[item.ID] = r.Seq
	}
	if err := checkSynthesisFreshness(ctx, evidence); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN length(CAST(id AS BLOB))<=512 THEN id ELSE '' END,seq,CASE WHEN length(CAST(COALESCE(tool_name,'') AS BLOB))<=256 THEN COALESCE(tool_name,'') ELSE '' END FROM messages WHERE session_id=? AND execution_id=? AND role='tool' AND seq>? ORDER BY seq LIMIT 129`, sessionID, rootID, start)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		count++
		var id, tool string
		var seq int64
		if err = rows.Scan(&id, &seq, &tool); err != nil {
			return err
		}
		if count > 128 || id == "" || tool == "" {
			return ErrIncompleteGoalEvidence
		}
		if !goalEvidenceControlTool(tool) && (tool != "karta_fetch_url" || known[id] != seq) {
			return ErrIncompleteGoalEvidence
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return checkSynthesisFreshness(ctx, evidence)
}

// WithEvidenceReviewAdmission holds a short SQLite source lease around the
// immutable provider binding. It never holds the lease during inference.
func (s *Store) WithEvidenceReviewAdmission(ctx context.Context, sessionID, rootID, attemptID string, evidence []SynthesisEvidence, instructions ReviewInstructions, bind func() error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err = conn.ExecContext(ctx, `PRAGMA busy_timeout=1000`); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA busy_timeout=5000`) }() //nolint:errcheck // restore pooled connection
	if _, err = conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`) }() //nolint:errcheck // release lease
	if err = validateReviewSources(ctx, conn, sessionID, rootID, attemptID, evidence); err != nil {
		return err
	}
	if err = validateReviewInstructionSnapshot(ctx, conn, sessionID, rootID, attemptID, instructions); err != nil {
		return err
	}
	if err = bind(); err != nil {
		return err
	}
	return checkSynthesisFreshness(ctx, evidence)
}

// CommitEvidenceReview atomically rechecks the evidence and writes the verdict
// while the supplied ward guard checks policy before the transaction commits.
func (s *Store) CommitEvidenceReview(ctx context.Context, event Event, attemptID string, evidence []SynthesisEvidence, instructions ReviewInstructions, guard func(func() error, func() error) error) error {
	if guard == nil {
		return fmt.Errorf("goal evidence: ward guard unavailable")
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback() //nolint:errcheck // rollback after commit is harmless
		}
	}()
	prepared, committed := false, false
	err := guard(func() error {
		if tx != nil {
			return fmt.Errorf("goal evidence: duplicate prepare")
		}
		var err error
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err = validateReviewSources(ctx, tx, event.SessionID, event.ExecutionID, attemptID, evidence); err != nil {
			return err
		}
		if err = validateReviewInstructionSnapshot(ctx, tx, event.SessionID, event.ExecutionID, attemptID, instructions); err != nil {
			return err
		}
		// Claim the attempt's single verdict in the same transaction; a racing
		// reviewer loses on the primary key and nothing of theirs is written.
		if _, err = tx.ExecContext(ctx, `INSERT INTO goal_attempt_verdicts_v1(attempt_id, event_id, committed_at) VALUES(?, ?, ?)`, attemptID, event.ID, now()); err != nil {
			return fmt.Errorf("goal evidence: a verdict is already committed for this attempt: %w", err)
		}
		if err = appendEvent(tx, event); err != nil {
			return err
		}
		prepared = true
		return nil
	}, func() error {
		if !prepared || committed {
			return fmt.Errorf("goal evidence: verdict not prepared")
		}
		if err := checkSynthesisFreshness(ctx, evidence); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	})
	if err != nil {
		return err
	}
	if !committed {
		return fmt.Errorf("goal evidence: verdict not committed")
	}
	return nil
}
