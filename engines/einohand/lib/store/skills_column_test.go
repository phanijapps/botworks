package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigrateSkills (U1): a database created before a turn remembered its
// skills gains the column on open, keeps its rows with none, and is left
// alone by a second open. Fails if the migration is skipped or unguarded.
func TestMigrateSkills(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.EnsureSession("default", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "old", SessionID: "default", ExecutionID: root, Role: "user", Content: "kept"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE messages DROP COLUMN skills`); err != nil {
		t.Fatalf("make the database pre-U1: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	cols, err := tableColumns(s.db, "messages")
	if err != nil || !cols["skills"] {
		t.Fatalf("the column is added on open: %v %v", cols, err)
	}
	old, err := s.Tail("default", 0, 10)
	if err != nil || len(old) != 1 || old[0].Content != "kept" || old[0].Skills != "" {
		t.Fatalf("the old row is kept, remembering nothing: %+v %v", old, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatalf("a second open is a no-op: %v", err)
	}
	defer s.Close() //nolint:errcheck
	if rows, err := s.Replay("default", 0, 10); err != nil || len(rows) != 1 {
		t.Fatalf("a second open keeps the row: %+v %v", rows, err)
	}
}

// TestSkillsRideThePersonsRow (U1): what a turn started with rides the
// person's row on insert — decided before the row is written, never updated —
// and comes back on every read: the tail the Log lists, the replay, the
// window the model is sent. Fails if any read drops the column.
func TestSkillsRideThePersonsRow(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "new.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close() //nolint:errcheck
	root, err := s.EnsureSession("default", "chat")
	if err != nil {
		t.Fatal(err)
	}
	picked := `{"picked":"alpha"}`
	if _, err := s.Append(Message{ID: "u1", SessionID: "default", ExecutionID: root, Role: "user", Content: "a", Skills: picked}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(Message{ID: "u2", SessionID: "default", ExecutionID: root, Role: "user", Content: "b"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"u1": picked, "u2": ""}
	check := func(read string, rows []Message, err error) {
		t.Helper()
		if err != nil || len(rows) != 2 {
			t.Fatalf("%s: both rows: %+v %v", read, rows, err)
		}
		for _, m := range rows {
			if m.Skills != want[m.ID] {
				t.Fatalf("%s carries the pick on u1 and nothing on u2: %s has %q, want %q", read, m.ID, m.Skills, want[m.ID])
			}
		}
	}
	tail, err := s.Tail("default", 0, 10)
	check("the tail the Log lists", tail, err)
	replay, err := s.Replay("default", 0, 10)
	check("the replay", replay, err)
	hw, err := s.HistoryWindow(t.Context(), "default", "", 200)
	check("the window the model is sent", hw.Rows, err)
}
