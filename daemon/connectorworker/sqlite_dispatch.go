package connectorworker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"
)

const dispatchSchema = `
CREATE TABLE IF NOT EXISTS connector_dispatch (
    acceptance_id   TEXT PRIMARY KEY REFERENCES connector_events(acceptance_id) ON DELETE CASCADE,
    session_created TEXT NOT NULL DEFAULT '',
    run_id          TEXT NOT NULL DEFAULT '',
    error_code      TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS connector_admission_ack (
    acceptance_id TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS connector_session_head ON connector_events(session_id, seq)
    WHERE status IN ('queued','running');
`

const (
	receiptProjection = "connector_events.status, COALESCE(run_id, ''), COALESCE(error_code, ''), COALESCE((SELECT job_id FROM connector_jobs j WHERE j.acceptance_id=connector_events.acceptance_id), '')"
	receiptSource     = " FROM connector_events LEFT JOIN connector_dispatch USING(acceptance_id)"
)

// Only the oldest unsettled acceptance for each session can be processed.
func (l *sqliteLedger) pending(ctx context.Context, after int64, limit int) ([]pendingWork, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT e.seq, e.acceptance_id, e.scope, e.event_id, e.binding, e.payload,
		COALESCE(d.session_created, ''), COALESCE(d.run_id, ''), e.status
		FROM connector_events e LEFT JOIN connector_dispatch d USING(acceptance_id)
		WHERE e.seq > ? AND e.status IN ('queued','running')
		AND NOT EXISTS (SELECT 1 FROM connector_events older WHERE older.session_id = e.session_id
			AND older.seq < e.seq AND older.status IN ('queued','running'))
		ORDER BY e.seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var heads []pendingWork
	for rows.Next() {
		var head pendingWork
		var binding []byte
		if err := rows.Scan(&head.seq, &head.id, &head.key.scope, &head.key.event, &binding, &head.payload,
			&head.session, &head.run, &head.status); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(binding, &head.binding); err != nil {
			return nil, err
		}
		heads = append(heads, head)
	}
	return heads, rows.Err()
}

func (l *sqliteLedger) provisioned(ctx context.Context, id, identity string) error {
	_, err := l.db.ExecContext(ctx, `INSERT INTO connector_dispatch(acceptance_id, session_created)
		VALUES (?, ?) ON CONFLICT(acceptance_id) DO NOTHING`, id, identity)
	return err
}

func (l *sqliteLedger) record(ctx context.Context, head pendingWork, result DispatchResult) error {
	terminal := result.Status != "running"
	var expiry sql.NullInt64
	if terminal {
		retention := head.binding.Retention
		if retention == 0 {
			// Receipts accepted before dispatch support did not pin this limit.
			retention = 86400
		}
		expiry = sql.NullInt64{Int64: l.now().Add(time.Duration(retention) * time.Second).UnixMilli(), Valid: true}
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			log.Print("connector receipt transaction rollback failed")
		}
	}()
	reserve := !terminal || result.Status == "completed" && result.ReplyEligible
	updated, err := tx.ExecContext(ctx, `UPDATE connector_events SET status = ?, expires_at = ?,
		reserved = reserved AND ? WHERE acceptance_id = ? AND status IN ('queued','running')`,
		result.Status, expiry, reserve, head.id)
	if err != nil {
		return err
	}
	count, err := updated.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO connector_dispatch(acceptance_id, run_id, error_code) VALUES (?, ?, ?)
		ON CONFLICT(acceptance_id) DO UPDATE SET run_id = CASE WHEN excluded.run_id = '' THEN connector_dispatch.run_id
			ELSE excluded.run_id END, error_code = excluded.error_code`, head.id, result.Run, result.Code); err != nil {
		return err
	}
	if terminal && (head.run != "" || result.Run != "") {
		if _, err := tx.ExecContext(ctx, `INSERT INTO connector_admission_ack(acceptance_id, session_id)
			VALUES (?, ?) ON CONFLICT DO NOTHING`, head.id, head.binding.Session); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (l *sqliteLedger) acknowledgements(ctx context.Context, limit int) ([]admissionAck, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT acceptance_id, session_id FROM connector_admission_ack ORDER BY rowid LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var acks []admissionAck
	for rows.Next() {
		var ack admissionAck
		if err := rows.Scan(&ack.id, &ack.session); err != nil {
			return nil, err
		}
		acks = append(acks, ack)
	}
	return acks, rows.Err()
}

func (l *sqliteLedger) acknowledged(ctx context.Context, id string) error {
	_, err := l.db.ExecContext(ctx, `DELETE FROM connector_admission_ack WHERE acceptance_id = ?`, id)
	return err
}
