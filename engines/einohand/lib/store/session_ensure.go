package store

import (
	"fmt"
)

// Session identity: the session row and its one root execution. Kept apart
// from store.go so that file stays under the LOC gate; this is the only
// place that creates or reopens a session's root.

// EnsureSession idempotently ensures the session row exists (typed at
// CREATION only — the type is immutable afterwards) and returns its
// root execution id (created lazily, concurrently safe).
func (s *Store) EnsureSession(sessionID, typ string) (rootExecID string, err error) {
	if err := s.EnsureSessionShell(sessionID, typ); err != nil {
		return "", err
	}
	return ensureRootExecution(s.db, sessionID)
}

// EnsureSessionShell creates a session without making it look like a run has started.
func (s *Store) EnsureSessionShell(sessionID, typ string) error {
	if _, err := s.db.Exec(`INSERT INTO sessions (id, type, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO NOTHING`, sessionID, typ, now()); err != nil {
		return fmt.Errorf("store: ensure session: %w", err)
	}
	return nil
}

// CreateResearchSession persists an idle research session and its assignment.
func (s *Store) CreateResearchSession(sessionID, title, agent, ward string) error {
	if _, err := s.db.Exec(`INSERT INTO sessions (id, type, created_at, title, agent, ward)
		VALUES (?, 'research', ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`, sessionID, now(), title, agent, ward); err != nil {
		return fmt.Errorf("store: create research session: %w", err)
	}
	return nil
}

func ensureRootExecution(db schemaExecutor, sessionID string) (string, error) {
	// Root execution row (one per session by convention: id derived).
	rootExecID := "exec-root-" + sessionID
	// One root execution per session by convention (id derived). A
	// CONTINUATION reuses it: the previous turn's finish left it
	// 'completed', and `DO NOTHING` would keep it that way — so every
	// reader of the root's status (roster `run`, the state surface, the
	// UI's isRunning) concluded nothing was running while the new turn's
	// analyst and children ran under a "finished" root (2026-12-01). On
	// conflict, REOPEN the row for the new turn: running, no end, no error.
	_, err := db.Exec(`INSERT INTO executions (id, session_id, status, delegation, created_at, daemon_id)
		VALUES (?, ?, 'running', 'root', ?, ?)
		ON CONFLICT(id) DO UPDATE SET status = 'running', finished_at = NULL, error = NULL, daemon_id = excluded.daemon_id,
			created_at = CASE WHEN (SELECT type FROM sessions WHERE id = excluded.session_id) = 'chat'
				THEN excluded.created_at ELSE executions.created_at END`,
		rootExecID, sessionID, now(), daemonIDOrNull())
	if err != nil {
		return "", fmt.Errorf("store: ensure root execution: %w", err)
	}
	return rootExecID, nil
}
