package connectorworker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	operator "zbot/daemon/server/apigen"
)

const lifecycleSchema = `
CREATE TABLE IF NOT EXISTS connector_lifecycle_cutoffs (
	connection_id TEXT PRIMARY KEY,
	app_id TEXT NOT NULL,
	launch_id TEXT NOT NULL,
	generation INTEGER NOT NULL,
	retired INTEGER NOT NULL,
	drain_until INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS connector_lifecycle_detached (
	scope TEXT NOT NULL,
	target TEXT NOT NULL,
	PRIMARY KEY(scope,target)
);
CREATE TABLE IF NOT EXISTS connector_lifecycle_operations (
	operation_id TEXT PRIMARY KEY,
	input_hash TEXT NOT NULL,
	body BLOB NOT NULL,
	cleanup BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS connector_lifecycle_outcomes (
	operation_id TEXT NOT NULL REFERENCES connector_lifecycle_operations(operation_id),
	job_id TEXT NOT NULL REFERENCES connector_jobs(job_id) ON DELETE CASCADE,
	input_hash TEXT NOT NULL,
	PRIMARY KEY(operation_id,job_id)
);
CREATE TABLE IF NOT EXISTS connector_draining_leases (
	job_id TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	deadline INTEGER NOT NULL,
	PRIMARY KEY(job_id,attempt),
	FOREIGN KEY(job_id,attempt) REFERENCES connector_job_leases(job_id,attempt) ON DELETE CASCADE
);
`

func (l *sqliteLedger) clockMillis() int64 { return l.now().UnixMilli() }

func lifecycleTime(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

type policyQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readAccessPolicy(ctx context.Context, query policyQuery) (accessPolicy, error) {
	policy := accessPolicy{Cutoffs: map[string]cutoff{}, Detached: map[string]bool{}}
	// One read statement sees both tables at the same committed revision.
	rows, err := query.QueryContext(ctx, `SELECT 'connection',connection_id,app_id,launch_id,generation,retired,drain_until
		FROM connector_lifecycle_cutoffs
		UNION ALL SELECT scope,target,'','',0,0,0 FROM connector_lifecycle_detached`)
	if err != nil {
		return policy, err
	}
	defer rows.Close()
	for rows.Next() {
		var scope string
		var cut cutoff
		if err := rows.Scan(&scope, &cut.Connection, &cut.App, &cut.Launch, &cut.Generation, &cut.Retired, &cut.Drain); err != nil {
			return policy, err
		}
		if scope == "connection" {
			policy.Cutoffs[cut.Connection] = cut
		} else {
			policy.Detached[scope+":"+cut.Connection] = true
		}
	}
	return policy, rows.Err()
}

func (l *sqliteLedger) lifecycleAccess(ctx context.Context) (accessPolicy, error) {
	return readAccessPolicy(ctx, l.db)
}

func (l *sqliteLedger) previewLifecycle(ctx context.Context, current *snapshot, input operator.ConnectorLifecycleInput) (plan operator.ConnectorLifecyclePreview, err error) {
	err = l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, "", now); err != nil {
			return err
		}
		plan, err = lifecyclePlan(ctx, tx, current, input)
		return err
	})
	return plan, err
}

func (l *sqliteLedger) applyLifecycle(ctx context.Context, id string, request operator.ConnectorLifecycleApply,
	read func() (*snapshot, error),
) (op operator.ConnectorLifecycleOperation, err error) {
	digest, err := lifecycleHash(request)
	if err != nil {
		return op, err
	}
	err = l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		if err := expireLeases(ctx, tx, "", now); err != nil {
			return err
		}
		prior, priorHash, err := readLifecycleOperation(ctx, tx, id)
		switch {
		case err == nil:
			if priorHash != digest {
				return ErrLifecycleConflict
			}
			op = prior
			return nil
		case !errors.Is(err, ErrLifecycleMissing):
			return err
		}
		current, err := read()
		if err != nil {
			return err
		}
		plan, err := lifecyclePlan(ctx, tx, current, request.Input)
		if err != nil {
			return err
		}
		if plan.Revision != request.Revision {
			return ErrLifecycleStale
		}
		if len(plan.Blockers) != 0 {
			return ErrLifecycleBlocked
		}
		if err := applyLifecyclePlan(ctx, tx, current, plan, now); err != nil {
			return err
		}
		affected := slices.Clone(plan.Affected)
		for i := range affected {
			if request.Input.Action != operator.Enable && request.Input.Action != operator.Uninstall {
				var drain int64
				if err := tx.QueryRowContext(ctx, `SELECT drain_until FROM connector_lifecycle_cutoffs WHERE connection_id=?`,
					affected[i].ConnectionId).Scan(&drain); err != nil {
					return err
				}
				if drain > 0 {
					value := lifecycleTime(drain)
					affected[i].DrainUntil = &value
				}
			}
		}
		op = operator.ConnectorLifecycleOperation{OperationId: id, LocalStatus: operator.Applied, AppliedAt: lifecycleTime(now), Preview: plan,
			Affected: affected, Cleanup: plan.Cleanup}
		body, err := json.Marshal(op)
		if err != nil {
			return err
		}
		cleanup, err := json.Marshal(op.Cleanup)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO connector_lifecycle_operations(operation_id,input_hash,body,cleanup) VALUES (?,?,?,?)`,
			id, digest, body, cleanup)
		return err
	})
	return op, err
}

func (l *sqliteLedger) getLifecycle(ctx context.Context, id string) (op operator.ConnectorLifecycleOperation, err error) {
	err = l.jobTransaction(ctx, func(tx *sql.Tx, now int64) error {
		op, _, err = readLifecycleOperation(ctx, tx, id)
		if err != nil {
			return err
		}
		for i := range op.Affected {
			scope := integrationReceiptKey(op.Affected[i].ConnectionId, "").scope
			if err := expireLeases(ctx, tx, scope, now); err != nil {
				return err
			}
			if err := loadImpact(ctx, tx, &op.Affected[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return op, err
}

func readLifecycleOperation(ctx context.Context, tx *sql.Tx, id string) (op operator.ConnectorLifecycleOperation, digest string, err error) {
	var body, cleanup []byte
	err = tx.QueryRowContext(ctx, `SELECT body,input_hash,cleanup FROM connector_lifecycle_operations WHERE operation_id=?`, id).
		Scan(&body, &digest, &cleanup)
	if errors.Is(err, sql.ErrNoRows) {
		return op, "", ErrLifecycleMissing
	}
	if err != nil {
		return op, "", err
	}
	if err := json.Unmarshal(body, &op); err != nil {
		return op, "", err
	}
	err = json.Unmarshal(cleanup, &op.Cleanup)
	return op, digest, err
}

func (l *sqliteLedger) saveLifecycleCleanup(ctx context.Context, id string, cleanup []operator.ConnectorLifecycleCleanup) error {
	raw, err := json.Marshal(cleanup)
	if err != nil {
		return err
	}
	_, err = l.db.ExecContext(ctx, `UPDATE connector_lifecycle_operations SET cleanup=? WHERE operation_id=?`, raw, id)
	return err
}
