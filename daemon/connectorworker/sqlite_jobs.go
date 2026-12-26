package connectorworker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"
)

const jobTable = ` (
    job_id TEXT PRIMARY KEY,
    acceptance_id TEXT UNIQUE REFERENCES connector_events(acceptance_id) ON DELETE CASCADE,
    scope TEXT NOT NULL,
    payload BLOB NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued',
    attempt INTEGER NOT NULL DEFAULT 0,
    executions INTEGER NOT NULL DEFAULT 0,
    execution_attempt INTEGER NOT NULL DEFAULT 0,
    budget INTEGER NOT NULL,
    retention INTEGER NOT NULL,
    evidence_key TEXT NOT NULL,
    receipt TEXT NOT NULL DEFAULT '',
    expires_at INTEGER,
    action BLOB,
    action_deadline INTEGER NOT NULL DEFAULT 0,
    action_error TEXT NOT NULL DEFAULT '',
    action_result BLOB,
    CHECK ((acceptance_id IS NULL) = (action IS NOT NULL))
);`

const jobSchema = "CREATE TABLE IF NOT EXISTS connector_jobs" + jobTable + `
CREATE INDEX IF NOT EXISTS connector_jobs_ready ON connector_jobs(scope,status);
CREATE TABLE IF NOT EXISTS connector_job_leases (
    job_id TEXT NOT NULL REFERENCES connector_jobs(job_id) ON DELETE CASCADE,
    attempt INTEGER NOT NULL,
    scope TEXT NOT NULL,
    owner TEXT NOT NULL,
    claim_id TEXT NOT NULL,
    mode TEXT NOT NULL,
    token TEXT NOT NULL,
    expires INTEGER NOT NULL,
    retained INTEGER NOT NULL,
    active INTEGER NOT NULL DEFAULT 1,
    digest TEXT NOT NULL DEFAULT '',
    ack_status TEXT NOT NULL DEFAULT '',
    ack_receipt TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(job_id,attempt),
    UNIQUE(scope,owner,claim_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS connector_job_active_lease ON connector_job_leases(job_id) WHERE active = 1;
CREATE INDEX IF NOT EXISTS connector_job_lease_expiry ON connector_job_leases(expires) WHERE active = 1;
CREATE TABLE IF NOT EXISTS connector_action_versions (
    definition_id TEXT NOT NULL,
    name TEXT NOT NULL,
    version INTEGER NOT NULL,
    digest TEXT NOT NULL,
    PRIMARY KEY(definition_id,name,version)
);
`

func (l *sqliteLedger) jobTransaction(ctx context.Context, operation func(*sql.Tx, int64) error) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			log.Print("connector job transaction rollback failed")
		}
	}()
	err = operation(tx, l.now().UnixMilli())
	var fault jobFault
	if err != nil && !errors.As(err, &fault) {
		return err
	}
	// Expected protocol refusals can also advance durable expiry or cancellation.
	if commitErr := tx.Commit(); commitErr != nil {
		return commitErr
	}
	return err
}

func (l *sqliteLedger) pendingReplies(ctx context.Context, after int64, limit int) ([]pendingWork, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT e.seq, e.acceptance_id, e.scope, e.event_id, e.binding, e.payload, d.run_id
		FROM connector_events e JOIN connector_dispatch d USING(acceptance_id)
		LEFT JOIN connector_jobs j USING(acceptance_id)
		WHERE e.seq > ? AND e.status='completed' AND e.reserved=1 AND j.job_id IS NULL ORDER BY e.seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var work []pendingWork
	for rows.Next() {
		var head pendingWork
		var binding []byte
		if err := rows.Scan(&head.seq, &head.id, &head.key.scope, &head.key.event, &binding, &head.payload, &head.run); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(binding, &head.binding); err != nil {
			return nil, err
		}
		work = append(work, head)
	}
	return work, rows.Err()
}

