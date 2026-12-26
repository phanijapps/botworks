package store

import (
	"database/sql"
	"fmt"
)

// The two reasoning columns of `messages`, added to databases created before
// each existed — the column probe-and-alter precedent.

// migrateReasoning adds the messages.reasoning column to databases created
// before it existed (guarded: absent column only). The house pattern for a
// schema with no migration framework.
// migrateSessionType carries pre-existing sessions tables to the
// session model (add-chat-modes): the toggle-era `mode` column RENAMES
// to `type` (SQLite ≥3.25), and the `ward` binding column is added.
// Fresh databases already carry both in schemaSQL. Idempotent.
type schemaExecutor interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
}

func migrateSessionType(db schemaExecutor) error {
	cols, err := tableColumns(db, "sessions")
	if err != nil {
		return err
	}
	if _, hasType := cols["type"]; !hasType {
		if _, hasMode := cols["mode"]; hasMode {
			if _, err := db.Exec(`ALTER TABLE sessions RENAME COLUMN mode TO type`); err != nil {
				return fmt.Errorf("store: migrate session type (rename): %w", err)
			}
		} else if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN type TEXT NOT NULL DEFAULT 'chat'`); err != nil {
			return fmt.Errorf("store: migrate session type (add): %w", err)
		}
	}
	if _, hasWard := cols["ward"]; !hasWard {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN ward TEXT`); err != nil {
			return fmt.Errorf("store: migrate session ward: %w", err)
		}
	}
	if _, hasAgent := cols["agent"]; !hasAgent {
		if _, err := db.Exec(`ALTER TABLE sessions ADD COLUMN agent TEXT`); err != nil {
			return fmt.Errorf("store: migrate session agent: %w", err)
		}
	}
	return nil
}

// tableColumns lists one table's column names (migration guards).
func tableColumns(db schemaExecutor, table string) (map[string]bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, fmt.Errorf("store: probe %s columns: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("store: scan %s columns: %w", table, err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %s columns rows: %w", table, err)
	}
	return cols, nil
}

// migrateMessagesAgent adds the messages.agent column (run-legibility:
// the acting agent on every row) to databases created before it existed
// (guarded: absent column only) — the house pattern.
func migrateMessagesAgent(db schemaExecutor) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if cols["agent"] {
		return nil // already present
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN agent TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("store: messages.agent migration alter: %w", err)
	}
	return nil
}

func migrateReasoning(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if cols["reasoning"] {
		return nil // already present
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN reasoning TEXT`); err != nil {
		return fmt.Errorf("store: reasoning migration alter: %w", err)
	}
	return nil
}

// migrateReasoningTokens adds messages.reasoning_tokens to databases created
// before the count was kept — the reasoning column's precedent.
func migrateReasoningTokens(db *sql.DB) error {
	cols, err := tableColumns(db, "messages")
	if err != nil {
		return err
	}
	if cols["reasoning_tokens"] {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN reasoning_tokens INTEGER`); err != nil {
		return fmt.Errorf("store: reasoning_tokens migration alter: %w", err)
	}
	return nil
}
