package store

import (
	"database/sql"
	"fmt"
)

// A person's row remembers what its Quick Chat turn started with — the
// skill picked with `/`, the skills offered to the model, and the tier that
// offered them — as JSON in messages.skills, for the Log (U1). Decided
// before the row is written, so it rides the insert and is never updated.
// "" on every other row, and on rows written before the column existed.

// migrateSkills adds messages.skills to databases created before a turn
// remembered its skills. Guarded by the column's presence, so it is safe to
// run on every open.
func migrateSkills(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return fmt.Errorf("store: skills migration: %w", err)
	}
	if cols["skills"] {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN skills TEXT`); err != nil {
		return fmt.Errorf("store: skills migration alter: %w", err)
	}
	return nil
}
