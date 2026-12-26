package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// ErrSessionMissing means the session to delete does not exist.
var ErrSessionMissing = errors.New("session not found")

// ErrSessionProtected means the session is not an ordinary ward research session.
var ErrSessionProtected = errors.New("only ordinary research sessions can be deleted (Quick Chat and wardens are protected)")

// DeleteWardSession removes an ordinary ward research session and all its
// conversation rows. The caller must hold the session's run admission lease.
func (s *Store) DeleteWardSession(id string) error {
	if id == "default" {
		return ErrSessionProtected
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin session deletion: %w", err)
	}
	defer func() {
		_ = tx.Rollback() //nolint:errcheck // cleanup; preserve the first error (or ErrTxDone after commit)
	}()
	var typ string
	err = tx.QueryRow(`SELECT type FROM sessions WHERE id = ?`, id).Scan(&typ)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSessionMissing
	}
	if err != nil {
		return fmt.Errorf("store: read session for deletion: %w", err)
	}
	// Protected: Quick Chat (default), wardens, and non-research types.
	// An UNBOUND research session is NOT protected (correction 2026-12-01):
	// New Research creates a fresh unbound shell per click, and protecting
	// "unbound" — a rule from when the only one was the persistent shell —
	// made every abandoned shell undeletable forever.
	if typ != "research" || IsWardenID(id) {
		return ErrSessionProtected
	}
	for _, statement := range []string{
		`DELETE FROM compactions WHERE session_id = ?`,
		`DELETE FROM posts WHERE session_id = ?`, // session state cascades with the session
		`DELETE FROM follows WHERE session_id = ?`,
		`DELETE FROM messages WHERE session_id = ?`, // delegation views cascade
		`DELETE FROM timeline_events WHERE session_id = ?`,
		`DELETE FROM executions WHERE session_id = ?`,
		`DELETE FROM sessions WHERE id = ?`,
	} {
		if _, err := tx.Exec(statement, id); err != nil {
			return fmt.Errorf("store: delete session: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit session deletion: %w", err)
	}
	return nil
}
