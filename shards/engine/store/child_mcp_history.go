package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const childMCPHistorySQL = `
CREATE TABLE IF NOT EXISTS guarded_child_mcp_history_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 server TEXT NOT NULL,
 tool TEXT NOT NULL,
 external_name TEXT NOT NULL,
 generation TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_mcp_history_v1_session ON guarded_child_mcp_history_v1(session_id);
`

// ChildMCPHistoryReference binds one source to its guarded ancestor chain.
type ChildMCPHistoryReference struct {
	Reference       MCPHistoryReference
	RootExecutionID string
	Origins         []FeedOriginActor
}

// SaveChildMCPHistory commits the exact approved projection and its source
// tombstone under a child marker created before that child was dispatched.
func (s *Store) SaveChildMCPHistory(ctx context.Context, rootID string, ref MCPHistoryReference, view string) (MCPHistoryReference, error) {
	if rootID == "" || ref.MessageID == "" || ref.SessionID == "" || ref.ExecutionID == "" || ref.Agent == "" || !ref.SourceNamed || ref.AttemptID == "" || ref.Server == "" || ref.Tool == "" || !strings.HasPrefix(ref.ExternalName, "mcp_") || len(ref.Server) > 256 || len(ref.Tool) > 256 || len(ref.ExternalName) > 64 || len(ref.Generation) != 64 || len(view) > 32*1024*1024 {
		return MCPHistoryReference{}, fmt.Errorf("store: invalid child MCP source identity")
	}
	if _, err := hex.DecodeString(ref.Generation); err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: invalid child MCP source generation")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: begin child MCP source: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup
	var seq int64
	err = tx.QueryRowContext(ctx, `SELECT m.seq FROM messages m JOIN guarded_child_mcp_audits_v1 c ON c.execution_id=m.execution_id AND c.session_id=m.session_id AND c.agent=m.agent JOIN executions e ON e.id=c.execution_id AND e.session_id=c.session_id AND e.parent_id=c.parent_id AND e.agent=c.agent AND e.delegation=c.agent JOIN goal_attempts a ON a.id=c.attempt_id AND a.session_id=c.session_id AND a.execution_id=c.root_execution_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name=? AND m.agent=? AND c.root_execution_id=? AND c.attempt_id=? AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id)))`, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.ExternalName, ref.Agent, rootID, ref.AttemptID).Scan(&seq)
	if err != nil || seq <= 0 {
		return MCPHistoryReference{}, fmt.Errorf("store: child MCP occurrence or audit unavailable")
	}
	if err = saveDelegationView(tx, ref.MessageID, view, true); err != nil {
		return MCPHistoryReference{}, err
	}
	var rowID int64
	if err = tx.QueryRowContext(ctx, `SELECT rowid FROM delegation_result_views WHERE message_id=?`, ref.MessageID).Scan(&rowID); err != nil {
		return MCPHistoryReference{}, err
	}
	digest := sha256.Sum256([]byte(view))
	ref.Seq, ref.RowID, ref.Bytes, ref.Digest = seq, rowID, int64(len(view)), hex.EncodeToString(digest[:])
	_, err = tx.ExecContext(ctx, `INSERT INTO guarded_child_mcp_history_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id,server,tool,external_name,generation,view_rowid,view_bytes,view_digest) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, ref.MessageID, ref.SessionID, rootID, ref.ExecutionID, ref.Agent, ref.AttemptID, ref.Server, ref.Tool, ref.ExternalName, ref.Generation, ref.RowID, ref.Bytes, ref.Digest)
	if err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: save child MCP source: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: commit child MCP source: %w", err)
	}
	return ref, nil
}
