package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// MCPRefusal is a fixed denial, never a server response.
const MCPRefusal = "error: MCP tool call not approved"

// Fixed, non-source MCP results. A failed tool or one without source identity
// carries no server content, so it is never a provenance gap on continuation.
const (
	MCPToolFailure       = "error: MCP tool failed"
	MCPSourceUnavailable = "error: MCP source identity unavailable"
)

// nonSourceMCPResults are the fixed texts an mcp_* tool row can hold without
// being a source; a recorded refusal is the fourth case and lives in its own
// table.
func nonSourceMCPResults() []any { return []any{MCPRefusal, MCPToolFailure, MCPSourceUnavailable} }

// nonSourceMCPCondition exempts fixed non-source results and recorded
// refusals from provenance coverage, for an mcp_* tool row aliased m.
const nonSourceMCPCondition = ` AND m.content NOT IN (?,?,?) AND NOT EXISTS(SELECT 1 FROM mcp_refusals_v1 r WHERE r.message_id=m.id)`

const mcpRefusalSQL = `
CREATE TABLE IF NOT EXISTS mcp_refusals_v1 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL,
 tool TEXT NOT NULL,
 args_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mcp_refusals_v1_session ON mcp_refusals_v1(session_id);
`

// SaveMCPRefusal atomically records a fixed denial and its audited call.
func (s *Store) SaveMCPRefusal(ctx context.Context, id, session, root, execution, agent, attempt, name, args string) error {
	if id == "" || session == "" || root == "" || execution == "" || agent == "" || attempt == "" || !strings.HasPrefix(name, "mcp_") || len(name) > 64 || len(args) == 0 || len(args) > 65536 {
		return fmt.Errorf("store: invalid MCP refusal")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // transaction may already be committed
	var seq, start int64
	var call string
	err = tx.QueryRowContext(ctx, `SELECT m.seq,COALESCE(m.tool_call_id,''),a.start_seq FROM messages m JOIN goal_attempts a ON a.id=? AND a.session_id=m.session_id AND a.execution_id=? AND a.status='running' AND a.start_seq<m.seq JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.agent=? AND m.role='tool' AND m.tool_name=? AND ((m.execution_id=a.execution_id AND e.parent_id IS NULL AND e.delegation='root') OR EXISTS(SELECT 1 FROM guarded_child_mcp_audits_v1 c WHERE c.execution_id=e.id AND c.session_id=e.session_id AND c.root_execution_id=a.execution_id AND c.parent_id=e.parent_id AND c.agent=e.agent AND c.attempt_id=a.id AND e.delegation=e.agent)) AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id))) AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 r WHERE r.session_id=m.session_id AND r.execution_id=m.execution_id)`, attempt, root, id, session, execution, agent, name).Scan(&seq, &call, &start)
	if err != nil || seq <= 0 || call == "" {
		return fmt.Errorf("store: MCP refusal occurrence unavailable")
	}
	actual, err := persistedToolCallArgs(ctx, tx, session, execution, start, seq, call, name)
	if err != nil || actual != args {
		return fmt.Errorf("store: MCP refusal call does not match")
	}
	if err = saveDelegationView(tx, id, MCPRefusal, false); err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(args))
	if _, err = tx.ExecContext(ctx, `INSERT INTO mcp_refusals_v1(message_id,session_id,root_execution_id,execution_id,agent,attempt_id,tool,args_digest) VALUES(?,?,?,?,?,?,?,?)`, id, session, root, execution, agent, attempt, name, hex.EncodeToString(digest[:])); err != nil {
		return err
	}
	return tx.Commit()
}

func validMCPRefusal(ctx context.Context, db queryer, session, root, id string, seq int64) (bool, error) {
	var execution, name, call, digest string
	var start int64
	err := db.QueryRowContext(ctx, `SELECT m.execution_id,r.tool,COALESCE(m.tool_call_id,''),r.args_digest,a.start_seq FROM mcp_refusals_v1 r JOIN messages m ON m.id=r.message_id AND m.session_id=r.session_id AND m.execution_id=r.execution_id AND m.agent=r.agent AND m.seq=? AND m.role='tool' AND m.tool_name=r.tool JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id JOIN goal_attempts a ON a.id=r.attempt_id AND a.session_id=r.session_id AND a.execution_id=r.root_execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) JOIN delegation_result_views v ON v.message_id=m.id AND v.readable=0 AND v.view=? WHERE r.message_id=? AND r.session_id=? AND r.root_execution_id=? AND ((m.execution_id=r.root_execution_id AND e.parent_id IS NULL AND e.delegation='root') OR EXISTS(SELECT 1 FROM guarded_child_mcp_audits_v1 c WHERE c.execution_id=e.id AND c.session_id=e.session_id AND c.root_execution_id=r.root_execution_id AND c.parent_id=e.parent_id AND c.agent=e.agent AND c.attempt_id=r.attempt_id AND e.delegation=e.agent)) AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq) AND NOT EXISTS(SELECT 1 FROM retired_session_children_v1 z WHERE z.session_id=m.session_id AND z.execution_id=m.execution_id)`, seq, MCPRefusal, id, session, root).Scan(&execution, &name, &call, &digest, &start)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, nil
	}
	if !strings.HasPrefix(name, "mcp_") || call == "" || len(digest) != 64 {
		return false, nil
	}
	args, err := persistedToolCallArgs(ctx, db, session, execution, start, seq, call, name)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, nil
	}
	hash := sha256.Sum256([]byte(args))
	return digest == hex.EncodeToString(hash[:]), nil
}
