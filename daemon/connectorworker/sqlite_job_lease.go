package connectorworker

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"math"
	"time"
)

func (l *sqliteLedger) claimJob(ctx context.Context, auth jobAuthority, claim, mode string) (result *claimedJob, err error) {
	err = l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
			return err
		}
		replay, err := replayClaim(ctx, tx, auth, claim, mode, func() int64 { return l.now().UnixMilli() })
		if err != nil || replay != nil {
			result = replay
			return err
		}
		if !auth.grant && (mode != executeMode || !auth.negotiated) {
			return jobDenied
		}
		// Expired IDs can be reused. Bound retained claim history even for a hot unknown job.
		if _, err := tx.ExecContext(ctx, `DELETE FROM connector_job_leases WHERE scope=? AND active=0 AND retained<=?`, auth.scope, now); err != nil {
			return err
		}
		result, err = claimNext(ctx, tx, auth, claim, mode, func() int64 { return l.now().UnixMilli() })
		return err
	})
	return result, err
}

func replayClaim(ctx context.Context, tx *sql.Tx, auth jobAuthority, claim, mode string, clock func() int64) (*claimedJob, error) {
	now := clock()
	var lease jobLease
	var id string
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT job_id,mode,token,attempt,expires,retained,active FROM connector_job_leases
		WHERE scope=? AND owner=? AND claim_id=? AND (active=1 OR retained>?)`, auth.scope, auth.owner, claim, now).
		Scan(&id, &lease.mode, &lease.token, &lease.attempt, &lease.expires, &lease.retained, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if lease.mode != mode {
		return nil, jobConflict
	}
	if !active || lease.expires <= now {
		return nil, claimExpired
	}
	job, err := readJob(ctx, tx, auth.scope, id, now)
	if err != nil {
		return nil, err
	}
	if job.action != nil && (mode != executeMode || auth.actionMatch == nil || !auth.actionMatch(job)) {
		return nil, jobDenied
	}
	if mode == executeMode && (job.Status == jobLeased || job.action != nil) {
		allowed, err := auth.allow(job)
		if err != nil {
			return nil, err
		}
		if !allowed {
			if job.Status == jobLeased {
				if err := cancelUnbegun(ctx, tx, job, now); err != nil {
					return nil, err
				}
			}
			return nil, claimExpired
		}
	}
	now = clock()
	if now >= lease.expires {
		if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
			return nil, err
		}
		return nil, claimExpired
	}
	if job.action == nil && !auth.operatorGrant {
		return nil, jobDenied
	}
	return &claimedJob{job, lease}, nil
}

func claimNext(ctx context.Context, tx *sql.Tx, auth jobAuthority, claim, mode string, clock func() int64) (*claimedJob, error) {
	eligible := jobQueued
	if mode == reconcileMode {
		eligible = jobUnknown
	}
	skip := 0
	for {
		job, err := scanJob(tx.QueryRowContext(ctx, selectJob+` WHERE j.scope=? AND j.status=?
			AND (? OR j.action IS NULL) AND (? OR j.action IS NOT NULL)
			AND NOT EXISTS (SELECT 1 FROM connector_job_leases l WHERE l.job_id=j.job_id AND l.active=1)
			ORDER BY COALESCE(e.seq,j.rowid),j.rowid LIMIT 1 OFFSET ?`, auth.scope, eligible,
			auth.negotiated && mode == executeMode, auth.grant, skip))
		if errors.Is(err, jobMissing) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if job.action != nil && (auth.actionMatch == nil || !auth.actionMatch(job)) {
			skip++
			continue
		}
		if job.attempt == math.MaxInt32 {
			return nil, claimPressure
		}
		if mode == executeMode {
			allowed, err := auth.allow(job)
			if err != nil {
				return nil, err
			}
			if !allowed || job.executions >= job.budget {
				if err := setJobStatus(ctx, tx, job, jobCancelled, "", clock()); err != nil {
					return nil, err
				}
				continue
			}
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM connector_job_leases WHERE scope=?`, auth.scope).Scan(&count); err != nil {
			return nil, err
		}
		if count >= 4096 {
			return nil, claimPressure
		}
		return createLease(ctx, tx, auth, job, claim, mode, clock())
	}
}

