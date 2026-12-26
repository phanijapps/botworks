package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const delegationResultSQL = `
CREATE TABLE IF NOT EXISTS delegation_result_views (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    view TEXT NOT NULL,
    readable INTEGER NOT NULL CHECK (readable IN (0, 1))
);
CREATE TABLE IF NOT EXISTS source_reuse_metadata (
    message_id TEXT PRIMARY KEY REFERENCES delegation_result_views(message_id) ON DELETE CASCADE,
    fetched_at TEXT NOT NULL,
    reusable INTEGER NOT NULL CHECK (reusable IN (0, 1))
);
CREATE TABLE IF NOT EXISTS delegation_exact_views_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_result_views(message_id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    parent_execution_id TEXT NOT NULL,
    child_execution_id TEXT NOT NULL,
    view TEXT NOT NULL,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_exact_lifecycle_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_exact_views_v1(message_id) ON DELETE CASCADE,
    start_id TEXT NOT NULL,
    start_rowid INTEGER NOT NULL,
    start_digest TEXT NOT NULL,
    completion_id TEXT NOT NULL,
    completion_rowid INTEGER NOT NULL,
    completion_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_exact_compact_guard_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_exact_views_v1(message_id) ON DELETE CASCADE,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_exact_presence_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    parent_execution_id TEXT NOT NULL,
    child_execution_id TEXT NOT NULL,
    call_id TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_tool_identity_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    tool_name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_evidence_manifests_v1 (
    message_id TEXT PRIMARY KEY REFERENCES delegation_exact_views_v1(message_id) ON DELETE CASCADE,
    manifest TEXT NOT NULL,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_evidence_presence_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_round_manifest_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_full_selections_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    parent_id TEXT NOT NULL,
    manifest_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_full_selection_markers_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    parent_id TEXT NOT NULL,
    manifest_digest TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS delegation_full_selection_counts_v1 (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    count INTEGER NOT NULL CHECK(count>=0)
);
CREATE TABLE IF NOT EXISTS delegation_round_selection_v1 (
    message_id TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    parent_id TEXT NOT NULL,
    manifest_digest TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS delegation_full_selection_count_v1
AFTER INSERT ON delegation_full_selections_v1 BEGIN
    INSERT INTO delegation_full_selection_counts_v1(session_id,count) VALUES(NEW.session_id,1)
    ON CONFLICT(session_id) DO UPDATE SET count=count+1;
END;
`

// SaveDelegationView records the model projection only after PostToolUse.
// An absent row never authorizes a read of the underlying result.
func (s *Store) SaveDelegationView(id, view string, readable bool) error {
	return saveDelegationView(s.db, id, view, readable)
}

// SaveApprovedSource atomically records a post-hook projection and its
// host-observed fetch time and reuse policy. Missing metadata fails closed.
func (s *Store) SaveApprovedSource(id, view string, fetched time.Time, reusable bool) error {
	if fetched.IsZero() {
		return errors.New("store: source fetch time missing")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin source projection: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit is harmless
	if err := saveDelegationView(tx, id, view, true); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO source_reuse_metadata (message_id, fetched_at, reusable) VALUES (?, ?, ?)`, id, fetched.UTC().Format(time.RFC3339Nano), reusable); err != nil {
		return fmt.Errorf("store: save source metadata: %w", err)
	}
	return tx.Commit()
}

// SaveDelegationHandoff commits the approved model projection and its Timeline
// receipt together, so neither is visible on its own after a failed write.
func (s *Store) SaveDelegationHandoff(id, view string, readable bool, completion Event) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin delegation handoff: %w", err)
	}
	defer func() {
		_ = tx.Rollback() //nolint:errcheck // preserve the first error; ErrTxDone after commit is expected
	}()
	if err := saveDelegationView(tx, id, view, readable); err != nil {
		return err
	}
	if err := appendEvent(tx, completion); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit delegation handoff: %w", err)
	}
	return nil
}

func saveDelegationView(db timelineInserter, id, view string, readable bool) error {
	if _, err := db.Exec(`INSERT INTO delegation_result_views (message_id, view, readable) VALUES (?, ?, ?)`, id, view, readable); err != nil {
		return fmt.Errorf("store: save delegation view: %w", err)
	}
	return nil
}

// DelegationView fetches only the bounded model view for one occurrence.
func (s *Store) DelegationView(id string) (view string, found bool, err error) {
	err = s.db.QueryRow(`SELECT view FROM delegation_result_views WHERE message_id = ?`, id).Scan(&view)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: delegation view: %w", err)
	}
	return view, true, nil
}
