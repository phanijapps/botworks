package connectorworker

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type sqliteLedger struct {
	db  *sql.DB
	now func() time.Time
}

const ledgerSchema = `
CREATE TABLE IF NOT EXISTS connector_events (
    seq           INTEGER PRIMARY KEY,
    scope         TEXT NOT NULL,
    event_id      TEXT NOT NULL,
    acceptance_id TEXT NOT NULL UNIQUE,
    payload       BLOB NOT NULL,
    binding       BLOB NOT NULL,
    session_id    TEXT NOT NULL,
    agent         TEXT NOT NULL,
    ward          TEXT NOT NULL,
    reserved      INTEGER NOT NULL,
    status        TEXT NOT NULL DEFAULT 'queued',
    expires_at    INTEGER,
    UNIQUE(scope, event_id)
);
CREATE INDEX IF NOT EXISTS connector_events_pending ON connector_events(scope, status, session_id);
CREATE INDEX IF NOT EXISTS connector_events_reserved ON connector_events(scope) WHERE reserved = 1;
` + dispatchSchema + jobSchema + lifecycleSchema + setupSchema + resumeSchema

// OpenLedger opens the daemon-owned connector inbox for this home.
func OpenLedger(ctx context.Context, home string) (*sqliteLedger, error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := filepath.Join("data", "connectors", "runtime")
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	runtimeDir, err := openPrivate(root, dir, true)
	if err != nil {
		return nil, err
	}
	defer runtimeDir.Close()
	relativePath := filepath.Join(dir, "events.db")
	file, err := root.OpenFile(relativePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		if err := file.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	stored, err := openPrivate(root, relativePath, false)
	if err != nil {
		return nil, err
	}
	if err := stored.Close(); err != nil {
		return nil, err
	}
	path := filepath.ToSlash(filepath.Join(home, relativePath))
	if filepath.VolumeName(path) != "" {
		path = "/" + path
	}
	dsn := url.URL{Scheme: "file", Path: path,
		RawQuery: "_pragma=busy_timeout(2000)&_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, ledgerSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrateActionJobs(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &sqliteLedger{db: db, now: time.Now}, nil
}

// Close releases the connector database after the worker listener drains.
func (l *sqliteLedger) Close() error { return l.db.Close() }

const retainedReceipt = `(expires_at IS NULL OR expires_at > ? OR status IN ('queued','running') OR reserved = 1)`

func (l *sqliteLedger) lookup(ctx context.Context, key receiptKey) (eventReceipt, bool, error) {
	receipt := eventReceipt{ID: key.event}
	err := l.db.QueryRowContext(ctx, `SELECT `+receiptProjection+receiptSource+` WHERE scope = ? AND event_id = ? AND `+retainedReceipt,
		key.scope, key.event, l.now().UnixMilli()).Scan(&receipt.Status, &receipt.Run, &receipt.Code, &receipt.Job)
	if errors.Is(err, sql.ErrNoRows) {
		return eventReceipt{}, false, nil
	}
	return receipt, err == nil, err
}

func (l *sqliteLedger) accept(ctx context.Context, key receiptKey, payload []byte, limits workLimits, resolve func() (workBinding, error)) (eventReceipt, intakeOutcome, error) {
	var previous []byte
	receipt := eventReceipt{ID: key.event}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return eventReceipt{}, accepted, err
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			log.Print("connector event transaction rollback failed")
		}
	}()
	now := l.now().UnixMilli()
	err = tx.QueryRowContext(ctx, `SELECT `+receiptProjection+`, payload`+receiptSource+` WHERE scope = ? AND event_id = ? AND `+retainedReceipt,
		key.scope, key.event, now).Scan(&receipt.Status, &receipt.Run, &receipt.Code, &receipt.Job, &previous)
	switch {
	case err == nil && bytes.Equal(previous, payload):
		return receipt, duplicate, nil
	case err == nil:
		return eventReceipt{}, conflict, nil
	case !errors.Is(err, sql.ErrNoRows):
		return eventReceipt{}, accepted, err
	}
	binding, err := resolve()
	if err != nil {
		return eventReceipt{}, accepted, err
	}
	var incompatible bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM connector_events
		WHERE scope = ? AND session_id = ? AND (agent <> ? OR ward <> ?) AND `+retainedReceipt+`)`,
		key.scope, binding.Session, binding.Agent, binding.Ward, now).Scan(&incompatible)
	if err != nil {
		return eventReceipt{}, accepted, err
	}
	if incompatible {
		return eventReceipt{}, accepted, errRouteNotAllowed
	}
	room, err := roomForEvent(ctx, tx, key.scope, binding, limits)
	if err != nil || !room {
		return eventReceipt{}, saturated, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM connector_events WHERE scope = ? AND expires_at <= ?
		AND status NOT IN ('queued','running') AND reserved = 0`, key.scope, now); err != nil {
		return eventReceipt{}, accepted, err
	}
	body, err := json.Marshal(binding)
	if err != nil {
		return eventReceipt{}, accepted, err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return eventReceipt{}, accepted, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO connector_events
		(scope, event_id, acceptance_id, payload, binding, session_id, agent, ward, reserved) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		key.scope, key.event, hex.EncodeToString(id), payload, body, binding.Session, binding.Agent, binding.Ward, binding.Reply); err != nil {
		return eventReceipt{}, accepted, err
	}
	if binding.ConsentExpires != 0 && l.now().UnixMilli() >= binding.ConsentExpires {
		return eventReceipt{}, accepted, errRouteNotAllowed
	}
	if err := tx.Commit(); err != nil {
		return eventReceipt{}, accepted, err
	}
	receipt.Status = "queued"
	return receipt, accepted, nil
}

func roomForEvent(ctx context.Context, tx *sql.Tx, scope string, binding workBinding, limits workLimits) (bool, error) {
	var pending, inSession int
	err := tx.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN session_id = ? THEN 1 END)
		FROM connector_events WHERE scope = ? AND status IN ('queued','running')`, binding.Session, scope).Scan(&pending, &inSession)
	if err != nil || pending >= limits.pending || inSession >= limits.session {
		return false, err
	}
	if !binding.Reply {
		return true, nil
	}
	var reserved int
	err = tx.QueryRowContext(ctx, pendingJobCount, scope, scope).Scan(&reserved)
	return reserved < limits.replies, err
}
