package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigrateCachedTokens (S0, T8): a database created before S0 recorded
// cached tokens gains the column on open, keeps its rows, and is left alone
// by a second open. Fails if the migration is skipped or is not guarded.
func TestMigrateCachedTokens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	// a pre-S0 database: the schema as it was, without the column, holding a row
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.EnsureSession("default", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "m1", SessionID: "default", ExecutionID: root, Role: "user", Content: "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE messages DROP COLUMN cached_tokens`); err != nil {
		t.Fatalf("make the database pre-S0: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	cols, err := tableColumns(s.db, "messages")
	if err != nil || !cols["cached_tokens"] {
		t.Fatalf("the column is added on open: %v %v", cols, err)
	}
	rows, err := s.Replay("default", 0, 10)
	if err != nil || len(rows) != 1 || rows[0].Content != "kept" || rows[0].CachedTokens.Valid {
		t.Fatalf("the old row is kept, with no cached count: %+v %v", rows, err)
	}
	// a new row records a count through the same insert
	answer := Message{ID: "a1", SessionID: "default", ExecutionID: root, Role: "assistant", Content: "ok"}
	answer.CachedTokens = sql.NullInt64{Int64: 64, Valid: true}
	if _, err := s.Append(answer); err != nil {
		t.Fatal(err)
	}
	rows, err = s.Replay("default", 0, 10)
	if err != nil || len(rows) != 2 || !rows[1].CachedTokens.Valid || rows[1].CachedTokens.Int64 != 64 {
		t.Fatalf("the count round-trips: %+v %v", rows, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// idempotent: a second open is a no-op and the data is as it was
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	rows, err = s2.Replay("default", 0, 10)
	if err != nil || len(rows) != 2 || rows[1].CachedTokens.Int64 != 64 {
		t.Fatalf("a second open changes nothing: %+v %v", rows, err)
	}
	if err := migrateCachedTokens(s2.db); err != nil {
		t.Fatalf("running the migration again is a no-op: %v", err)
	}
}
