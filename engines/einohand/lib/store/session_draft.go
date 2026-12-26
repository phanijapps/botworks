package store

import (
	"context"
	"database/sql"
	"errors"
)

const sessionDraftSQL = `
CREATE TABLE IF NOT EXISTS session_drafts (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	text TEXT NOT NULL,
	revision INTEGER NOT NULL
);`

// SessionDraft returns the saved text and its revision (zero before the first save).
func (s *Store) SessionDraft(ctx context.Context, session string) (text string, revision int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT text,revision FROM session_drafts WHERE session_id=?", session).Scan(&text, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// PutSessionDraft replaces a draft only when its expected revision still matches.
func (s *Store) PutSessionDraft(ctx context.Context, session, text string, expected int64) (bool, error) {
	var result sql.Result
	var err error
	if expected == 0 {
		result, err = s.db.ExecContext(ctx, "INSERT INTO session_drafts(session_id,text,revision) SELECT id,?,1 FROM sessions WHERE id=? ON CONFLICT(session_id) DO NOTHING", text, session)
	} else {
		result, err = s.db.ExecContext(ctx, "UPDATE session_drafts SET text=?, revision=revision+1 WHERE session_id=? AND revision=?", text, session, expected)
	}
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