func createLease(ctx context.Context, tx *sql.Tx, auth jobAuthority, job replyJob, claim, mode string, now int64) (*claimedJob, error) {
	lease := jobLease{claim: claim, owner: auth.owner, mode: mode, token: rand.Text(), attempt: job.attempt + 1,
		expires: (now+999)/1000*1000 + auth.lease.Milliseconds()}
	if job.action != nil {
		lease.expires = min(lease.expires, job.action.Deadline)
		if lease.expires <= now {
			return nil, staleLease
		}
	}
	lease.retained = lease.expires + int64(job.retention)*time.Second.Milliseconds()
	if mode == executeMode {
		job.executions++
		job.Status = jobLeased
		job.executionAttempt = lease.attempt
	}
	if _, err := tx.ExecContext(ctx, `UPDATE connector_jobs SET status=?, attempt=?, executions=?, execution_attempt=? WHERE job_id=?`,
		job.Status, lease.attempt, job.executions, job.executionAttempt, job.ID); err != nil {
		return nil, err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO connector_job_leases(job_id,attempt,scope,owner,claim_id,mode,token,expires,retained)
		VALUES(?,?,?,?,?,?,?,?,?)`, job.ID, lease.attempt, auth.scope, auth.owner, claim, mode, lease.token, lease.expires, lease.retained)
	return &claimedJob{job, lease}, err
}

func cancelUnbegun(ctx context.Context, tx *sql.Tx, job replyJob, now int64) error {
	if err := closeJobLease(ctx, tx, job.ID, job.attempt); err != nil {
		return err
	}
	return setJobStatus(ctx, tx, job, jobCancelled, "", now)
}

func readLeaseProof(ctx context.Context, tx *sql.Tx, job replyJob, auth jobAuthority, proof jobProof, now int64) (jobLease, bool, string, string, error) {
	var lease jobLease
	var active bool
	var status, receipt string
	err := tx.QueryRowContext(ctx, `SELECT owner,mode,token,expires,retained,active,digest,ack_status,ack_receipt
		FROM connector_job_leases WHERE job_id=? AND attempt=?`, job.ID, proof.attempt).
		Scan(&lease.owner, &lease.mode, &lease.token, &lease.expires, &lease.retained, &active, &lease.acknowledgement, &status, &receipt)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (lease.owner != auth.owner ||
		subtle.ConstantTimeCompare([]byte(lease.token), []byte(proof.token)) != 1 || !active && lease.retained <= now) {
		return jobLease{}, false, "", "", staleLease
	}
	return lease, active, status, receipt, err
}

func (l *sqliteLedger) beginJob(ctx context.Context, auth jobAuthority, id string, proof jobProof) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
			return err
		}
		job, err := readJob(ctx, tx, auth.scope, id, now)
		if err != nil {
			return err
		}
		lease, active, _, _, err := readLeaseProof(ctx, tx, job, auth, proof, now)
		if err != nil {
			return err
		}
		if !active || now >= lease.expires || proof.attempt != job.attempt {
			return staleLease
		}
		if lease.mode != executeMode || job.action == nil && !auth.grant ||
			job.action != nil && (auth.actionMatch == nil || !auth.actionMatch(job)) {
			return jobDenied
		}
		if job.action == nil && auth.holdSource != nil {
			if err := auth.holdSource(job.work.binding.Session); err != nil {
				return err
			}
		}
		allowed, err := auth.allow(job)
		if err != nil {
			return err
		}
		now = l.now().UnixMilli()
		if now >= lease.expires {
			if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
				return err
			}
			return staleLease
		}
		if !allowed {
			if job.Status == jobLeased {
				if err := cancelUnbegun(ctx, tx, job, now); err != nil {
					return err
				}
			}
			return jobDenied
		}
		if job.Status == jobBegun {
			return nil
		}
		if job.Status != jobLeased {
			return staleLease
		}
		return setJobStatus(ctx, tx, job, jobBegun, "", now)
	})
}
