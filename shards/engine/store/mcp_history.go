package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
)

// MCPHistoryReference binds one approved root result to its live origin.
// Generation is opaque host metadata; it is never returned to a model.
type MCPHistoryReference struct {
	MessageID, SessionID, ExecutionID, Agent, AttemptID string
	Server, Tool, ExternalName, Generation              string
	Digest                                              string
	Seq, RowID, Bytes                                   int64
	SourceNamed                                         bool
}

const mcpHistoryV2SQL = `
CREATE TABLE IF NOT EXISTS mcp_root_history_v2 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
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
CREATE INDEX IF NOT EXISTS idx_mcp_root_history_v2_session ON mcp_root_history_v2(session_id,execution_id);
`

const mcpHistorySQL = `
CREATE TABLE IF NOT EXISTS mcp_root_history_v3 (
 message_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 execution_id TEXT NOT NULL,
 agent TEXT NOT NULL,
 source_named INTEGER NOT NULL CHECK(source_named IN (0,1)),
 attempt_id TEXT NOT NULL,
 server TEXT NOT NULL,
 tool TEXT NOT NULL,
 external_name TEXT NOT NULL,
 generation TEXT NOT NULL,
 view_rowid INTEGER NOT NULL,
 view_bytes INTEGER NOT NULL,
 view_digest TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mcp_root_history_v3_session ON mcp_root_history_v3(session_id,execution_id);
`