func (l *sqliteLedger) queueReply(ctx context.Context, head pendingWork, payload *replyPayload, budget int, evidence string) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, _ int64) error {
		if payload == nil {
			_, err := tx.ExecContext(ctx, `UPDATE connector_events SET reserved=0 WHERE acceptance_id=? AND status='completed'
				AND NOT EXISTS (SELECT 1 FROM connector_jobs WHERE acceptance_id=?)`, head.id, head.id)
			return err
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		retention := head.binding.Retention
		if retention == 0 {
			retention = 86400
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO connector_jobs(job_id,acceptance_id,scope,payload,budget,retention,evidence_key)
			SELECT ?,acceptance_id,scope,?,?,?,? FROM connector_events WHERE acceptance_id=? AND reserved=1 AND status='completed'
			ON CONFLICT(acceptance_id) DO NOTHING`, "reply-"+head.id, raw, budget, retention, evidence, head.id)
		return err
	})
}

const jobColumns = `j.job_id,COALESCE(e.event_id,''),j.status,j.receipt,j.payload,j.attempt,j.executions,j.execution_attempt,
	j.budget,j.retention,j.evidence_key,COALESCE(e.acceptance_id,''),e.binding,e.payload,j.scope,COALESCE(d.run_id,''),
	j.action,j.action_deadline,j.action_error,j.action_result`
const jobSource = ` FROM connector_jobs j LEFT JOIN connector_events e USING(acceptance_id) LEFT JOIN connector_dispatch d USING(acceptance_id)`
const selectJob = "SELECT " + jobColumns + jobSource

type jobScanner interface{ Scan(...any) error }

func scanJob(row jobScanner, tail ...any) (replyJob, error) {
	var job replyJob
	var payload, binding, action, actionResult []byte
	var deadline int64
	fields := []any{&job.ID, &job.Origin, &job.Status, &job.Receipt, &payload, &job.attempt, &job.executions, &job.executionAttempt,
		&job.budget, &job.retention, &job.evidenceKey, &job.work.id, &binding, &job.work.payload, &job.work.key.scope, &job.work.run,
		&action, &deadline, &job.actionError, &actionResult}
	err := row.Scan(append(fields, tail...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return job, jobMissing
	}
	if err != nil {
		return job, err
	}
	if len(action) > 0 {
		job.action = new(actionBinding)
		if err := json.Unmarshal(action, job.action); err != nil {
			return job, err
		}
		job.action.Deadline = deadline
		job.actionInput = payload
		job.actionResult = actionResult
		job.invocation = job.action.Invocation
		job.actionVersion = job.action.Definition.Operation
		return job, nil
	}
	job.work.key.event = job.Origin
	if err := json.Unmarshal(binding, &job.work.binding); err != nil {
		return job, err
	}
	if len(payload) > 0 {
		err = json.Unmarshal(payload, &job.payload)
	}
	return job, err
}

func readJob(ctx context.Context, tx *sql.Tx, scope, id string, now int64) (replyJob, error) {
	return scanJob(tx.QueryRowContext(ctx, selectJob+` WHERE j.scope=? AND j.job_id=? AND (j.expires_at IS NULL OR j.expires_at>?)`, scope, id, now))
}

func (l *sqliteLedger) lookupJob(ctx context.Context, scope, id string) (view jobStatus, err error) {
	err = l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, scope, now); err != nil {
			return err
		}
		job, err := readJob(ctx, tx, scope, id, now)
		view = job.jobStatus
		return err
	})
	return view, err
}

func (l *sqliteLedger) sweepJobs(ctx context.Context) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, "", now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM connector_job_leases WHERE active=0 AND retained<=?`, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM connector_jobs WHERE action IS NOT NULL AND expires_at<=?`, now)
		return err
	})
}

func expireLeases(ctx context.Context, tx *sql.Tx, scope string, now int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT l.job_id,l.attempt,j.status,j.executions,j.budget,j.retention,COALESCE(j.acceptance_id,''),j.action_deadline
		FROM connector_job_leases l JOIN connector_jobs j USING(job_id)
		WHERE (?='' OR l.scope=?) AND l.active=1 AND l.expires<=?`, scope, scope, now)
	if err != nil {
		return err
	}
	type expired struct {
		job      replyJob
		attempt  int
		deadline int64
	}
	var expiredLeases []expired
	for rows.Next() {
		var x expired
		if err := rows.Scan(&x.job.ID, &x.attempt, &x.job.Status, &x.job.executions, &x.job.budget, &x.job.retention, &x.job.work.id, &x.deadline); err != nil {
			_ = rows.Close()
			return err
		}
		expiredLeases = append(expiredLeases, x)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, x := range expiredLeases {
		if err := closeJobLease(ctx, tx, x.job.ID, x.attempt); err != nil {
			return err
		}
		status := jobUnknown
		if x.job.Status == jobLeased {
			status = jobQueued
			if x.job.executions >= x.job.budget {
				status = jobFailed
			}
		}
		if x.deadline != 0 && (status == jobUnknown || status == jobFailed || x.deadline <= now) {
			if err := finishAction(ctx, tx, x.job, jobFailed, "result_unavailable", nil, now); err != nil {
				return err
			}
			continue
		}
		if err := setJobStatus(ctx, tx, x.job, status, "", now); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE connector_jobs
		SET status='cancelled',payload='',action_error='deadline_exceeded',expires_at=?+retention*1000
		WHERE (?='' OR scope=?) AND action IS NOT NULL AND status='queued' AND action_deadline<=?`, now, scope, scope, now)
	return err
}

func setJobStatus(ctx context.Context, tx *sql.Tx, job replyJob, status, receipt string, now int64) error {
	if !terminalJob(status) {
		_, err := tx.ExecContext(ctx, `UPDATE connector_jobs SET status=? WHERE job_id=?`, status, job.ID)
		return err
	}
	if job.action != nil {
		return finishAction(ctx, tx, job, status, "action_cancelled", nil, now)
	}
	expiry := now + int64(job.retention)*time.Second.Milliseconds()
	if _, err := tx.ExecContext(ctx, `UPDATE connector_jobs SET status=?, receipt=?, payload='', expires_at=? WHERE job_id=?`,
		status, receipt, expiry, job.ID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE connector_events SET reserved=0, expires_at=max(COALESCE(expires_at,0),?)
		WHERE acceptance_id=?`, expiry, job.work.id)
	return err
}

func closeJobLease(ctx context.Context, tx *sql.Tx, id string, attempt int) error {
	_, err := tx.ExecContext(ctx, `UPDATE connector_job_leases SET active=0 WHERE job_id=? AND attempt=?`, id, attempt)
	return err
}

func (l *sqliteLedger) unbegunJobs(ctx context.Context, after int64, limit int) ([]sequencedJob, error) {
	rows, err := l.db.QueryContext(ctx, "SELECT "+jobColumns+", e.seq"+jobSource+
		` WHERE e.seq>? AND j.status IN ('queued','leased') ORDER BY e.seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []sequencedJob
	for rows.Next() {
		var entry sequencedJob
		entry.job, err = scanJob(rows, &entry.seq)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, entry)
	}
	return jobs, rows.Err()
}

func (l *sqliteLedger) cancelReply(ctx context.Context, scope, id string) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		job, err := readJob(ctx, tx, scope, id, now)
		if errors.Is(err, jobMissing) {
			return nil
		}
		if err != nil || (job.Status != jobQueued && job.Status != jobLeased) {
			return err
		}
		return cancelUnbegun(ctx, tx, job, now)
	})
}
