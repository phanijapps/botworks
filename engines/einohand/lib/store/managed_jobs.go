package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"zbot/zh/domain"
)

const managedJobSQL = `
CREATE TABLE IF NOT EXISTS managed_jobs_v1 (
 id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
 attempt_id TEXT NOT NULL,
 call_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 registration_id TEXT NOT NULL,
 ward TEXT NOT NULL,
 fingerprint TEXT NOT NULL,
 daemon_id TEXT NOT NULL,
 status TEXT NOT NULL,
 sequence INTEGER NOT NULL,
 elapsed_ms INTEGER NOT NULL,
 output_bytes INTEGER NOT NULL,
 UNIQUE(session_id, attempt_id, call_id)
);`

// JobReceipt binds the public snapshot to a single accepted invocation.
// The fingerprint detects conflicting redelivery without retaining the script.
type JobReceipt struct {
	domain.ManagedJob
	SessionID, AttemptID, CallID, Agent, RegistrationID, Ward, Fingerprint string
}

const jobColumns = `id, execution_id, status, sequence, elapsed_ms, output_bytes,
 session_id, attempt_id, call_id, agent, registration_id, ward, fingerprint`

func scanJob(row interface{ Scan(...any) error }) (JobReceipt, error) {
	var j JobReceipt
	err := row.Scan(&j.ID, &j.ExecutionID, &j.Status, &j.Sequence, &j.ElapsedMS, &j.OutputBytes,
		&j.SessionID, &j.AttemptID, &j.CallID, &j.Agent, &j.RegistrationID, &j.Ward, &j.Fingerprint)
	return j, err
}

