package connectorworker

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	operator "zbot/daemon/server/apigen"
)

func applyLifecyclePlan(ctx context.Context, tx *sql.Tx, current *snapshot, plan operator.ConnectorLifecyclePreview, now int64) error {
	action := plan.Input.Action
	impacts := make([]resumeCutoff, 0, len(plan.Affected))
	for _, impact := range plan.Affected {
		impacts = append(impacts, resumeCutoff{ID: impact.ConnectionId})
	}
	if err := updateResumeCutoffs(ctx, tx, string(action), string(plan.Input.Scope), impacts); err != nil {
		return err
	}
	if action == operator.Enable {
		_, err := tx.ExecContext(ctx, `DELETE FROM connector_lifecycle_detached WHERE scope='app_pause' AND target=?`, plan.Input.TargetId)
		return err
	}
	if action == operator.Disable && plan.Input.Scope == operator.App {
		if _, err := tx.ExecContext(ctx, `INSERT INTO connector_lifecycle_detached(scope,target) VALUES ('app_pause',?) ON CONFLICT DO NOTHING`, plan.Input.TargetId); err != nil {
			return err
		}
	}
	retired := action == operator.Disconnect || action == operator.RemoveApp || action == operator.Purge
	if action == operator.RemoveApp {
		if _, err := tx.ExecContext(ctx, `DELETE FROM connector_setup_settings WHERE scope=?`, "app:"+plan.Input.TargetId); err != nil {
			return err
		}
	}
	if action == operator.RemoveApp || action == operator.Uninstall {
		if _, err := tx.ExecContext(ctx, `INSERT INTO connector_lifecycle_detached(scope,target)
			VALUES (?,?) ON CONFLICT DO NOTHING`, plan.Input.Scope, plan.Input.TargetId); err != nil {
			return err
		}
	}
	if action == operator.Uninstall {
		// Referring connections are already inactive. Preserve their account
		// configuration and existing drains while detaching the launch.
		return nil
	}
	for _, impact := range plan.Affected {
		scope := integrationReceiptKey(impact.ConnectionId, "").scope
		drain := int64(0)
		if !flag(plan.Input.HardRevoke) && action != operator.Purge && impact.BegunJobs > 0 {
			drain = now + int64(current.Connections[impact.ConnectionId].Limits.DrainSeconds)*time.Second.Milliseconds()
		}
		cut, err := saveCutoff(ctx, tx, impact, retired, drain)
		if err != nil {
			return err
		}
		if action == operator.Disconnect || action == operator.RemoveApp {
			if err := revokeSetupInTx(ctx, tx, impact.ConnectionId); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM connector_setup_accounts WHERE connection_id=?`, impact.ConnectionId); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE connector_setup_settings SET body=json_set(body,'$.Refs',json('{}'),'$.Revision',?)
				WHERE scope=?`, rand.Text(), "connection:"+impact.ConnectionId); err != nil {
				return err
			}

		}
		if action == operator.Purge {
			if err := ensurePurgeSafe(ctx, tx, scope); err != nil {
				return err
			}
			if err := revokeSetupInTx(ctx, tx, impact.ConnectionId); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM connector_setup_accounts WHERE connection_id=?`, impact.ConnectionId); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM connector_setup_settings WHERE scope=?`, "connection:"+impact.ConnectionId); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM connector_events WHERE scope=?`, scope); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM connector_jobs WHERE scope=? AND action IS NOT NULL`, scope); err != nil {
				return err
			}
			continue
		}
		if err := fenceJobs(ctx, tx, scope, cut, now); err != nil {
			return err
		}
	}
	return nil
}

func saveCutoff(ctx context.Context, tx *sql.Tx, impact operator.ConnectorLifecycleImpact, retired bool, drain int64) (int64, error) {
	var cutoffDeadline int64
	err := tx.QueryRowContext(ctx, `INSERT INTO connector_lifecycle_cutoffs(connection_id,app_id,launch_id,generation,retired,drain_until)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(connection_id) DO UPDATE SET
			app_id=excluded.app_id,launch_id=excluded.launch_id,
			generation=max(connector_lifecycle_cutoffs.generation,excluded.generation),
			retired=connector_lifecycle_cutoffs.retired OR excluded.retired,
			drain_until=CASE WHEN connector_lifecycle_cutoffs.generation=excluded.generation
				THEN min(connector_lifecycle_cutoffs.drain_until,excluded.drain_until) ELSE excluded.drain_until END
		RETURNING drain_until`, impact.ConnectionId, impact.AppId, impact.LaunchId, impact.Generation, retired, drain).Scan(&cutoffDeadline)
	return cutoffDeadline, err
}

func fenceJobs(ctx context.Context, tx *sql.Tx, scope string, deadline, now int64) error {
	// An acknowledged begin may already have caused a provider effect. Never
	// cancel it or grant another execute lease merely because it was removed.
	deadline = max(deadline, now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO connector_draining_leases(job_id,attempt,deadline)
		SELECT l.job_id,l.attempt,min(l.expires,?) FROM connector_job_leases l JOIN connector_jobs j USING(job_id)
		WHERE l.scope=? AND l.active=1 AND l.mode='execute' AND j.status='begun'
		ON CONFLICT(job_id,attempt) DO UPDATE SET deadline=min(connector_draining_leases.deadline,excluded.deadline)`,
		deadline, scope); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE connector_job_leases SET expires=min(expires,?)
		WHERE scope=? AND active=1 AND job_id IN (SELECT job_id FROM connector_jobs WHERE scope=? AND status='begun')`,
		deadline, scope, scope); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE connector_job_leases SET active=0 WHERE scope=? AND active=1
		AND job_id IN (SELECT job_id FROM connector_jobs WHERE scope=? AND status<>'begun')`, scope, scope); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE connector_jobs SET action_result=NULL WHERE scope=? AND action IS NOT NULL`, scope); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE connector_jobs SET status='cancelled',payload='',expires_at=?+retention*1000
		WHERE scope=? AND status IN ('queued','leased')`, now, scope); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE connector_events SET reserved=0,expires_at=max(COALESCE(expires_at,0),
		COALESCE((SELECT expires_at FROM connector_jobs j WHERE j.acceptance_id=connector_events.acceptance_id),0))
		WHERE scope=? AND status='completed' AND reserved=1
		AND NOT EXISTS (SELECT 1 FROM connector_jobs j WHERE j.acceptance_id=connector_events.acceptance_id AND j.status IN ('begun','unknown'))`,
		scope); err != nil {
		return err
	}
	return expireLeases(ctx, tx, scope, now)
}

func checkDrain(ctx context.Context, tx *sql.Tx, id string, attempt int, now int64) error {
	var deadline int64
	err := tx.QueryRowContext(ctx, `SELECT deadline FROM connector_draining_leases WHERE job_id=? AND attempt=?`, id, attempt).
		Scan(&deadline)
	if errors.Is(err, sql.ErrNoRows) || err == nil && now >= deadline {
		return staleLease
	}
	return err
}

func ensurePurgeSafe(ctx context.Context, tx *sql.Tx, scope string) error {
	var unsettled bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM connector_events WHERE scope=? AND status IN ('queued','running'))
		OR EXISTS(SELECT 1 FROM connector_jobs WHERE scope=? AND status IN ('queued','leased','begun','unknown'))`, scope, scope).
		Scan(&unsettled)
	if err != nil {
		return err
	}
	if unsettled {
		return ErrLifecycleBlocked
	}
	return nil
}
