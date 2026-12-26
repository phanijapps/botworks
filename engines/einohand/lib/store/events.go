package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Event is one durable timeline event row (persisted BEFORE any volatile
// notification — the durable-first contract).
type Event struct {
	ID          string
	SessionID   string
	ExecutionID string
	ParentID    string
	Kind        string // domain.TimelineEventKind values
	Payload     string // JSON kind-specific payload
	CreatedAt   string // RFC3339Nano UTC
	// Agent is the execution's agent from the executions join ("root" for
	// the root run) — the attribution fallback for rows whose payload
	// predates agents riding it (run-legibility).
	Agent string
}

// AppendEventContext records an event while honoring cancellation of a slow observer.
func (s *Store) AppendEventContext(ctx context.Context, e Event) error {
	if e.ID == "" || e.SessionID == "" || e.Kind == "" {
		return fmt.Errorf("store: event requires id, session, kind")
	}
	if e.CreatedAt == "" {
		e.CreatedAt = now()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO timeline_events (id, session_id, execution_id, parent_id, kind, payload, created_at)
 VALUES (?, ?, ?, ?, ?, ?, ?)`, e.ID, e.SessionID, nullStr(e.ExecutionID), nullStr(e.ParentID), e.Kind, e.Payload, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: append event: %w", err)
	}
	return nil
}

// AppendEvent durably records one timeline event.
func (s *Store) AppendEvent(e Event) error {
	return appendEvent(s.db, e)
}

type timelineInserter interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func appendEvent(db timelineInserter, e Event) error {
	if e.ID == "" || e.SessionID == "" || e.Kind == "" {
		return fmt.Errorf("store: event requires id, session, kind")
	}
	if e.CreatedAt == "" {
		e.CreatedAt = now()
	}
	_, err := db.Exec(`INSERT INTO timeline_events (id, session_id, execution_id, parent_id, kind, payload, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.SessionID, nullStr(e.ExecutionID), nullStr(e.ParentID), e.Kind, e.Payload, e.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: append event: %w", err)
	}
	return nil
}

// Events replays durable events ordered by creation (rowid as the stable
// insertion order), bounded; afterID empty replays from the start.
func (s *Store) Events(sessionID, afterID string, limit int) ([]Event, error) {
	// Left-joined to the execution so every row knows its agent even when
	// its payload predates attribution (run-legibility).
	q := `SELECT e.id, COALESCE(e.execution_id,''), COALESCE(e.parent_id,''), e.kind, e.payload, e.created_at,
		COALESCE(CASE WHEN x.delegation = 'root' THEN 'root' ELSE x.delegation END, '')
		FROM timeline_events e LEFT JOIN executions x ON x.id = e.execution_id
		WHERE e.session_id = ?`
	args := []any{sessionID}
	if afterID != "" {
		// Clearing the session can remove a connected stream's cursor.
		q += ` AND e.rowid > COALESCE((SELECT rowid FROM timeline_events WHERE id = ? AND session_id = ?), 0)`
		args = append(args, afterID, sessionID)
	}
	q += ` ORDER BY e.rowid LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.ExecutionID, &e.ParentID, &e.Kind, &e.Payload, &e.CreatedAt, &e.Agent); err != nil {
			return nil, fmt.Errorf("store: event scan: %w", err)
		}
		e.SessionID = sessionID
		out = append(out, e)
	}
	return out, rows.Err()
}

// LatestExecutionEvents returns the newest event of a kind for each execution
// in a session. Row order is authoritative even when wall clocks move.
func (s *Store) LatestExecutionEvents(sessionID, kind string) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT e.execution_id, e.payload FROM timeline_events e
		JOIN (SELECT execution_id, MAX(rowid) AS latest FROM timeline_events
			WHERE session_id = ? AND kind = ? AND execution_id IS NOT NULL GROUP BY execution_id) last
		ON e.rowid = last.latest`, sessionID, kind)
	if err != nil {
		return nil, fmt.Errorf("store: latest execution events: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]string)
	for rows.Next() {
		var id, payload string
		if err := rows.Scan(&id, &payload); err != nil {
			return nil, fmt.Errorf("store: latest execution event scan: %w", err)
		}
		out[id] = payload
	}
	return out, rows.Err()
}

// Execution updates (engine change consumes; kept minimal here).

// FinishExecution sets a terminal status (+ optional error) and rolls
// request-usage tokens into the execution row.
func (s *Store) FinishExecution(execID, status, errMsg string, tokensIn, tokensOut int64) error {
	return finishExecution(s.db, execID, status, errMsg, tokensIn, tokensOut)
}

func finishExecution(db timelineInserter, execID, status, errMsg string, tokensIn, tokensOut int64) error {
	var errVal any
	if errMsg != "" {
		errVal = errMsg
	}
	_, err := db.Exec(`UPDATE executions SET status = ?, error = ?, tokens_in = tokens_in + ?,
		tokens_out = tokens_out + ?, finished_at = ? WHERE id = ?`,
		status, errVal, tokensIn, tokensOut, now(), execID)
	if err != nil {
		return fmt.Errorf("store: finish execution: %w", err)
	}
	return nil
}

var _ = sql.ErrNoRows

// LatestEventOfKind returns the session's most recent event of any of
// the given kinds (nil when none) — the session-state surface reads the
// latest terminal analysis (completed / bypassed / failed) this way.
func (s *Store) LatestEventOfKind(sessionID string, kinds ...string) (*Event, error) {
	if len(kinds) == 0 {
		return nil, fmt.Errorf("store: latest event of kind: no kinds")
	}
	var e Event
	var execID, parentID sql.NullString
	// rowid = insertion order (single writer): strictly monotonic,
	// unlike the lexicographic RFC3339Nano text whose variable-width
	// fractions (".1Z" vs ".11Z") can misorder.
	q := `SELECT id, session_id, execution_id, parent_id, kind, payload, created_at
		FROM timeline_events WHERE session_id = ? AND kind IN (?`
	args := []any{sessionID, kinds[0]}
	for _, k := range kinds[1:] {
		q += `,?`
		args = append(args, k)
	}
	q += `) ORDER BY rowid DESC LIMIT 1`
	err := s.db.QueryRow(q, args...).Scan(&e.ID, &e.SessionID, &execID, &parentID, &e.Kind, &e.Payload, &e.CreatedAt)
	e.ExecutionID, e.ParentID = execID.String, parentID.String
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: latest event of kind: %w", err)
	}
	return &e, nil
}

// ActiveRuns returns the session ids with a live engine run (the
// sidebar's working badges). Root executions are per-session by
// convention (exec-root-<id>): a non-terminal status means the run
// is live.
func (s *Store) ActiveRuns() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT session_id FROM executions
		WHERE id = 'exec-root-' || session_id AND finished_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("store: active runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return nil, err
		}
		out[sid] = true
	}
	return out, rows.Err()
}

// ExecutionResult reads one execution's terminal status and error (the
// research send path consumes the root execution's outcome after a run
// drains — failures surface as typed exchange errors, not silent
// non-answers).
func (s *Store) ExecutionResult(execID string) (status, errMsg string, err error) {
	var e sql.NullString
	if err := s.db.QueryRow(`SELECT status, error FROM executions WHERE id = ?`, execID).Scan(&status, &e); err != nil {
		if err == sql.ErrNoRows {
			return "", "", nil
		}
		return "", "", fmt.Errorf("store: execution result: %w", err)
	}
	if e.Valid {
		errMsg = e.String
	}
	return status, errMsg, nil
}
