package connectorworker

import (
	"context"
	"database/sql"
	"errors"

	operator "zbot/daemon/server/apigen"
)

// ErrLifecycleEvidence means the provider evidence is insufficient for this fenced outcome.
var ErrLifecycleEvidence = errors.New("provider evidence does not verify this fenced attempt")

// SettleOutcome records authoritative evidence for a fenced unknown job without creating an execute lease.
func (m *Lifecycle) SettleOutcome(ctx context.Context, op, job string, input operator.ConnectorLifecycleEvidence) (operator.ConnectorLifecycleOperation, error) {
	if !identifier.MatchString(op) || !identifier.MatchString(job) || !input.Outcome.Valid() ||
		!providerID(input.EvidenceRef) || !validOptionalID(input.ProviderReceiptId) ||
		string(input.Outcome) == "confirmed_unsent" && input.ProviderReceiptId != nil {
		return operator.ConnectorLifecycleOperation{}, ErrLifecycleInvalid
	}
	m.worker.mu.Lock()
	err := m.ledger.settleLifecycleOutcome(ctx, op, job, input)
	m.worker.mu.Unlock()
	if err != nil {
		return operator.ConnectorLifecycleOperation{}, err
	}
	return m.ledger.getLifecycle(ctx, op)
}

func (l *sqliteLedger) settleLifecycleOutcome(ctx context.Context, opID, jobID string, input operator.ConnectorLifecycleEvidence) error {
	digest, err := lifecycleHash(input)
	if err != nil {
		return err
	}
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		op, _, err := readLifecycleOperation(ctx, tx, opID)
		if err != nil {
			return err
		}
		switch op.Preview.Input.Action {
		case operator.Disable, operator.Disconnect, operator.RemoveApp:
		default:
			return ErrLifecycleBlocked
		}
		var prior string
		err = tx.QueryRowContext(ctx, `SELECT input_hash FROM connector_lifecycle_outcomes WHERE operation_id=? AND job_id=?`, opID, jobID).Scan(&prior)
		switch {
		case err == nil:
			if prior != digest {
				return ErrLifecycleConflict
			}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		job, err := outcomeJob(ctx, tx, op, jobID, now)
		if err != nil {
			return err
		}
		if job.Status != jobUnknown {
			return ErrLifecycleBlocked
		}
		status, receipt, err := verifyLifecycleOutcome(job, input)
		if err != nil {
			return err
		}
		if err := closeJobLease(ctx, tx, job.ID, job.attempt); err != nil {
			return err
		}
		if err := setJobStatus(ctx, tx, job, status, receipt, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO connector_lifecycle_outcomes(operation_id,job_id,input_hash) VALUES (?,?,?)`, opID, jobID, digest)
		return err
	})
}

func outcomeJob(ctx context.Context, tx *sql.Tx, op operator.ConnectorLifecycleOperation, id string, now int64) (replyJob, error) {
	for _, impact := range op.Affected {
		scope := integrationReceiptKey(impact.ConnectionId, "").scope
		if err := expireLeases(ctx, tx, scope, now); err != nil {
			return replyJob{}, err
		}
		job, err := readJob(ctx, tx, scope, id, now)
		if errors.Is(err, jobMissing) {
			continue
		}
		if err != nil {
			return replyJob{}, err
		}
		if job.work.binding.Generation > impact.Generation {
			return replyJob{}, ErrLifecycleMissing
		}
		return job, nil
	}
	return replyJob{}, ErrLifecycleMissing
}

func verifyLifecycleOutcome(job replyJob, input operator.ConnectorLifecycleEvidence) (status, receipt string, err error) {
	if string(input.Outcome) == "confirmed_succeeded" {
		receipt = derefJobField(input.ProviderReceiptId)
		if !evidenceValid(job, "committed", receipt, input.EvidenceRef) {
			return "", "", ErrLifecycleEvidence
		}
		return jobSucceeded, receipt, nil
	}
	if !evidenceValid(job, "sealed_unsent", "", input.EvidenceRef) {
		return "", "", ErrLifecycleEvidence
	}
	return jobCancelled, "", nil
}
