package store

import (
	"context"
	"database/sql"
	"errors"
)

// GoalAdmissionEvidence reads the admission identity and outcome even if the session was deleted.
func (s *Store) GoalAdmissionEvidence(ctx context.Context, session, submission string) (*GoalSubmission, error) {
	var row GoalSubmission
	err := s.db.QueryRowContext(ctx, `SELECT run_id, status FROM goal_admission_evidence
		WHERE session_id = ? AND submission_id = ?`, session, submission).Scan(&row.RunID, &row.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &row, err
}

// ForgetGoalAdmissionEvidence releases reconciled identity evidence.
func (s *Store) ForgetGoalAdmissionEvidence(ctx context.Context, session, submission string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM goal_admission_evidence
		WHERE session_id = ? AND submission_id = ?`, session, submission)
	return err
}

// InterruptIdleGoalSubmission repairs a terminal write that never reached the
// store. The caller must own the session lease and verify the receipt is running.
func (s *Store) InterruptIdleGoalSubmission(ctx context.Context, session, run string) error {
	return s.FinishSubmittedExecution(ctx, "exec-root-"+session, run, "interrupted", "run ended without recording its outcome", 0, 0)
}
