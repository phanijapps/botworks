package connectorworker

import (
	"context"
	"database/sql"
	"time"
)

func (l *sqliteLedger) reportJob(ctx context.Context, auth jobAuthority, id string, report jobReport) (view jobStatus, err error) {
	err = l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
			return err
		}
		job, err := readJob(ctx, tx, auth.scope, id, now)
		if err != nil {
			return err
		}
		view = job.jobStatus
		lease, active, ackStatus, ackReceipt, err := readLeaseProof(ctx, tx, job, auth, report.proof, now)
		if err != nil {
			return err
		}
		if lease.mode != report.mode {
			return jobDenied
		}
		if auth.drain {
			if err := checkDrain(ctx, tx, id, report.proof.attempt, now); err != nil {
				return err
			}
		}
		if lease.acknowledgement != "" {
			if lease.acknowledgement != report.digest {
				return jobConflict
			}
			view.Status, view.Receipt = ackStatus, ackReceipt
			return nil
		}
		if !active || now >= lease.expires || report.proof.attempt != job.attempt {
			return staleLease
		}
		if report.mode == executeMode && job.Status != jobBegun || report.mode == reconcileMode && job.Status != jobUnknown {
			return staleLease
		}
		if job.action != nil {
			if report.mode != executeMode || auth.actionReport == nil {
				return jobDenied
			}
			status, code, data := auth.actionReport(job, report)
			now = l.now().UnixMilli()
			if now >= lease.expires {
				if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
					return err
				}
				return staleLease
			}
			if auth.drain {
				if err := checkDrain(ctx, tx, id, report.proof.attempt, now); err != nil {
					return err
				}
			}
			if err := finishAction(ctx, tx, job, status, code, data, now); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE connector_job_leases SET active=0,digest=?,ack_status=?,retained=?
				WHERE job_id=? AND attempt=?`, report.digest, status, now+int64(job.retention)*time.Second.Milliseconds(), id, report.proof.attempt)
			view.Status, view.actionError = status, code
			return err
		}
		if len(report.result) > 0 {
			return jobDenied
		}
		status, err := reportDisposition(job, report)
		if err != nil {
			return err
		}
		if auth.drain && status == jobQueued {
			status = jobCancelled
		}
		now = l.now().UnixMilli()
		if auth.drain {
			if err := checkDrain(ctx, tx, id, report.proof.attempt, now); err != nil {
				return err
			}
		}
		if now >= lease.expires {
			if err := expireLeases(ctx, tx, auth.scope, now); err != nil {
				return err
			}
			return staleLease
		}
		if err := setJobStatus(ctx, tx, job, status, report.receipt, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE connector_job_leases SET active=0,digest=?,ack_status=?,ack_receipt=?,retained=?
			WHERE job_id=? AND attempt=?`, report.digest, status, report.receipt, now+int64(job.retention)*time.Second.Milliseconds(), id, report.proof.attempt)
		view.Status, view.Receipt = status, report.receipt
		return err
	})
	return view, err
}

func reportDisposition(job replyJob, report jobReport) (string, error) {
	switch report.outcome {
	case "succeeded":
		return jobSucceeded, nil
	case "failed":
		return jobFailed, nil
	case "unknown", "inconclusive":
		return jobUnknown, nil
	case "confirmed_succeeded":
		if evidenceValid(job, "committed", report.receipt, report.evidence) {
			return jobSucceeded, nil
		}
	case "retryable", "confirmed_unsent":
		if evidenceValid(job, "sealed_unsent", "", report.evidence) {
			if job.executions >= job.budget {
				return jobFailed, nil
			}
			return jobQueued, nil
		}
	}
	return "", jobDenied
}
