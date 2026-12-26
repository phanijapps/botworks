package store

import (
	"context"
	"database/sql"
	"errors"
)

const goalSubmissionSchema = `
CREATE TABLE IF NOT EXISTS goal_submissions (
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    submission_id TEXT NOT NULL,
    input_digest TEXT NOT NULL,
    run_id TEXT NOT NULL UNIQUE,
    daemon_id TEXT,
    status TEXT NOT NULL DEFAULT 'running',
    error TEXT,
    result_message_id TEXT,
    PRIMARY KEY(session_id, submission_id)
);
CREATE TABLE IF NOT EXISTS goal_admission_evidence (
    session_id TEXT NOT NULL,
    submission_id TEXT NOT NULL,
    run_id TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'running',
    PRIMARY KEY(session_id, submission_id)
);
CREATE TRIGGER IF NOT EXISTS preserve_goal_admission_outcome BEFORE DELETE ON goal_submissions
BEGIN
    UPDATE goal_admission_evidence SET status = OLD.status WHERE run_id = OLD.run_id;
END;`

type goalSubmissionKey struct{}

// GoalSubmissionInput binds the transport's receipt to a goal admission.
type GoalSubmissionInput struct {
	ID     string
	Digest string
	// Guard optionally serializes a final authority check with admission.
	Guard func(commit func() error) error
	// RetainEvidence keeps only the run identity until the caller reconciles it.
	RetainEvidence bool
}

// WithGoalSubmission marks a goal whose admission needs a durable receipt.
func WithGoalSubmission(ctx context.Context, input GoalSubmissionInput) context.Context {
	return context.WithValue(ctx, goalSubmissionKey{}, input)
}

// HasGoalSubmission reports whether admission owns a recoverable receipt.
func HasGoalSubmission(ctx context.Context) bool {
	_, ok := ctx.Value(goalSubmissionKey{}).(GoalSubmissionInput)
	return ok
}

// HasGuardedGoalSubmission reports whether a goal still needs authorization at admission.
func HasGuardedGoalSubmission(ctx context.Context) bool {
	input, _ := ctx.Value(goalSubmissionKey{}).(GoalSubmissionInput)
	return input.Guard != nil
}

// GoalSubmission records one attempt even after the session root is reused.
type GoalSubmission struct {
	RunID           string
	Digest          string
	Status          string
	Error           string
	ResultMessageID string
	ResultText      string
}

// AdmitGoalRoot opens the root and any receipt together before model execution.
func (s *Store) AdmitGoalRoot(ctx context.Context, sessionID, runID string, excludeDistillation bool) (_ string, err error) {
	input := ctx.Value(goalSubmissionKey{}).(GoalSubmissionInput)
	if input.Guard == nil {
		return s.admitGoalRoot(ctx, input, sessionID, runID, excludeDistillation)
	}
	var root string
	err = input.Guard(func() error {
		root, err = s.admitGoalRoot(ctx, input, sessionID, runID, excludeDistillation)
		return err
	})
	return root, err
}

func (s *Store) admitGoalRoot(ctx context.Context, input GoalSubmissionInput, sessionID, runID string, excludeDistillation bool) (_ string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer rollbackGoalTransaction(tx, &err)
	if err := interruptEarlierSubmission(tx, sessionID); err != nil {
		return "", err
	}
	root, err := ensureRootExecution(tx, sessionID)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO goal_submissions
		(session_id, submission_id, input_digest, run_id, daemon_id) VALUES (?, ?, ?, ?, ?)`,
		sessionID, input.ID, input.Digest, runID, daemonIDOrNull())
	if err != nil {
		return "", err
	}
	if input.RetainEvidence {
		if _, err := tx.ExecContext(ctx, `INSERT INTO goal_admission_evidence
			(session_id, submission_id, run_id) VALUES (?, ?, ?)`, sessionID, input.ID, runID); err != nil {
			return "", err
		}
	}
	if excludeDistillation {
		if err := excludeSessionFromDistillation(tx, sessionID); err != nil {
			return "", err
		}
	}
	return root, tx.Commit()
}

// ReadGoalSubmission returns the durable disposition for a client submission.
func (s *Store) ReadGoalSubmission(sessionID, submissionID string) (*GoalSubmission, error) {
	var row GoalSubmission
	err := s.db.QueryRow(`SELECT g.run_id, g.input_digest, g.status, COALESCE(g.error, ''),
		COALESCE(m.id, ''), COALESCE(m.content, '')
		FROM goal_submissions g LEFT JOIN messages m ON m.id = g.result_message_id
		WHERE g.session_id = ? AND g.submission_id = ?`, sessionID, submissionID).
		Scan(&row.RunID, &row.Digest, &row.Status, &row.Error, &row.ResultMessageID, &row.ResultText)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &row, err
}

// AppendSubmissionAnswer binds the persisted message to this attempt before other runs can reuse the root.
func (s *Store) AppendSubmissionAnswer(runID string, message Message) (_ Message, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Message{}, err
	}
	defer rollbackGoalTransaction(tx, &err)
	row, err := appendMessage(tx, message)
	if err != nil {
		return Message{}, err
	}
	if err := setSubmissionAnswer(tx, runID, row); err != nil {
		return Message{}, err
	}
	return row, tx.Commit()
}

func setSubmissionAnswer(tx *sql.Tx, runID string, message Message) error {
	_, err := tx.Exec(`UPDATE goal_submissions SET result_message_id = ? WHERE run_id = ? AND session_id = ? AND status = 'running'`,
		message.ID, runID, message.SessionID)
	return err
}

// FinishSubmittedExecution updates the execution and its receipt in one transaction.
func (s *Store) FinishSubmittedExecution(ctx context.Context, execID, runID, status, failure string, tokensIn, tokensOut int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackGoalTransaction(tx, &err)
	if err := finishExecution(tx, execID, status, failure, tokensIn, tokensOut); err != nil {
		return err
	}
	if err := finishGoalSubmission(tx, runID, status, failure); err != nil {
		return err
	}
	return tx.Commit()
}

func rollbackGoalTransaction(tx *sql.Tx, outcome *error) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		*outcome = errors.Join(*outcome, err)
	}
}

func finishGoalSubmission(tx *sql.Tx, runID, status, failure string) error {
	_, err := tx.Exec(`UPDATE goal_submissions SET status = ?, error = NULLIF(?, '') WHERE run_id = ? AND status = 'running'`, status, failure, runID)
	return err
}

func reconcileGoalSubmissions(tx *sql.Tx) error {
	_, err := tx.Exec(`UPDATE goal_submissions SET status = 'interrupted', error = 'daemon restarted before the run settled'
		WHERE status = 'running' AND COALESCE(daemon_id, '') <> ?`, string(daemonID))
	return err
}

// InterruptEarlierGoalSubmission closes any missing terminal write before a legacy goal reopens the root.
func (s *Store) InterruptEarlierGoalSubmission(sessionID string) error {
	return interruptEarlierSubmission(s.db, sessionID)
}

func interruptEarlierSubmission(db schemaExecutor, sessionID string) error {
	_, err := db.Exec(`UPDATE goal_submissions SET status = 'interrupted', error = 'run ended without recording its outcome'
		WHERE session_id = ? AND status = 'running'`, sessionID)
	return err
}