// ReadJob scopes the lookup before returning metadata for authority checks.
func (s *Store) ReadJob(sessionID, id string) (JobReceipt, error) {
	j, err := scanJob(s.db.QueryRow(`SELECT `+jobColumns+` FROM managed_jobs_v1 WHERE session_id=? AND id=?`, sessionID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, domain.ErrJobUnavailable
	}
	return j, err
}

// AdmitJob atomically reserves a call and commits its accepted timeline row.
// A duplicate gets its existing receipt, never launch permission.
func (s *Store) AdmitJob(j JobReceipt) (JobReceipt, bool, error) {
	if j.ID == "" || j.AttemptID == "" || j.CallID == "" || j.Fingerprint == "" {
		return JobReceipt{}, false, domain.ErrJobUnavailable
	}
	tx, err := s.db.Begin()
	if err != nil {
		return JobReceipt{}, false, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	j.Status, j.Sequence = domain.JobAccepted, 1
	res, err := tx.Exec(`INSERT INTO managed_jobs_v1 (`+jobColumns+`,daemon_id)
 SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,? FROM executions e JOIN sessions s ON s.id=e.session_id
 WHERE s.id=? AND s.type='research' AND e.id=? AND e.parent_id IS NULL AND e.status='running'
 AND COALESCE(s.ward,'')=? AND COALESCE(s.agent,'') IN ('',?)
 ON CONFLICT(session_id,attempt_id,call_id) DO NOTHING`,
		j.ID, j.ExecutionID, j.Status, j.Sequence, j.ElapsedMS, j.OutputBytes, j.SessionID, j.AttemptID, j.CallID, j.Agent, j.RegistrationID, j.Ward, j.Fingerprint, string(daemonID),
		j.SessionID, j.ExecutionID, j.Ward, j.Agent)
	if err != nil {
		return JobReceipt{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return JobReceipt{}, false, err
	}
	if n == 0 {
		prior, err := scanJob(tx.QueryRow(`SELECT `+jobColumns+` FROM managed_jobs_v1 WHERE session_id=? AND attempt_id=? AND call_id=?`, j.SessionID, j.AttemptID, j.CallID))
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (prior.ExecutionID != j.ExecutionID || prior.Agent != j.Agent || prior.RegistrationID != j.RegistrationID || prior.Ward != j.Ward || prior.Fingerprint != j.Fingerprint)) {
			return JobReceipt{}, false, domain.ErrJobUnavailable
		}
		return prior, false, err
	}
	if err := appendJobEvent(tx, j); err != nil {
		return JobReceipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return JobReceipt{}, false, err
	}
	return j, true, nil
}

// AdvanceJob accepts one legal transition at the expected revision. The
// receipt and replay row are all-or-nothing even on a failed event insert.
func (s *Store) AdvanceJob(j JobReceipt, status string, elapsedMS, outputBytes int64) (JobReceipt, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return j, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	next, err := advanceJob(tx, j, status, elapsedMS, outputBytes)
	if err != nil {
		return j, err
	}
	if err := tx.Commit(); err != nil {
		return j, err
	}
	return next, nil
}

func advanceJob(tx *sql.Tx, j JobReceipt, status string, elapsedMS, outputBytes int64) (JobReceipt, error) {
	next := j
	next.Status = status
	next.Sequence++
	next.ElapsedMS = max(j.ElapsedMS, elapsedMS)
	next.OutputBytes = max(j.OutputBytes, outputBytes)
	if j.Terminal() || !legalJobTransition(j.Status, next.ManagedJob) {
		return j, domain.ErrJobUnavailable
	}
	res, err := tx.Exec(`UPDATE managed_jobs_v1 SET status=?,sequence=?,elapsed_ms=?,output_bytes=?
 WHERE id=? AND session_id=? AND execution_id=? AND status=? AND sequence=?`,
		next.Status, next.Sequence, next.ElapsedMS, next.OutputBytes, j.ID, j.SessionID, j.ExecutionID, j.Status, j.Sequence)
	if err != nil {
		return j, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return j, err
	}
	if n != 1 {
		return j, domain.ErrJobUnavailable
	}
	return next, appendJobEvent(tx, next)
}

func legalJobTransition(from string, next domain.ManagedJob) bool {
	switch from {
	case domain.JobAccepted:
		return next.Status == domain.JobRunning || next.Status == domain.JobCancelling || (next.Terminal() && next.Status != domain.JobSucceeded)
	case domain.JobRunning:
		return next.Status == domain.JobRunning || next.Status == domain.JobCancelling || next.Terminal()
	case domain.JobCancelling:
		return next.Terminal()
	}
	return false
}

// JobEvent returns the same stable identity and payload for live and replay.
func (j JobReceipt) JobEvent() domain.TimelineEvent {
	text := "Managed job " + j.Status
	if j.Status == domain.JobRunning && j.Sequence > 2 {
		text = fmt.Sprintf("Managed job running · %d s elapsed · %d output bytes", j.ElapsedMS/1000, j.OutputBytes)
	}
	return domain.TimelineEvent{ID: fmt.Sprintf("%s-%d", j.ID, j.Sequence), SessionID: j.SessionID, ExecutionID: j.ExecutionID, Agent: j.Agent, Kind: domain.EventManagedJob, Text: text, ManagedJob: &j.ManagedJob, Timestamp: time.Now().UTC()}
}

func appendJobEvent(tx *sql.Tx, j JobReceipt) error {
	evt := j.JobEvent()
	payload, err := json.Marshal(map[string]any{"agent": j.Agent, "managed_job": evt.ManagedJob, "text": evt.Text})
	if err != nil {
		return err
	}
	return appendEvent(tx, Event{ID: evt.ID, SessionID: j.SessionID, ExecutionID: j.ExecutionID, Kind: string(evt.Kind), Payload: string(payload), CreatedAt: fmtTime(evt.Timestamp)})
}

// A previous lifetime has no process handle we can trust. Close uncertain
// receipts in the same transaction as the orphaned executions.
func interruptJobs(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT `+jobColumns+` FROM managed_jobs_v1 WHERE daemon_id<>? AND status IN ('accepted','running','cancelling')`, string(daemonID))
	if err != nil {
		return err
	}
	var pending []JobReceipt
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			_ = rows.Close()
			return err
		}
		pending = append(pending, j)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, j := range pending {
		if _, err := advanceJob(tx, j, domain.JobInterrupted, j.ElapsedMS, j.OutputBytes); err != nil {
			return err
		}
	}
	return nil
}
