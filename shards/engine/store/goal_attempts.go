package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const goalAttemptSQL = `
CREATE TABLE IF NOT EXISTS goal_attempts (
 id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
 goal_message_id TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
 start_seq INTEGER NOT NULL,
 end_seq INTEGER,
 provider TEXT NOT NULL,
 model TEXT NOT NULL,
 status TEXT NOT NULL,
 created_at TEXT NOT NULL,
 finished_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_goal_attempts_session ON goal_attempts(session_id, created_at);`

const goalAttemptProviderSQL = `CREATE TABLE IF NOT EXISTS goal_attempt_providers (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 fingerprint TEXT NOT NULL,
 local INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS goal_attempt_locality (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 restricted INTEGER NOT NULL CHECK (restricted IN (0, 1))
);`

// goalAttemptVerdictSQL anchors one independent review verdict per goal
// attempt. The claim is written inside the verdict's own transaction, so two
// reviewers racing to commit cannot both land.
const goalAttemptVerdictSQL = `CREATE TABLE IF NOT EXISTS goal_attempt_verdicts_v1 (
 attempt_id TEXT PRIMARY KEY REFERENCES goal_attempts(id) ON DELETE CASCADE,
 event_id TEXT NOT NULL UNIQUE,
 committed_at TEXT NOT NULL
);`

const synthesisAttemptSQL = `CREATE TABLE IF NOT EXISTS synthesis_attempts (
 execution_id TEXT PRIMARY KEY REFERENCES executions(id) ON DELETE CASCADE,
 source_attempt_id TEXT NOT NULL REFERENCES goal_attempts(id) ON DELETE CASCADE
);`

// GoalAttempt identifies one turn even though a session reuses its root execution.
type GoalAttempt struct {
	ID, SessionID, ExecutionID, GoalMessageID, Provider, Model, Status string
	StartSeq, EndSeq                                                   int64
	ProviderFingerprint                                                string
	Local                                                              bool
}

// BeginGoalAttempt records a unique durable boundary before any model call.
func (s *Store) BeginGoalAttempt(sessionID, executionID, goalMessageID, provider, model string, startSeq int64, fingerprint string, local bool) (string, error) {
	id := fmt.Sprintf("attempt-%d", time.Now().UnixNano())
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback is best effort after commit
	_, err = tx.Exec(`INSERT INTO goal_attempts(id, session_id, execution_id, goal_message_id, start_seq, provider, model, status, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, 'running', ?)`, id, sessionID, executionID, goalMessageID, startSeq, provider, model, now())
	if err == nil {
		_, err = tx.Exec(`INSERT INTO goal_attempt_providers(attempt_id, fingerprint, local) VALUES(?, ?, ?)`, id, fingerprint, local)
	}
	if err == nil {
		_, err = tx.Exec(`INSERT INTO goal_attempt_locality(attempt_id, restricted) VALUES(?, ?)`, id, local)
	}
	if err == nil {
		_, err = tx.Exec(`INSERT INTO tool_intent_attempts_v1(attempt_id,session_id,root_id,start_seq,count_valid) VALUES(?,?,?,?,1)`, id, sessionID, executionID, startSeq)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return "", fmt.Errorf("store: begin goal attempt: %w", err)
	}
	return id, nil
}

// FinishGoalAttempt captures the final transcript boundary without rewriting old attempts.
func (s *Store) FinishGoalAttempt(id, status string) error {
	_, err := s.db.Exec(`UPDATE goal_attempts SET status = ?, end_seq = (SELECT COALESCE(MAX(seq),0) FROM messages WHERE session_id = goal_attempts.session_id), finished_at = ? WHERE id = ? AND status = 'running'`, status, now(), id)
	if err != nil {
		return fmt.Errorf("store: finish goal attempt: %w", err)
	}
	return nil
}

// LatestRecoverableAttempt returns the latest failed or partial turn.
func (s *Store) LatestRecoverableAttempt(sessionID string) (*GoalAttempt, error) {
	var a GoalAttempt
	err := s.db.QueryRow(`SELECT id, session_id, execution_id, goal_message_id, provider, model, status, start_seq, COALESCE(end_seq,0) FROM goal_attempts WHERE session_id = ? ORDER BY rowid DESC LIMIT 1`, sessionID).Scan(&a.ID, &a.SessionID, &a.ExecutionID, &a.GoalMessageID, &a.Provider, &a.Model, &a.Status, &a.StartSeq, &a.EndSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: recoverable attempt: %w", err)
	}
	if a.Status != "failed" && a.Status != "partial" {
		return nil, nil
	}
	return &a, nil
}

// CreateSynthesisExecution marks the execution as a recovery in the same
// transaction that creates it; a child agent name is never an authorization.
// Callers must run only tool-free synthesis on this execution.
func (s *Store) CreateSynthesisExecution(sessionID, parentID, sourceID string) (string, error) {
	id := fmt.Sprintf("exec-synthesis-%d", time.Now().UnixNano())
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback is best effort after commit
	_, err = tx.Exec(`INSERT INTO executions(id, session_id, parent_id, agent, status, delegation, created_at, daemon_id) VALUES(?, ?, ?, 'synthesis-retry', 'running', 'synthesis-retry', ?, ?)`, id, sessionID, parentID, now(), daemonIDOrNull())
	if err == nil {
		_, err = tx.Exec(`INSERT INTO synthesis_attempts(execution_id, source_attempt_id) VALUES(?, ?)`, id, sourceID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return "", fmt.Errorf("store: create synthesis attempt: %w", err)
	}
	return id, nil
}
