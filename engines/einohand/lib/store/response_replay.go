package store

import (
	"database/sql"
	"fmt"
)

func migrateResponseReplay(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if cols["response_replay"] {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN response_replay TEXT`); err != nil {
		return fmt.Errorf("store: response replay migration: %w", err)
	}
	return nil
}
