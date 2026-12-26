package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"unicode/utf8"

	"zbot/zh/domain"
)

const wardReadHistorySQL = `
CREATE TABLE IF NOT EXISTS ward_read_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL CHECK(source_named IN (0,1)),
 attempt_id TEXT NOT NULL,
 args_digest TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL,
 ward TEXT NOT NULL,
 ward_token TEXT NOT NULL,
 ward_policy TEXT NOT NULL,
 outcome TEXT NOT NULL DEFAULT 'success' CHECK(outcome IN ('success','failed'))
);
CREATE INDEX IF NOT EXISTS idx_ward_read_history_v1_session ON ward_read_history_v1(session_id,root_id);
`

// WardReadHistoryReference identifies an approved ward read, not permission
// to replay it. Current ward, agent, hook, and recipient policy are separate.
type WardReadHistoryReference struct {
	MessageID, SessionID, RootID, ExecutionID, Agent, AttemptID string
	ArgsDigest, ViewDigest                                      string
	Seq, RowID, Bytes                                           int64
	SourceNamed                                                 bool
	Failed                                                      bool
	Ward                                                        domain.WardSourceIdentity
}

// WardReadFailure is a fixed, non-source result for an unsuccessful ward read.
const WardReadFailure = "error: could not read the file; check the active ward and file path"

// WardReadDenied is a fixed non-source result for a hook-denied read.
const WardReadDenied = "error: file read blocked by tool policy"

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

// WardReadCommitGuard keeps the ward pinned while staging and committing.
type WardReadCommitGuard func(prepare, commit func() error) error

// SaveWardReadHistory binds a post-hook result to its persisted call and ward.
// The caller must stamp the concrete tool and guard the ward throughout IO;
// the receipt alone does not prove either or authorize later use.
func (s *Store) SaveWardReadHistory(ctx context.Context, ref WardReadHistoryReference, args, view string, guard WardReadCommitGuard) (WardReadHistoryReference, error) {
	if ref.MessageID == "" || ref.SessionID == "" || ref.RootID == "" || ref.ExecutionID == "" || ref.Agent == "" || ref.AttemptID == "" || (!ref.SourceNamed && (ref.ExecutionID != ref.RootID || ref.Agent != "root")) || (!ref.Failed && ref.Ward.Ward == "") || !validNativeWardIdentity(ref.Ward) || (ref.Failed && view != WardReadFailure && view != WardReadDenied) || len(args) == 0 || len(args) > 65536 || len(view) > 32*1024*1024 || !utf8.ValidString(view) || guard == nil {
		return WardReadHistoryReference{}, fmt.Errorf("store: invalid ward read occurrence")
	}
	var tx *sql.Tx
	var saved WardReadHistoryReference
	var prepareErr error
	calls := 0
	commits := 0
	var commitErr error
	defer func() {
		if tx != nil {
			_ = tx.Rollback() //nolint:errcheck // preserve the original failure
		}
	}()
	err := guard(func() error {
		calls++
		if calls != 1 {
			return fmt.Errorf("store: ward read prepared more than once")
		}
		tx, prepareErr = s.db.BeginTx(ctx, nil)
		if prepareErr == nil {
			saved, prepareErr = prepareWardReadHistory(ctx, tx, ref, args, view)
		}
		return prepareErr
	}, func() error {
		commits++
		if calls != 1 || commits != 1 || tx == nil || prepareErr != nil {
			commitErr = fmt.Errorf("store: invalid ward read commit")
			return commitErr
		}
		commitErr = tx.Commit()
		return commitErr
	})
	if err != nil {
		return WardReadHistoryReference{}, err
	}
	if calls != 1 || commits != 1 || tx == nil || prepareErr != nil || commitErr != nil {
		return WardReadHistoryReference{}, fmt.Errorf("store: ward read guard did not prepare and commit exactly once")
	}
	return saved, nil
}

func prepareWardReadHistory(ctx context.Context, tx *sql.Tx, ref WardReadHistoryReference, args, view string) (WardReadHistoryReference, error) {
	var callID string
	var start int64
	err := tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=? AND a.session_id=m.session_id AND a.execution_id=? JOIN sessions s ON s.id=m.session_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name='read' AND m.agent=? AND (? OR COALESCE(s.ward,'')=?) AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id))) AND ((m.execution_id=? AND e.parent_id IS NULL AND e.delegation='root') OR (m.execution_id!=? AND EXISTS(SELECT 1 FROM guarded_child_native_audits_v1 n JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=n.execution_id AND c.session_id=n.session_id AND c.root_execution_id=n.root_execution_id AND c.parent_id=n.parent_id AND c.agent=n.agent AND c.attempt_id=n.attempt_id WHERE n.execution_id=e.id AND n.session_id=e.session_id AND n.root_execution_id=? AND n.attempt_id=a.id AND n.parent_id=e.parent_id AND n.agent=e.agent AND e.delegation=e.agent)))`, ref.AttemptID, ref.RootID, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.Agent, ref.Failed, ref.Ward.Ward, ref.RootID, ref.RootID, ref.RootID).Scan(&ref.Seq, &callID, &start)
	if err != nil || ref.Seq <= 0 || callID == "" {
		return WardReadHistoryReference{}, fmt.Errorf("store: ward read occurrence unavailable")
	}
	actual, err := persistedToolCallArgs(ctx, tx, ref.SessionID, ref.ExecutionID, start, ref.Seq, callID, "read")
	if err != nil || actual != args {
		return WardReadHistoryReference{}, fmt.Errorf("store: ward read arguments do not match tool intent")
	}
	if err = saveDelegationView(tx, ref.MessageID, view, !ref.Failed); err != nil {
		return WardReadHistoryReference{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&ref.RowID); err != nil {
		return WardReadHistoryReference{}, err
	}
	argsHash, viewHash := sha256.Sum256([]byte(args)), sha256.Sum256([]byte(view))
	ref.ArgsDigest, ref.ViewDigest, ref.Bytes = hex.EncodeToString(argsHash[:]), hex.EncodeToString(viewHash[:]), int64(len(view))
	outcome := "success"
	if ref.Failed {
		outcome = "failed"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ward_read_history_v1(message_id,session_id,root_id,execution_id,agent,source_named,attempt_id,args_digest,view_rowid,view_bytes,view_digest,ward,ward_token,ward_policy,outcome) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, ref.MessageID, ref.SessionID, ref.RootID, ref.ExecutionID, ref.Agent, ref.SourceNamed, ref.AttemptID, ref.ArgsDigest, ref.RowID, ref.Bytes, ref.ViewDigest, ref.Ward.Ward, ref.Ward.Token, ref.Ward.Policy, outcome)
	if err != nil {
		return WardReadHistoryReference{}, fmt.Errorf("store: save ward read occurrence: %w", err)
	}
	return ref, nil
}
