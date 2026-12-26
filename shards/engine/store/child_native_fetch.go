package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"zbot/zh/domain"
)

// This separate marker distinguishes children whose native source results
// were guarded from older children that only audited MCP and feed access.
const childNativeFetchSQL = `
CREATE TABLE IF NOT EXISTS guarded_child_native_audits_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_native_audits_v1_session ON guarded_child_native_audits_v1(session_id);
CREATE TABLE IF NOT EXISTS guarded_child_native_fetch_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 fetched_at TEXT NOT NULL,
 reusable INTEGER NOT NULL CHECK(reusable IN (0,1)),
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_native_fetch_v1_session ON guarded_child_native_fetch_v1(session_id);
`

func recordChildNativeAudit(tx *sql.Tx, id, sessionID, parentID, agent, rootID, attemptID string) error {
	result, err := tx.Exec(`INSERT INTO guarded_child_native_audits_v1(execution_id,session_id,root_execution_id,parent_id,agent,attempt_id)
 SELECT execution_id,session_id,root_execution_id,parent_id,agent,attempt_id FROM guarded_child_mcp_audits_v1 c
 WHERE c.execution_id=? AND c.session_id=? AND c.parent_id=? AND c.agent=? AND c.root_execution_id=? AND c.attempt_id=?
 AND (c.parent_id=c.root_execution_id OR EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 p WHERE p.execution_id=c.parent_id AND p.session_id=c.session_id AND p.root_execution_id=c.root_execution_id AND p.attempt_id=c.attempt_id))`, id, sessionID, parentID, agent, rootID, attemptID)
	if err != nil {
		return fmt.Errorf("store: child native audit: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return fmt.Errorf("store: child native audit ancestry unavailable")
	}
	return nil
}

// SaveChildNativeFetch commits the exact approved result with the guarded
// child's root attempt and persisted tool call. It does not authorize reuse.
func (s *Store) SaveChildNativeFetch(ctx context.Context, messageID, sessionID, rootID, childID, agent, attemptID, args, view string, fetched time.Time, reusable bool) error {
	_, err := s.SaveChildNativeFetchReference(ctx, messageID, sessionID, rootID, childID, agent, attemptID, args, view, fetched, reusable, domain.UnhostedWardSourceIdentity(), passNativeWardGuard)
	return err
}

// SaveChildNativeFetchReference returns the committed identity for live admission.
func (s *Store) SaveChildNativeFetchReference(ctx context.Context, messageID, sessionID, rootID, childID, agent, attemptID, args, view string, fetched time.Time, reusable bool, ward domain.WardSourceIdentity, guard NativeWardGuard) (NativeFetchHistoryReference, error) {
	if messageID == "" || sessionID == "" || rootID == "" || childID == "" || agent == "" || attemptID == "" || len(args) == 0 || len(args) > 65536 || len(view) > 32*1024*1024 || fetched.IsZero() {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: invalid child native fetch occurrence")
	}
	return s.commitGuardedNative(ctx, guard, func(tx *sql.Tx) (NativeFetchHistoryReference, error) {
		return prepareChildNativeFetch(ctx, tx, messageID, sessionID, rootID, childID, agent, attemptID, args, view, fetched, reusable, ward)
	})
}

func prepareChildNativeFetch(ctx context.Context, tx *sql.Tx, messageID, sessionID, rootID, childID, agent, attemptID, args, view string, fetched time.Time, reusable bool, ward domain.WardSourceIdentity) (NativeFetchHistoryReference, error) {
	var err error
	var seq, start int64
	var callID string
	err = tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN guarded_child_native_audits_v1 c ON c.execution_id=m.execution_id AND c.session_id=m.session_id AND c.agent=m.agent JOIN guarded_child_mcp_audits_v1 p ON p.execution_id=c.execution_id AND p.session_id=c.session_id AND p.root_execution_id=c.root_execution_id AND p.parent_id=c.parent_id AND p.agent=c.agent AND p.attempt_id=c.attempt_id JOIN executions e ON e.id=c.execution_id AND e.session_id=c.session_id AND e.parent_id=c.parent_id AND e.agent=c.agent AND e.delegation=c.agent JOIN goal_attempts a ON a.id=c.attempt_id AND a.session_id=c.session_id AND a.execution_id=c.root_execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name='karta_fetch_url' AND m.agent=? AND c.root_execution_id=? AND c.attempt_id=? AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id))) AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id)`, messageID, sessionID, childID, agent, rootID, attemptID).Scan(&seq, &callID, &start)
	if err != nil || seq <= 0 || callID == "" {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: child native fetch occurrence unavailable")
	}
	if err = validateNativeFetchCall(ctx, tx, sessionID, childID, start, seq, callID, args); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	if err = saveDelegationView(tx, messageID, view, true); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	if err = saveNativeWardBinding(ctx, tx, messageID, sessionID, ward); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	stamp := fetched.UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO source_reuse_metadata(message_id,fetched_at,reusable) VALUES(?,?,?)`, messageID, stamp, reusable); err != nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: save child native fetch metadata: %w", err)
	}
	var rowID int64
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, messageID).Scan(&rowID); err != nil {
		return NativeFetchHistoryReference{}, err
	}
	argsHash, viewHash := sha256.Sum256([]byte(args)), sha256.Sum256([]byte(view))
	_, err = tx.ExecContext(ctx, `INSERT INTO guarded_child_native_fetch_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id,args_digest,fetched_at,reusable,view_rowid,view_bytes,view_digest) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, messageID, sessionID, rootID, childID, agent, attemptID, hex.EncodeToString(argsHash[:]), stamp, reusable, rowID, len(view), hex.EncodeToString(viewHash[:]))
	if err != nil {
		return NativeFetchHistoryReference{}, fmt.Errorf("store: save child native fetch: %w", err)
	}
	return NativeFetchHistoryReference{MessageID: messageID, SessionID: sessionID, ExecutionID: childID, Agent: agent, AttemptID: attemptID, SourceNamed: true, ArgsDigest: hex.EncodeToString(argsHash[:]), ViewDigest: hex.EncodeToString(viewHash[:]), FetchedAt: fetched.UTC().Format(time.RFC3339Nano), Reusable: reusable, Seq: seq, RowID: rowID, Bytes: int64(len(view)), Ward: ward}, nil
}
