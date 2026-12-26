package store

import (
	"fmt"
	"log"
)

// DaemonID identifies one daemon process lifetime. Every execution the
// daemon creates is stamped with it, so a restart can tell "running in
// THIS lifetime" from "running when a PREVIOUS daemon died" — the latter
// is an orphan: its process is gone, no terminal status will ever land,
// and leaving it 'running' makes every reader (roster run flag, state
// surface, the UI's live marker) show a dead run as live.
//
// Stamped at Open from the caller (the daemon mints a UUID per start;
// tests pass a fixed value). Empty disables stamping and sweeping.
type DaemonID string

// RosterGhostReason is the interruption message recorded by the session roster.
const RosterGhostReason = "interrupted: no live run in this daemon lifetime (reconciled by the roster)"

// daemonID is the lifetime stamp for executions created through this
// Store handle. Set once at Open; read on every insert.
var daemonID DaemonID

// SetDaemonID stamps this handle's lifetime and sweeps orphans from any
// previous lifetime. Called once by the daemon after Open, before any
// run starts. Idempotent within a lifetime (the sweep finds nothing).
func SetDaemonID(id DaemonID) {
	daemonID = id
}

// SweepOrphans closes executions still marked running that belong to a
// PREVIOUS daemon lifetime (or to no lifetime — rows that predate the
// stamp). Returns how many were closed. Rows from the current lifetime
// are untouched: they are live.
func (s *Store) SweepOrphans(reason string) (int, error) {
	if daemonID == "" {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback is best effort after commit
	_, err = tx.Exec(`UPDATE goal_attempts SET status = 'partial',
		end_seq = (SELECT COALESCE(MAX(seq), 0) FROM messages WHERE session_id = goal_attempts.session_id),
		finished_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE status = 'running' AND EXISTS (SELECT 1 FROM executions e WHERE e.id = goal_attempts.execution_id AND (e.status <> 'running' OR COALESCE(e.daemon_id, '') <> ?))`, string(daemonID))
	if err != nil {
		return 0, fmt.Errorf("store: reconcile goal attempts: %w", err)
	}
	res, err := tx.Exec(`
		UPDATE executions
		   SET status = 'interrupted',
		       error = COALESCE(NULLIF(error, ''), ?),
		       finished_at = COALESCE(finished_at, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		 WHERE status = 'running'
		   AND COALESCE(daemon_id, '') <> ?`,
		reason, string(daemonID))
	if err != nil {
		return 0, fmt.Errorf("store: sweep orphans: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: sweep orphans: rows: %w", err)
	}
	if err := interruptJobs(tx); err != nil {
		return 0, fmt.Errorf("store: reconcile managed jobs: %w", err)
	}
	if err := reconcileGoalSubmissions(tx); err != nil {
		return 0, fmt.Errorf("store: reconcile goal submissions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit orphan sweep: %w", err)
	}
	if n > 0 {
		log.Printf("store: closed %d orphaned execution(s) from a previous daemon lifetime", n)
	}
	return int(n), nil
}

// daemonIDOrNull is the stamp bound into execution inserts.
func daemonIDOrNull() any {
	if daemonID == "" {
		return nil
	}
	return string(daemonID)
}

// AbandonExecution closes a STILL-RUNNING execution as interrupted. It is
// the close of last resort for the gap between a row being opened
// (EnsureSession reopens the root as 'running' before anything runs) and
// the engine owning the run (its finishRun closes the row from then on):
// when the send fails or is cancelled in that gap — intent analysis, a
// cancelled request because the browser closed, a store error — nothing
// else would ever close the row, and it read as a live run forever
// (roster "working", Steer offered, deletion refused: 2026-12-01).
//
// Idempotent and safe to call after a real finish: a row that is no
// longer running is left exactly as it is.
func (s *Store) AbandonExecution(execID, reason string) error {
	res, err := s.db.Exec(`
		UPDATE executions
		   SET status = 'interrupted',
		       error = COALESCE(NULLIF(error, ''), ?),
		       finished_at = COALESCE(finished_at, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		 WHERE id = ? AND status = 'running'`,
		reason, execID)
	if err != nil {
		return fmt.Errorf("store: abandon execution: %w", err)
	}
	_, _ = res.RowsAffected() //nolint:errcheck // zero rows is the happy "already finished" case
	return nil
}

// ReconcileGhostRuns closes research root executions of THIS daemon lifetime that
// are still 'running' while nothing is in flight for their session. The
// root row is opened optimistically by the SENDER before anything runs;
// the engine takes ownership only when RunGoal is entered, after intent
// analysis. So a 'running' root is a ghost only when ALL of these hold:
//
//   - the engine reports no live run for the session (isLive), AND
//   - no intent execution of the session is still running (that is the
//     pre-engine phase: analysis in progress, RunGoal not yet called), AND
//   - the row is older than the grace window (the few milliseconds between
//     the sender opening the row and the analysis execution existing).
//
// Anything else is a run in flight — closing it would race a live run and
// EnsureSession's reopen would then leave it 'running' forever (the very
// failure this reconciles; caught live on 2026-12-01). The roster's run
// flag and deletion's busy check read the row, so a real ghost made a dead
// session show "working" and refuse deletion. Returns the closed ids.
func (s *Store) ReconcileGhostRuns(isLive func(sessionID string) bool, reason string) ([]string, error) {
	if isLive == nil {
		return nil, nil
	}
	const grace = "5 seconds"
	rows, err := s.db.Query(`
		SELECT e.session_id FROM executions e
		JOIN sessions s ON s.id = e.session_id
		WHERE s.type = 'research' AND e.id = 'exec-root-' || e.session_id AND e.status = 'running'
		  AND COALESCE(e.daemon_id, '') = ?
		  AND e.created_at <= strftime('%Y-%m-%dT%H:%M:%fZ','now', ?)
		  AND NOT EXISTS (
		        SELECT 1 FROM executions i
		         WHERE i.session_id = e.session_id AND i.id != e.id AND i.status = 'running')
		`, string(daemonID), "-"+grace)
	if err != nil {
		return nil, fmt.Errorf("store: reconcile ghost runs: %w", err)
	}
	var ghosts []string
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			_ = rows.Close() //nolint:errcheck // read path
			return nil, fmt.Errorf("store: reconcile ghost runs: %w", err)
		}
		if !isLive(sid) {
			ghosts = append(ghosts, sid)
		}
	}
	_ = rows.Close() //nolint:errcheck // read path
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: reconcile ghost runs: %w", err)
	}
	for _, sid := range ghosts {
		if err := s.AbandonExecution("exec-root-"+sid, reason); err != nil {
			return ghosts, err
		}
	}
	if len(ghosts) > 0 {
		log.Printf("store: closed %d ghost run(s) with nothing in flight: %v", len(ghosts), ghosts)
	}
	return ghosts, nil
}
