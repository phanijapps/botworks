package store

import (
	"database/sql"
	"fmt"
)

// This protocol is issued only to child dispatchers that audit every MCP
// result before it can reach a model. Earlier feed-only markers do not count.
const childMCPAuditSQL = `
CREATE TABLE IF NOT EXISTS guarded_child_mcp_audits_v1 (
 execution_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 root_execution_id TEXT NOT NULL,
 parent_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 attempt_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guarded_child_mcp_audits_v1_session ON guarded_child_mcp_audits_v1(session_id);
`

// CreateAuditedChildExecution records a feed- and MCP-guarded child in the
// same transaction as its root-attempt and parent-chain provenance.
func (s *Store) CreateAuditedChildExecution(sessionID, parentID, agent, rootID, attemptID string) (string, error) {
	if rootID == "" || attemptID == "" {
		return "", fmt.Errorf("store: child MCP audit identity is incomplete")
	}
	return s.createChildExecution(sessionID, parentID, agent, true, rootID, attemptID, true)
}

// CreateIntentAuditedChildExecution binds attempt ownership without claiming
// MCP, native or control source coverage.
func (s *Store) CreateIntentAuditedChildExecution(sessionID, parentID, agent, rootID, attemptID string) (string, error) {
	if rootID == "" || attemptID == "" {
		return "", fmt.Errorf("store: child intent audit identity is incomplete")
	}
	return s.createChildExecution(sessionID, parentID, agent, true, rootID, attemptID, false)
}

func recordChildMCPAudit(tx *sql.Tx, id, sessionID, parentID, agent, rootID, attemptID string) error {
	result, err := tx.Exec(`INSERT INTO guarded_child_mcp_audits_v1(execution_id,session_id,root_execution_id,parent_id,agent,attempt_id)
 SELECT ?,a.session_id,a.execution_id,?,?,a.id FROM goal_attempts a JOIN executions root ON root.id=a.execution_id AND root.session_id=a.session_id
 WHERE a.id=? AND a.session_id=? AND a.execution_id=? AND a.status='running' AND root.parent_id IS NULL AND root.delegation='root'
 AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id)))
 AND (?=a.execution_id OR EXISTS(SELECT 1 FROM guarded_child_mcp_audits_v1 p WHERE p.execution_id=? AND p.session_id=a.session_id AND p.root_execution_id=a.execution_id AND p.attempt_id=a.id))`, id, parentID, agent, attemptID, sessionID, rootID, parentID, parentID)
	if err != nil {
		return fmt.Errorf("store: child MCP audit: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("store: child MCP audit ancestry or attempt is unavailable")
	}
	return nil
}