// SaveRootMCPHistory atomically saves a post-hook projection and a tombstone
// of its exact host-observed origin. The execution must be the session root.
func (s *Store) SaveRootMCPHistory(ctx context.Context, ref MCPHistoryReference, view string) (MCPHistoryReference, error) {
	if ref.MessageID == "" || ref.SessionID == "" || ref.ExecutionID == "" || ref.Agent == "" || (!ref.SourceNamed && ref.Agent != "root") || ref.AttemptID == "" || ref.Server == "" || ref.Tool == "" || !strings.HasPrefix(ref.ExternalName, "mcp_") || len(ref.Generation) != 64 || len(ref.Server) > 256 || len(ref.Tool) > 256 || len(ref.ExternalName) > 64 || len(view) > 32*1024*1024 {
		return MCPHistoryReference{}, fmt.Errorf("store: invalid MCP source identity")
	}
	if _, err := hex.DecodeString(ref.Generation); err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: invalid MCP source generation")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: begin MCP source: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // cleanup
	var seq int64
	err = tx.QueryRowContext(ctx, `SELECT m.seq FROM messages m JOIN executions e ON e.id=m.execution_id AND e.session_id=m.session_id WHERE m.id=? AND m.session_id=? AND m.execution_id=? AND m.role='tool' AND m.tool_name=? AND m.agent=? AND e.parent_id IS NULL AND e.delegation='root' AND EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=? AND a.session_id=m.session_id AND a.execution_id=m.execution_id AND a.status='running' AND a.start_seq<m.seq AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND (n.start_seq>a.start_seq OR (n.status='running' AND n.id!=a.id))))`, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.ExternalName, ref.Agent, ref.AttemptID).Scan(&seq)
	if err != nil || seq <= 0 {
		return MCPHistoryReference{}, fmt.Errorf("store: MCP source occurrence unavailable")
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
	_, err = tx.ExecContext(ctx, `INSERT INTO mcp_root_history_v3(message_id,session_id,execution_id,agent,source_named,attempt_id,server,tool,external_name,generation,view_rowid,view_bytes,view_digest) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, ref.MessageID, ref.SessionID, ref.ExecutionID, ref.Agent, ref.SourceNamed, ref.AttemptID, ref.Server, ref.Tool, ref.ExternalName, ref.Generation, ref.RowID, ref.Bytes, ref.Digest)
	if err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: save MCP source: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return MCPHistoryReference{}, fmt.Errorf("store: commit MCP source: %w", err)
	}
	return ref, nil
}

// mcpRootSnapshot refuses missing or altered projection tombstones without
// exposing their bodies. It shares the exact-history transaction snapshot.
func mcpRootSnapshot(ctx context.Context, tx *sql.Tx, sessionID, rootID string) ([]MCPHistoryReference, error) {
	var count, bytes int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(view_bytes),0) FROM (SELECT view_bytes FROM mcp_root_history_v3 WHERE session_id=? AND execution_id=? LIMIT 129)`, sessionID, rootID).Scan(&count, &bytes); err != nil {
		return nil, err
	}
	if count > 128 || bytes < 0 || bytes > 32*1024*1024 {
		return nil, fmt.Errorf("MCP source history exceeds safety limits")
	}
	if count == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT CASE WHEN length(CAST(h.message_id AS BLOB))<=512 THEN h.message_id ELSE '' END,CASE WHEN length(CAST(h.session_id AS BLOB))<=512 THEN h.session_id ELSE '' END,CASE WHEN length(CAST(h.execution_id AS BLOB))<=512 THEN h.execution_id ELSE '' END,CASE WHEN length(CAST(h.agent AS BLOB))<=256 THEN h.agent ELSE '' END,CASE WHEN h.source_named IN (0,1) THEN h.source_named ELSE NULL END,CASE WHEN length(CAST(h.attempt_id AS BLOB))<=512 THEN h.attempt_id ELSE '' END,CASE WHEN length(CAST(h.server AS BLOB))<=256 THEN h.server ELSE '' END,CASE WHEN length(CAST(h.tool AS BLOB))<=256 THEN h.tool ELSE '' END,CASE WHEN length(CAST(h.external_name AS BLOB))<=64 THEN h.external_name ELSE '' END,CASE WHEN length(CAST(h.generation AS BLOB))=64 THEN h.generation ELSE '' END,h.view_rowid,h.view_bytes,CASE WHEN length(CAST(h.view_digest AS BLOB))=64 THEN h.view_digest ELSE '' END,COALESCE(m.seq,0),CASE WHEN m.role='tool' AND m.session_id=h.session_id AND m.execution_id=h.execution_id AND m.agent=h.agent AND m.tool_name=h.external_name AND h.view_bytes BETWEEN 0 AND 33554432 AND EXISTS(SELECT 1 FROM goal_attempts a WHERE a.id=h.attempt_id AND a.session_id=h.session_id AND a.execution_id=h.execution_id AND a.start_seq<m.seq AND (a.end_seq IS NULL OR m.seq<=a.end_seq) AND NOT EXISTS(SELECT 1 FROM goal_attempts n WHERE n.session_id=a.session_id AND n.start_seq>a.start_seq AND n.start_seq<=m.seq)) AND v.rowid=h.view_rowid AND v.readable=1 AND length(CAST(v.view AS BLOB))=h.view_bytes THEN v.view ELSE NULL END FROM mcp_root_history_v3 h LEFT JOIN messages m ON m.id=h.message_id LEFT JOIN delegation_result_views v ON v.message_id=h.message_id WHERE h.session_id=? AND h.execution_id=? LIMIT 129`, sessionID, rootID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var refs []MCPHistoryReference
	var total int64
	for rows.Next() {
		var r MCPHistoryReference
		var view sql.NullString
		if err = rows.Scan(&r.MessageID, &r.SessionID, &r.ExecutionID, &r.Agent, &r.SourceNamed, &r.AttemptID, &r.Server, &r.Tool, &r.ExternalName, &r.Generation, &r.RowID, &r.Bytes, &r.Digest, &r.Seq, &view); err != nil {
			return nil, err
		}
		total += r.Bytes
		if len(refs) >= 128 || r.Seq <= 0 || r.RowID <= 0 || r.Bytes < 0 || total > 32*1024*1024 || len(r.Generation) != 64 || len(r.Digest) != 64 || r.Agent == "" || (!r.SourceNamed && r.Agent != "root") || r.AttemptID == "" || r.Server == "" || len(r.Server) > 256 || r.Tool == "" || len(r.Tool) > 256 || !strings.HasPrefix(r.ExternalName, "mcp_") || len(r.ExternalName) > 64 || !view.Valid {
			return nil, fmt.Errorf("MCP source history is missing or exceeds safety limits")
		}
		if r.MessageID == "" || r.SessionID == "" || r.ExecutionID == "" {
			return nil, fmt.Errorf("MCP source history identity is invalid")
		}
		if _, err := hex.DecodeString(r.Generation); err != nil {
			return nil, fmt.Errorf("MCP source generation is invalid")
		}
		digest := sha256.Sum256([]byte(view.String))
		if hex.EncodeToString(digest[:]) != r.Digest {
			return nil, fmt.Errorf("MCP source history changed")
		}
		refs = append(refs, r)
	}
	return refs, rows.Err()
}
