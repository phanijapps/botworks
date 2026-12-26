package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"zbot/zh/domain"
)

const nativeFetchHistorySQL = `
CREATE TABLE IF NOT EXISTS native_fetch_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL DEFAULT -1 CHECK(source_named IN (-1,0,1)),
 attempt_id TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 fetched_at TEXT,
 reusable INTEGER CHECK(reusable IN (0,1)),
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_native_fetch_history_v1_session ON native_fetch_history_v1(session_id,execution_id);
`

// Old receipts did not distinguish a named root from the default root. Keep
// them explicitly unknown; never infer authorization from their agent name.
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

// SaveRootNativeFetch records the host-observed root fetch and its exact
// approved projection atomically. This receipt is not itself authorization
// to reuse the result or derived text in a later request.
func (s *Store) SaveRootNativeFetch(ctx context.Context, messageID, sessionID, rootID, agent, attemptID, args, view string, sourceNamed bool, fetched time.Time, reusable bool) error {
	_, err := s.SaveRootNativeFetchReference(ctx, messageID, sessionID, rootID, agent, attemptID, args, view, sourceNamed, fetched, reusable, domain.UnhostedWardSourceIdentity(), passNativeWardGuard)
	return err
}

// SaveRootNativeFetchReference returns the committed identity for live admission.
func (s *Store) SaveRootNativeFetchReference(ctx context.Context, messageID, sessionID, rootID, agent, attemptID, args, view string, sourceNamed bool, fetched time.Time, reusable bool, ward domain.WardSourceIdentity, guard NativeWardGuard) (NativeFetchHistoryReference, error) {
	if messageID == "" || sessionID == "" || rootID == "" || agent == "" || (!sourceNamed && agent != "root") || attemptID == "" || len(args) == 0 || len(args) > 65536 || len(view) > 32*1024*1024 || fetched.IsZero() {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: invalid native fetch occurrence")
	}
	return s.commitGuardedNative(ctx, guard, func(tx *sql.Tx) (NativeFetchHistoryReference, error) {
		return prepareRootNativeFetch(ctx, tx, messageID, sessionID, rootID, agent, attemptID, args, view, sourceNamed, fetched, reusable, ward)
	})
}

func prepareRootNativeFetch(ctx context.Context, tx *sql.Tx, messageID, sessionID, rootID, agent, attemptID, args, view string, sourceNamed bool, fetched time.Time, reusable bool, ward domain.WardSourceIdentity) (NativeFetchHistoryReference, error) {
	var err error
	var seq, start int64
	var callID string
	err = tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=? AND a.session_id=m.session_id AND a.execution_id=m.execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name='karta_fetch_url' AND m.agent=? AND e.parent_id IS NULL AND e.delegation='root' AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id)))`, attemptID, messageID, sessionID, rootID, agent).Scan(&seq, &callID, &start)
	if err != nil || seq <= 0 || callID == "" {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: native fetch occurrence unavailable")
	}
	if err = validateNativeFetchCall(ctx, tx, sessionID, rootID, start, seq, callID, args); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	if err = saveDelegationView(tx, messageID, view, true); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	if err = saveNativeWardBinding(ctx, tx, messageID, sessionID, ward); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO source_reuse_metadata(message_id,fetched_at,reusable) VALUES(?,?,?)`, messageID, fetched.UTC().Format(time.RFC3339Nano), reusable); err != nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: save native fetch metadata: %w", err)
	}
	var rowID int64
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, messageID).Scan(&rowID); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	argsHash, viewHash := sha256.Sum256([]byte(args)), sha256.Sum256([]byte(view))
	_, err = tx.ExecContext(ctx, `INSERT INTO native_fetch_history_v1(message_id,session_id,execution_id,agent,source_named,attempt_id,args_digest,fetched_at,reusable,view_rowid,view_bytes,view_digest) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, messageID, sessionID, rootID, agent, sourceNamed, attemptID, hex.EncodeToString(argsHash[:]), fetched.UTC().Format(time.RFC3339Nano), reusable, rowID, len(view), hex.EncodeToString(viewHash[:]))
	if err != nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: save native fetch occurrence: %w", err)
	}
	return NativeFetchHistoryReference{MessageID: messageID, SessionID: sessionID, ExecutionID: rootID, Agent: agent, AttemptID: attemptID, SourceNamed: sourceNamed, ArgsDigest: hex.EncodeToString(argsHash[:]), ViewDigest: hex.EncodeToString(viewHash[:]), FetchedAt: fetched.UTC().Format(time.RFC3339Nano), Reusable: reusable, Seq: seq, RowID: rowID, Bytes: int64(len(view)), Ward: ward}, nil
}

// Bind arguments to the latest preceding persisted tool batch, not merely to
// values supplied by the caller of SaveRootNativeFetch.
func validateNativeFetchCall(ctx context.Context, tx queryer, sessionID, rootID string, start, seq int64, callID, args string) error {
	actual, err := nativeFetchCallArgs(ctx, tx, sessionID, rootID, start, seq, callID)
	if err != nil {
		return err
	}
	if actual != args {
		return fmt.Errorf("store: native fetch arguments do not match tool intent")
	}
	return nil
}

func nativeFetchCallArgs(ctx context.Context, tx queryer, sessionID, rootID string, start, seq int64, callID string) (string, error) {
	return persistedToolCallArgs(ctx, tx, sessionID, rootID, start, seq, callID, "karta_fetch_url")
}

// persistedToolCallArgs binds a result to the unique call in its immediately
// preceding persisted assistant batch. The name comes from a host class.
func persistedToolCallArgs(ctx context.Context, tx queryer, sessionID, rootID string, start, seq int64, callID, name string) (string, error) {
	var raw sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT CASE WHEN length(CAST(tool_calls AS BLOB))<=1048576 THEN tool_calls ELSE NULL END FROM messages WHERE session_id=? AND execution_id=? AND role='assistant' AND seq>? AND seq<? AND COALESCE(tool_calls,'')!='' ORDER BY seq DESC LIMIT 1`, sessionID, rootID, start, seq).Scan(&raw)
	if err != nil || !raw.Valid {
		return "", fmt.Errorf("store: native fetch tool intent unavailable")
	}
	var calls []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	if json.Unmarshal([]byte(raw.String), &calls) != nil || len(calls) == 0 || len(calls) > 256 {
		return "", fmt.Errorf("store: native fetch tool intent invalid")
	}
	matches := 0
	var args string
	for _, call := range calls {
		if call.ID == callID {
			matches++
			if call.Function.Name != name || len(call.Function.Arguments) == 0 || len(call.Function.Arguments) > 65536 {
				return "", fmt.Errorf("store: native fetch arguments do not match tool intent")
			}
			args = call.Function.Arguments
		}
	}
	if matches != 1 {
		return "", fmt.Errorf("store: native fetch tool call identity is ambiguous")
	}
	return args, nil
}
