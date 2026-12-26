package store

import (
	"database/sql"
	"fmt"
)

// migrateCachedTokens adds messages.cached_tokens to databases created
// before S0 recorded the input a provider served from its prompt cache. The
// column is nullable: absent means no round of the exchange reported it.
// Guarded by the column's presence, so it is safe to run on every open.
func migrateCachedTokens(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return fmt.Errorf("store: cached_tokens migration: %w", err)
	}
	if cols["cached_tokens"] {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN cached_tokens INTEGER`); err != nil {
		return fmt.Errorf("store: cached_tokens migration alter: %w", err)
	}
	return nil
}
