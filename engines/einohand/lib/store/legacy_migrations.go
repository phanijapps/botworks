package store

// Guarded SQLite column/trigger migrations for legacy tables retained in
// legacy_schema.go so pre-upgrade databases stay readable and deletable.

import (
	"database/sql"
	"fmt"
)

const toolIntentTriggerSQL = `
CREATE TRIGGER IF NOT EXISTS record_tool_intent_v2 AFTER INSERT ON messages
WHEN NEW.role='assistant' AND NEW.tool_calls IS NOT NULL AND NEW.tool_calls!='' AND NEW.tool_calls!='[]'
BEGIN
 INSERT INTO tool_intent_receipts_v1(message_id,attempt_id,session_id,execution_id,seq,agent,calls)
 SELECT NEW.id,a.attempt_id,NEW.session_id,NEW.execution_id,NEW.seq,COALESCE(NEW.agent,''),NEW.tool_calls
 FROM tool_intent_attempts_v1 a JOIN goal_attempts g ON g.id=a.attempt_id
 WHERE a.session_id=NEW.session_id AND g.status='running' AND NEW.seq>a.start_seq
 ORDER BY a.start_seq DESC LIMIT 1;
 UPDATE tool_intent_attempts_v1 SET intent_count=intent_count+1
 WHERE attempt_id=(SELECT attempt_id FROM tool_intent_receipts_v1 WHERE message_id=NEW.id);
END;
`

func migrateIntentTrigger(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin intent audit migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // rollback after commit or failure
	if _, err = tx.Exec(`UPDATE app_settings SET value=value WHERE 0`); err != nil {
		return fmt.Errorf("store: lock intent audit migration: %w", err)
	}
	cols, err := tableColumns(tx, "messages")
	if err != nil {
		return err
	}
	if !cols["agent"] {
		if _, err = tx.Exec(`DROP TRIGGER IF EXISTS record_tool_intent_v1`); err != nil {
			return fmt.Errorf("store: remove premature intent trigger: %w", err)
		}
		if _, err = tx.Exec(`DROP TRIGGER IF EXISTS record_tool_intent_v2`); err != nil {
			return fmt.Errorf("store: remove premature intent trigger: %w", err)
		}
	}
	if err = migrateSessionType(tx); err != nil {
		return err
	}
	if err = migrateMessagesAgent(tx); err != nil {
		return err
	}
	cols, err = tableColumns(tx, "tool_intent_attempts_v1")
	if err != nil {
		return err
	}
	if !cols["intent_count"] {
		if _, err = tx.Exec(`ALTER TABLE tool_intent_attempts_v1 ADD COLUMN intent_count INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("store: add intent count: %w", err)
		}
	}
	if !cols["count_valid"] {
		if _, err = tx.Exec(`ALTER TABLE tool_intent_attempts_v1 ADD COLUMN count_valid INTEGER NOT NULL DEFAULT 0 CHECK(count_valid IN (0,1))`); err != nil {
			return fmt.Errorf("store: add intent count coverage: %w", err)
		}
	}
	if _, err = tx.Exec(`DROP TRIGGER IF EXISTS record_tool_intent_v1`); err != nil {
		return fmt.Errorf("store: replace old intent trigger: %w", err)
	}
	if _, err = tx.Exec(toolIntentTriggerSQL); err != nil {
		return fmt.Errorf("store: install tool intent audit: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("store: commit intent audit migration: %w", err)
	}
	return nil
}

func migrateNativeFetchNamed(db *sql.DB) error {
	columns, err := tableColumns(db, "native_fetch_history_v1")
	if err != nil {
		return err
	}
	for _, column := range []struct{ name, definition string }{
		{"source_named", `INTEGER NOT NULL DEFAULT -1 CHECK(source_named IN (-1,0,1))`},
		{"fetched_at", `TEXT`},
		{"reusable", `INTEGER CHECK(reusable IN (0,1))`},
	} {
		if !columns[column.name] {
			if _, err = db.Exec(`ALTER TABLE native_fetch_history_v1 ADD COLUMN ` + column.name + ` ` + column.definition); err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateWardReadOutcome(db *sql.DB) error {
	columns, err := tableColumns(db, "ward_read_history_v1")
	if err != nil {
		return err
	}
	if !columns["outcome"] {
		_, err = db.Exec(`ALTER TABLE ward_read_history_v1 ADD COLUMN outcome TEXT NOT NULL DEFAULT 'success' CHECK(outcome IN ('success','failed'))`)
	}
	return err
}
