package connectorworker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const pendingJobCount = `SELECT (SELECT count(*) FROM connector_events WHERE scope=? AND reserved=1)
	+ (SELECT count(*) FROM connector_jobs WHERE scope=? AND action IS NOT NULL AND status IN ('queued','leased','begun'))`

// Rebuild only the parent table. Referencing tables retain their names and
// rows, including active leases, lifecycle outcomes, and drain captures.
func migrateActionJobs(ctx context.Context, db *sql.DB) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer func() {
		_, restore := conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys=ON`)
		err = errors.Join(err, restore)
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollback := tx.Rollback(); rollback != nil && !errors.Is(rollback, sql.ErrTxDone) {
			err = errors.Join(err, rollback)
		}
	}()
	var migrated bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('connector_jobs') WHERE name='action')`).Scan(&migrated); err != nil {
		return err
	}
	if !migrated {
		if _, err := tx.ExecContext(ctx, "CREATE TABLE connector_jobs_next"+jobTable+`
			INSERT INTO connector_jobs_next
				(job_id, acceptance_id, scope, payload, status, attempt, executions, execution_attempt, budget, retention, evidence_key, receipt, expires_at)
				SELECT job_id, acceptance_id, scope, payload, status, attempt, executions, execution_attempt, budget, retention, evidence_key, receipt, expires_at
				FROM connector_jobs;
			DROP TABLE connector_jobs;
			ALTER TABLE connector_jobs_next RENAME TO connector_jobs;
			CREATE INDEX connector_jobs_ready ON connector_jobs(scope,status);`); err != nil {
			return err
		}
		var violation bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`).Scan(&violation); err != nil {
			return err
		}
		if violation {
			return errors.New("connector job migration failed foreign key validation")
		}
	}
	return tx.Commit()
}

func (l *sqliteLedger) admitAction(ctx context.Context, id, scope string, binding actionBinding, input json.RawMessage, ready bool, pending, budget, retention int) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		previous, err := scanJob(tx.QueryRowContext(ctx, selectJob+" WHERE j.job_id=?", id))
		switch {
		case err == nil:
			if previous.action == nil || previous.action.Digest != binding.Digest {
				return jobConflict
			}
			return nil
		case !errors.Is(err, jobMissing):
			return err
		}
		if !ready {
			return jobFault("action_unavailable")
		}
		if binding.Deadline <= now {
			return staleLease
		}
		var count int
		if err := tx.QueryRowContext(ctx, pendingJobCount, scope, scope).Scan(&count); err != nil {
			return err
		}
		if count >= pending {
			return claimPressure
		}
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM connector_jobs WHERE action IS NOT NULL
			AND status IN ('queued','leased','begun') AND json_extract(action,'$.Execution')=?`, binding.Execution).Scan(&count); err != nil {
			return err
		}
		if count >= 4 {
			return claimPressure
		}
		raw, err := json.Marshal(binding)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO connector_jobs(job_id,scope,payload,budget,retention,evidence_key,action,action_deadline)
			VALUES(?,?,?,?,?,'',?,?)`, id, scope, []byte(input), budget, retention, raw, binding.Deadline)
		return err
	})
}

func (l *sqliteLedger) cancelAction(ctx context.Context, scope, id string) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		job, err := readJob(ctx, tx, scope, id, now)
		if err != nil {
			return err
		}
		if job.action == nil {
			return jobMissing
		}
		if job.Status == jobQueued || job.Status == jobLeased {
			return cancelUnbegun(ctx, tx, job, now)
		}
		return nil
	})
}

func finishAction(ctx context.Context, tx *sql.Tx, job replyJob, status, code string, result json.RawMessage, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE connector_jobs
		SET status=?,action_error=?,action_result=?,payload='',expires_at=?+retention*1000
		WHERE job_id=?`, status, code, []byte(result), now, job.ID)
	return err
}

func (l *sqliteLedger) pinActionVersions(ctx context.Context, versions []registeredActionVersion) error {
	return l.jobTransaction(ctx, func(tx *sql.Tx, _ int64) error {
		for _, version := range versions {
			var digest string
			err := tx.QueryRowContext(ctx, `SELECT digest FROM connector_action_versions WHERE definition_id=? AND name=? AND version=?`,
				version.definition, version.name, version.version).Scan(&digest)
			switch {
			case err == nil && digest == version.digest:
				continue
			case err == nil:
				return errRegistration
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO connector_action_versions(definition_id,name,version,digest) VALUES(?,?,?,?)`,
				version.definition, version.name, version.version, version.digest); err != nil {
				return err
			}
		}
		return nil
	})
}
